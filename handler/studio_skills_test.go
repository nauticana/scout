package handler

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nauticana/scout/api"
	"github.com/nauticana/scout/domain"
)

func TestStudioSkillsImportsArchivesAndMarkdown(t *testing.T) {
	backend := &fakeSkillPackages{}
	handler := &StudioSkillsHandler{UserService: conversationUsers{}, Backend: backend, Limits: domain.SkillSourceLimits{MaxFileBytes: 1 << 12, MaxFiles: 4}}
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, name := range []string{"render/SKILL.md", "render/scripts/render.py"} {
		file, _ := writer.Create(name)
		_, _ = file.Write([]byte(name))
	}
	_ = writer.Close()
	upload := func(contentType string, body []byte) *httptest.ResponseRecorder {
		request := authenticatedRequest(http.MethodPost, api.StudioSkillImportPath+"?source_id=editing&dry_run=true", body)
		request.Header.Set("Content-Type", contentType)
		recorder := httptest.NewRecorder()
		handler.Routes()[api.StudioSkillImportPath](recorder, request)
		return recorder
	}
	recorder := upload("application/zip", archive.Bytes())
	if recorder.Code != http.StatusOK || len(backend.files) != 2 || !backend.dryRun || !strings.Contains(recorder.Body.String(), `"skills":[{"skill_id":"render","version":"abc"}]`) {
		t.Fatalf("zip upload = %d %s, files %d", recorder.Code, recorder.Body.String(), len(backend.files))
	}
	if recorder = upload("text/markdown; charset=utf-8", []byte("---\nname: a\n---")); recorder.Code != http.StatusOK || backend.files[0].Path != "SKILL.md" {
		t.Fatalf("markdown upload = %d, files %+v", recorder.Code, backend.files)
	}
	if recorder = upload("application/pdf", []byte("x")); recorder.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("pdf upload = %d", recorder.Code)
	}
	if recorder = upload("text/plain", make([]byte, 1<<12+1)); recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload = %d", recorder.Code)
	}
	if recorder = upload("application/zip", []byte("not a zip")); recorder.Code != http.StatusBadRequest {
		t.Fatalf("broken zip = %d", recorder.Code)
	}
	backend.files = nil
	request := authenticatedRequest(http.MethodPost, api.StudioSkillImportPath+"?source_id=editing&dry_run=yes", []byte("x"))
	request.Header.Set("Content-Type", "text/plain")
	recorder = httptest.NewRecorder()
	handler.Routes()[api.StudioSkillImportPath](recorder, request)
	if recorder.Code != http.StatusBadRequest || backend.files != nil {
		t.Fatalf("a malformed dry_run must not import, got %d", recorder.Code)
	}
}

func TestStudioSkillsReadsVersionsAndDiffs(t *testing.T) {
	handler := &StudioSkillsHandler{UserService: conversationUsers{}, Backend: &fakeSkillPackages{}}
	for target, want := range map[string]string{
		api.StudioSkillVersionsPath + "?skill_id=render":         `"signed":true`,
		api.StudioSkillDiffPath + "?skill_id=render&from=a&to=b": `"changed":["scripts/render.py"]`,
	} {
		recorder := httptest.NewRecorder()
		handler.Routes()[strings.Split(target, "?")[0]](recorder, authenticatedRequest(http.MethodGet, target, nil))
		if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), want) {
			t.Fatalf("%s = %d %s", target, recorder.Code, recorder.Body.String())
		}
	}
}

func TestStudioSkillsServesTypeSkillsLoadsAndSources(t *testing.T) {
	handler := &StudioSkillsHandler{UserService: conversationUsers{}, Backend: &fakeSkillPackages{}}
	routes := handler.Routes()
	if _, mounted := routes[api.StudioSkillReviewsPath]; mounted {
		t.Fatal("review routes are mounted only with Reviews")
	}
	for target, want := range map[string]string{
		api.StudioSkillsPath + "?agent_type=editor": `"registered_at":"2026-12-01T00:00:00Z","derived_from":{"skill_id":"render","version":"1"},"origin":{"kind":"R","locator":"https://example.test/skills","revision":"r1"}`,
		api.StudioSkillLoadsPath + "?agent_name=a&version=1&skill_id=render&from=2026-12-01T00:00:00Z&to=2026-12-02T00:00:00Z": `{"settled":"24","loaded":"3"}`,
		api.StudioSkillSourcesPath: `{"source_id":"bundled","locator":"embedded:skills","digest":"","readable":true,"skills":[]}`,
	} {
		recorder := httptest.NewRecorder()
		routes[strings.Split(target, "?")[0]](recorder, authenticatedRequest(http.MethodGet, target, nil))
		if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), want) {
			t.Fatalf("%s = %d %s", target, recorder.Code, recorder.Body.String())
		}
	}
	for target, status := range map[string]int{
		api.StudioSkillsPath + "?agent_type=unknown":                     http.StatusNotFound,
		api.StudioSkillLoadsPath + "?agent_name=a&from=yesterday&to=now": http.StatusBadRequest,
	} {
		recorder := httptest.NewRecorder()
		routes[strings.Split(target, "?")[0]](recorder, authenticatedRequest(http.MethodGet, target, nil))
		if recorder.Code != status {
			t.Fatalf("%s = %d, want %d", target, recorder.Code, status)
		}
	}
	recorder := httptest.NewRecorder()
	routes[api.StudioSkillSourceImportPath](recorder, authenticatedRequest(http.MethodPost, api.StudioSkillSourceImportPath, []byte(`{"source_id":"bundled","dry_run":true}`)))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"dry_run":true,"pending":false`) || !strings.Contains(recorder.Body.String(), `"changed":["render/SKILL.md"]`) {
		t.Fatalf("drift = %d %s", recorder.Code, recorder.Body.String())
	}
	recorder = httptest.NewRecorder()
	routes[api.StudioSkillSourceImportPath](recorder, authenticatedRequest(http.MethodPost, api.StudioSkillSourceImportPath, []byte(`{"source_id":"bundled","extra":1}`)))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("an unknown field = %d", recorder.Code)
	}
}

func TestStudioSkillsServesImportReviews(t *testing.T) {
	backend := &fakeSkillPackages{}
	handler := &StudioSkillsHandler{UserService: conversationUsers{}, Backend: backend, Reviews: backend}
	routes := handler.Routes()
	for target, want := range map[string]string{
		api.StudioSkillReviewsPath:                                       `"status":"P","requested_by":{"kind":"human","id":"41"},"requested_at":"0001-01-01T00:00:00Z"}`,
		api.StudioSkillReviewPath + "?source_id=bundled&digest=sha256:d": `"report":{"source_id":"bundled","digest":"sha256:d"`,
	} {
		recorder := httptest.NewRecorder()
		routes[strings.Split(target, "?")[0]](recorder, authenticatedRequest(http.MethodGet, target, nil))
		if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), want) {
			t.Fatalf("%s = %d %s", target, recorder.Code, recorder.Body.String())
		}
	}
	recorder := httptest.NewRecorder()
	routes[api.StudioSkillReviewDecidePath](recorder, authenticatedRequest(http.MethodPost, api.StudioSkillReviewDecidePath, []byte(`{"source_id":"bundled","digest":"sha256:d","approve":true}`)))
	if recorder.Code != http.StatusOK || backend.decided == nil || !*backend.decided || !strings.Contains(recorder.Body.String(), `"status":"A"`) || !strings.Contains(recorder.Body.String(), `"decided_by":{"kind":"human"`) {
		t.Fatalf("decide = %d %s", recorder.Code, recorder.Body.String())
	}
	if feature := handler.Feature(); feature.Version != 2 || feature.Actions[len(feature.Actions)-1] != string(domain.SkillActionApproveImport) {
		t.Fatalf("feature = %+v", feature)
	}
}
