package handler

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"

	"github.com/nauticana/keel/common"
	keelhandler "github.com/nauticana/keel/handler"
	"github.com/nauticana/keel/model"

	"github.com/nauticana/scout/api"
	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
	"github.com/nauticana/scout/service/skill"
)

// StudioFeatureSkills is the Studio feature StudioSkillsHandler serves.
const StudioFeatureSkills = "skills"

// StudioSkillsHandler serves importing skill packages and reading their versions.
type StudioSkillsHandler struct {
	keelhandler.AbstractHandler
	Backend contract.SkillPackages
	// Limits bounds an archive's files; its MaxFileBytes also bounds the upload itself.
	Limits domain.SkillSourceLimits
}

// Feature is the manifest entry a product adds to StudioHandler.Features when it mounts these routes.
func (h *StudioSkillsHandler) Feature() api.StudioFeature {
	return api.StudioFeature{ID: StudioFeatureSkills, Version: 1, Object: domain.SkillAuthorizationObject, Actions: []string{
		string(domain.SkillActionView), string(domain.SkillActionImport), string(domain.SkillActionImportArtifact),
	}}
}

// Routes returns the skill routes.
func (h *StudioSkillsHandler) Routes() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		api.StudioSkillImportPath:   h.importPackage,
		api.StudioSkillVersionsPath: query(&h.AbstractHandler, h.versions),
		api.StudioSkillDiffPath:     query(&h.AbstractHandler, h.diff),
	}
}

func (h *StudioSkillsHandler) importPackage(w http.ResponseWriter, r *http.Request) {
	if !h.RequireMethod(w, r, http.MethodPost) {
		return
	}
	session, ok := h.RequireSession(w, r)
	if !ok {
		return
	}
	result, err := h.upload(r, session)
	if err != nil {
		writeServiceError(&h.AbstractHandler, w, r, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, result)
}

func (h *StudioSkillsHandler) upload(r *http.Request, session *model.UserSession) (any, error) {
	actor, err := sessionActor(session)
	if err != nil {
		return nil, err
	}
	limits, err := h.Limits.Resolved()
	if err != nil || h.Backend == nil {
		return nil, errors.Join(domain.ErrNotReady, err)
	}
	dryRun := false
	if raw := r.URL.Query().Get("dry_run"); raw != "" {
		if dryRun, err = strconv.ParseBool(raw); err != nil {
			return nil, badRequest("dry_run must be true or false")
		}
	}
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, int64(limits.MaxFileBytes)))
	if err != nil {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			return nil, keelhandler.NewAPIError(http.StatusRequestEntityTooLarge, "the package is larger than agent_skill_file_max_bytes")
		}
		return nil, badRequest("the package cannot be read")
	}
	var source contract.SkillSource
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch media {
	case "application/zip":
		archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
		if err != nil {
			return nil, badRequest("the package is not a zip archive")
		}
		source = skill.FSSkillSource{FS: archive, Limits: limits}
	case "text/markdown", "text/plain":
		source = skill.FileList{{Path: skill.PackageFile, Data: body}}
	default:
		return nil, keelhandler.NewAPIError(http.StatusUnsupportedMediaType, "send application/zip, text/markdown, or text/plain")
	}
	sourceID := r.URL.Query().Get("source_id")
	result, err := h.Backend.Import(r.Context(), actor, sourceID, "upload:"+sourceID, source, dryRun)
	if err != nil {
		return nil, err
	}
	return api.SkillImport{
		SourceID: result.SourceID, Digest: result.Digest, Unchanged: result.Unchanged, DryRun: result.DryRun,
		Skills: apiSkillReferences(result.Skills), Registered: apiSkillReferences(result.Registered),
		Added: nonNil(result.Added), Changed: nonNil(result.Changed), Removed: nonNil(result.Removed),
	}, nil
}

func (h *StudioSkillsHandler) versions(ctx context.Context, actor domain.StudioActor, query url.Values) (any, error) {
	versions, err := h.Backend.Versions(ctx, actor, query.Get("skill_id"))
	if err != nil {
		return nil, err
	}
	items := make([]api.SkillVersion, 0, len(versions))
	for _, version := range versions {
		item := api.SkillVersion{
			SkillID: version.SkillID, Version: version.Version, DisplayName: version.DisplayName, Summary: version.Summary,
			Procedure: version.Procedure, Tools: nonNil(version.Tools), Files: make([]api.SkillFile, 0, len(version.Files)),
		}
		for _, file := range version.Files {
			item.Files = append(item.Files, api.SkillFile{
				Path: file.Path, Kind: string(file.Kind), SHA256: file.SHA256, SizeBytes: file.SizeBytes,
				MediaType: file.MediaType, Signed: file.Signature != "", PathKeys: file.PathKeys,
			})
		}
		items = append(items, item)
	}
	return items, nil
}

func (h *StudioSkillsHandler) diff(ctx context.Context, actor domain.StudioActor, query url.Values) (any, error) {
	diff, err := h.Backend.Diff(ctx, actor, query.Get("skill_id"), query.Get("from"), query.Get("to"))
	if err != nil {
		return nil, err
	}
	return api.SkillDiff{
		SkillID: diff.SkillID, From: diff.From, To: diff.To, Fields: nonNil(diff.Fields),
		Added: nonNil(diff.Added), Changed: nonNil(diff.Changed), Removed: nonNil(diff.Removed),
	}, nil
}

func apiSkillReferences(references []domain.SkillReference) []api.SkillReference {
	items := make([]api.SkillReference, 0, len(references))
	for _, reference := range references {
		items = append(items, api.SkillReference{SkillID: reference.SkillID, Version: reference.Version})
	}
	return items
}
