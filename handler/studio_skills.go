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
	"time"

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
	// Reviews mounts the import review routes; nil leaves them out.
	Reviews contract.SkillImportReviews
	// Limits bounds an archive's files; its MaxFileBytes also bounds the upload itself.
	Limits domain.SkillSourceLimits
}

// Feature is the manifest entry a product adds to StudioHandler.Features when it mounts these routes.
func (h *StudioSkillsHandler) Feature() api.StudioFeature {
	return api.StudioFeature{ID: StudioFeatureSkills, Version: 2, Object: domain.SkillAuthorizationObject, Actions: []string{
		string(domain.SkillActionView), string(domain.SkillActionImport), string(domain.SkillActionImportArtifact),
		string(domain.SkillActionApproveImport),
	}}
}

// Routes returns the skill routes.
func (h *StudioSkillsHandler) Routes() map[string]http.HandlerFunc {
	routes := map[string]http.HandlerFunc{
		api.StudioSkillsPath:            query(&h.AbstractHandler, h.typeSkills),
		api.StudioSkillImportPath:       h.importPackage,
		api.StudioSkillVersionsPath:     query(&h.AbstractHandler, h.versions),
		api.StudioSkillDiffPath:         query(&h.AbstractHandler, h.diff),
		api.StudioSkillLoadsPath:        query(&h.AbstractHandler, h.loads),
		api.StudioSkillSourcesPath:      query(&h.AbstractHandler, h.sources),
		api.StudioSkillSourceImportPath: command(&h.AbstractHandler, h.importSource),
	}
	if h.Reviews != nil {
		routes[api.StudioSkillReviewsPath] = query(&h.AbstractHandler, h.reviews)
		routes[api.StudioSkillReviewPath] = query(&h.AbstractHandler, h.review)
		routes[api.StudioSkillReviewDecidePath] = command(&h.AbstractHandler, h.decide)
	}
	return routes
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
	return apiSkillImport(result), nil
}

func (h *StudioSkillsHandler) importSource(ctx context.Context, actor domain.StudioActor, request api.SkillSourceImportRequest) (any, error) {
	result, err := h.Backend.ImportSource(ctx, actor, request.SourceID, request.DryRun)
	if err != nil {
		return nil, err
	}
	return apiSkillImport(result), nil
}

func (h *StudioSkillsHandler) typeSkills(ctx context.Context, actor domain.StudioActor, query url.Values) (any, error) {
	versions, err := h.Backend.TypeSkills(ctx, actor, query.Get("agent_type"))
	if err != nil {
		return nil, err
	}
	return apiSkillVersions(versions), nil
}

func (h *StudioSkillsHandler) loads(ctx context.Context, actor domain.StudioActor, query url.Values) (any, error) {
	from, fromErr := time.Parse(time.RFC3339, query.Get("from"))
	to, toErr := time.Parse(time.RFC3339, query.Get("to"))
	if fromErr != nil || toErr != nil {
		return nil, badRequest("from and to must be RFC 3339 times")
	}
	count, err := h.Backend.LoadCount(ctx, actor, query.Get("agent_name"), query.Get("version"), query.Get("skill_id"), from, to)
	if err != nil {
		return nil, err
	}
	return api.SkillLoadCount{Settled: count.Settled, Loaded: count.Loaded}, nil
}

func (h *StudioSkillsHandler) sources(ctx context.Context, actor domain.StudioActor, _ url.Values) (any, error) {
	sources, err := h.Backend.Sources(ctx, actor)
	if err != nil {
		return nil, err
	}
	items := make([]api.SkillSource, 0, len(sources))
	for _, source := range sources {
		items = append(items, api.SkillSource{
			SourceID: source.SourceID, Locator: source.Locator, Digest: source.Digest, ImportedAt: optionalTime(source.ImportedAt),
			Readable: source.Readable, Skills: apiSkillReferences(source.Skills),
		})
	}
	return items, nil
}

func (h *StudioSkillsHandler) reviews(ctx context.Context, actor domain.StudioActor, _ url.Values) (any, error) {
	reviews, err := h.Reviews.Reviews(ctx, actor)
	if err != nil {
		return nil, err
	}
	items := make([]api.SkillImportReview, 0, len(reviews))
	for _, review := range reviews {
		items = append(items, apiSkillImportReview(review))
	}
	return items, nil
}

func (h *StudioSkillsHandler) review(ctx context.Context, actor domain.StudioActor, query url.Values) (any, error) {
	review, err := h.Reviews.Review(ctx, actor, query.Get("source_id"), query.Get("digest"))
	if err != nil {
		return nil, err
	}
	item := apiSkillImportReview(review)
	if review.Status == domain.SkillImportPending {
		report := apiSkillImport(review.Report)
		item.Report, item.Skills = &report, apiSkillVersions(review.Skills)
	}
	return item, nil
}

func (h *StudioSkillsHandler) decide(ctx context.Context, actor domain.StudioActor, request api.SkillImportDecision) (any, error) {
	review, err := h.Reviews.Decide(ctx, actor, request.SourceID, request.Digest, request.Approve)
	if err != nil {
		return nil, err
	}
	return apiSkillImportReview(review), nil
}

func (h *StudioSkillsHandler) versions(ctx context.Context, actor domain.StudioActor, query url.Values) (any, error) {
	versions, err := h.Backend.Versions(ctx, actor, query.Get("skill_id"))
	if err != nil {
		return nil, err
	}
	return apiSkillVersions(versions), nil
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

func apiSkillVersions(versions []domain.SkillDefinition) []api.SkillVersion {
	items := make([]api.SkillVersion, 0, len(versions))
	for _, version := range versions {
		item := api.SkillVersion{
			SkillID: version.SkillID, Version: version.Version, DisplayName: version.DisplayName, Summary: version.Summary,
			Procedure: version.Procedure, Tools: nonNil(version.Tools), Files: make([]api.SkillFile, 0, len(version.Files)),
			RegisteredAt: version.RegisteredAt,
		}
		for _, file := range version.Files {
			item.Files = append(item.Files, api.SkillFile{
				Path: file.Path, Kind: string(file.Kind), SHA256: file.SHA256, SizeBytes: file.SizeBytes,
				MediaType: file.MediaType, Signed: file.Signature != "", PathKeys: file.PathKeys,
			})
		}
		if derived := version.DerivedFrom; derived != nil {
			item.DerivedFrom = &api.SkillReference{SkillID: derived.SkillID, Version: derived.Version}
		}
		if origin := version.Origin; origin != nil {
			item.Origin = &api.SkillOrigin{Kind: string(origin.Kind), Locator: origin.Locator, Revision: origin.Revision, Digest: origin.Digest, License: origin.License}
		}
		items = append(items, item)
	}
	return items
}

func apiSkillImport(result domain.SkillImport) api.SkillImport {
	return api.SkillImport{
		SourceID: result.SourceID, Digest: result.Digest, Unchanged: result.Unchanged, DryRun: result.DryRun, Pending: result.Pending,
		Skills: apiSkillReferences(result.Skills), Registered: apiSkillReferences(result.Registered),
		Added: nonNil(result.Added), Changed: nonNil(result.Changed), Removed: nonNil(result.Removed),
	}
}

func apiSkillImportReview(review domain.SkillImportReview) api.SkillImportReview {
	item := api.SkillImportReview{
		SourceID: review.SourceID, Digest: review.Digest, Locator: review.Locator, Status: string(review.Status),
		RequestedBy: principalItem(review.RequestedBy), RequestedAt: review.RequestedAt, DecidedAt: optionalTime(review.DecidedAt),
	}
	if review.DecidedBy.ID != "" {
		decided := principalItem(review.DecidedBy)
		item.DecidedBy = &decided
	}
	return item
}
