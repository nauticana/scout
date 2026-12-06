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
