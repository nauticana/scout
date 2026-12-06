package skill

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/nauticana/keel/common"
	"github.com/nauticana/keel/port"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
)

const (
	qSkillReviewHold   = "scout_skill_review_hold"
	qSkillReviewGet    = "scout_skill_review_get"
	qSkillReviewList   = "scout_skill_review_list"
	qSkillReviewDecide = "scout_skill_review_decide"

	skillReviewColumns = `source_id, digest, locator, status_code, requested_kind, requested_id, requested_at, decided_kind, decided_id, decided_at`

	// maxListedReviews bounds Reviews to the newest reviews of a tenant.
	maxListedReviews = 100
)

var skillReviewQueries = map[string]string{
	qSkillReviewHold: `
INSERT INTO skill_import_review (partner_id, source_id, digest, locator, status_code, requested_kind, requested_id)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (partner_id, source_id, digest) DO UPDATE
   SET locator = EXCLUDED.locator, status_code = EXCLUDED.status_code, requested_kind = EXCLUDED.requested_kind,
       requested_id = EXCLUDED.requested_id, requested_at = CURRENT_TIMESTAMP, decided_kind = NULL, decided_id = NULL, decided_at = NULL`,
	qSkillReviewGet: `
SELECT ` + skillReviewColumns + `
  FROM skill_import_review
 WHERE partner_id = ? AND source_id = ? AND digest = ?`,
	qSkillReviewList: `
SELECT ` + skillReviewColumns + `
  FROM skill_import_review
 WHERE partner_id = ?
 ORDER BY requested_at DESC, source_id
 LIMIT ` + fmt.Sprint(maxListedReviews),
	qSkillReviewDecide: `
UPDATE skill_import_review
   SET status_code = ?, decided_kind = ?, decided_id = ?, decided_at = CURRENT_TIMESTAMP
 WHERE partner_id = ? AND source_id = ? AND digest = ? AND status_code = ?`,
}

// TableSkillImportReviews is the SkillImportReviews over skill_import_review. A held import's
// files wait in the packages' object storage under the tenant's pending prefix, so approval
// registers exactly the content that was requested.
type TableSkillImportReviews struct {
	Packages *TableSkillPackages
	// Separation says which tenants review imports; nil reviews every tenant's.
	Separation contract.SkillImportSeparation

	once sync.Once
	qs   port.QueryService
}

var _ contract.SkillImportReviews = (*TableSkillImportReviews)(nil)

func (reviews *TableSkillImportReviews) init(ctx context.Context) error {
	if reviews.Packages == nil || reviews.Packages.Storage == nil {
		return fmt.Errorf("%w: skill import reviews need skill packages with object storage", domain.ErrNotReady)
	}
	if err := reviews.Packages.init(ctx); err != nil {
		return err
	}
	reviews.once.Do(func() { reviews.qs = reviews.Packages.DB.GetQueryService(ctx, skillReviewQueries) })
	return nil
}

func (reviews *TableSkillImportReviews) Required(ctx context.Context, tenantID int64) (bool, error) {
	if reviews.Separation == nil {
		return true, nil
	}
	return reviews.Separation.Required(ctx, tenantID)
}

// Hold stores the files and opens, or reopens, the review of this source content.
func (reviews *TableSkillImportReviews) Hold(ctx context.Context, actor domain.StudioActor, sourceID, locator, digest string, files []domain.SkillSourceFile) error {
	if err := reviews.init(ctx); err != nil {
		return err
	}
	prefix := reviews.prefix(actor.TenantID, sourceID, digest)
	for _, file := range files {
		if err := reviews.Packages.Storage.PutObject(ctx, prefix+"/"+file.Path, bytes.NewReader(file.Data), "application/octet-stream", nil); err != nil {
			return fmt.Errorf("hold %s of skill source %s: %w", file.Path, sourceID, err)
		}
	}
	if _, err := reviews.qs.Query(ctx, qSkillReviewHold, actor.TenantID, sourceID, digest, locator, string(domain.SkillImportPending),
		string(actor.Principal.Kind), actor.Principal.ID); err != nil {
		return fmt.Errorf("hold import of skill source %s: %w", sourceID, err)
	}
	return nil
}

func (reviews *TableSkillImportReviews) Reviews(ctx context.Context, actor domain.StudioActor) ([]domain.SkillImportReview, error) {
	if err := reviews.init(ctx); err != nil {
		return nil, err
	}
	if err := reviews.Packages.authorize(ctx, actor, domain.SkillActionView); err != nil {
		return nil, err
	}
	result, err := reviews.qs.Query(ctx, qSkillReviewList, actor.TenantID)
	if err != nil {
		return nil, fmt.Errorf("list skill import reviews: %w", err)
	}
	listed := make([]domain.SkillImportReview, 0, len(result.Rows))
	for _, row := range result.Rows {
		listed = append(listed, reviews.scan(row))
	}
	return listed, nil
}

// Review returns one review; while it is pending, also what approving it would register.
func (reviews *TableSkillImportReviews) Review(ctx context.Context, actor domain.StudioActor, sourceID, digest string) (domain.SkillImportReview, error) {
	if err := reviews.init(ctx); err != nil {
		return domain.SkillImportReview{}, err
	}
	if err := reviews.Packages.authorize(ctx, actor, domain.SkillActionView); err != nil {
		return domain.SkillImportReview{}, err
	}
	review, err := reviews.get(ctx, actor.TenantID, sourceID, digest)
	if err != nil || review.Status != domain.SkillImportPending {
		return review, err
	}
	parsed, report, err := reviews.held(ctx, actor.TenantID, review)
	review.Report, review.Skills = report, parsed.Skills
	return review, err
}

// Decide approves or rejects a pending review. The decider is a person other than the requester
// holding APPROVE_IMPORT; approval registers the held files before the review is closed, so a
// failed registration leaves it pending.
func (reviews *TableSkillImportReviews) Decide(ctx context.Context, actor domain.StudioActor, sourceID, digest string, approve bool) (domain.SkillImportReview, error) {
	if err := reviews.init(ctx); err != nil {
		return domain.SkillImportReview{}, err
	}
	if err := reviews.Packages.authorize(ctx, actor, domain.SkillActionApproveImport); err != nil {
		return domain.SkillImportReview{}, err
	}
	review, err := reviews.get(ctx, actor.TenantID, sourceID, digest)
	switch {
	case err != nil:
		return review, err
	case review.Status != domain.SkillImportPending:
		return review, fmt.Errorf("%w: the import of skill source %s is already decided", domain.ErrConflict, sourceID)
	case actor.Principal.Kind != domain.PrincipalHuman || actor.Principal == review.RequestedBy:
		return review, fmt.Errorf("%w: a person other than the requester decides a skill import", domain.ErrForbidden)
	}
	status := domain.SkillImportRejected
	if approve {
		status = domain.SkillImportApproved
		parsed, report, err := reviews.held(ctx, actor.TenantID, review)
		if err != nil {
			return review, err
		}
		if err = reviews.Packages.apply(ctx, actor.TenantID, sourceID, review.Locator, parsed, report); err != nil {
			return review, err
		}
	}
	if _, err = reviews.qs.Query(ctx, qSkillReviewDecide, string(status), string(actor.Principal.Kind), actor.Principal.ID,
		actor.TenantID, sourceID, digest, string(domain.SkillImportPending)); err != nil {
		return review, fmt.Errorf("decide import of skill source %s: %w", sourceID, err)
	}
	storage, prefix := reviews.Packages.Storage, reviews.prefix(actor.TenantID, sourceID, digest)+"/"
	keys, err := storage.ListObjects(ctx, prefix, 0)
	if err != nil {
		return review, fmt.Errorf("list held files of skill source %s: %w", sourceID, err)
	}
	for _, key := range keys {
		if err = storage.DeleteObject(ctx, key); err != nil {
			return review, fmt.Errorf("remove held file %s: %w", key, err)
		}
	}
	return reviews.get(ctx, actor.TenantID, sourceID, digest)
}

// held reads a pending review's files back and plans them, refusing content that changed in storage.
func (reviews *TableSkillImportReviews) held(ctx context.Context, tenantID int64, review domain.SkillImportReview) (SkillPackage, domain.SkillImport, error) {
	source := ObjectSkillSource{Storage: reviews.Packages.Storage, Prefix: reviews.prefix(tenantID, review.SourceID, review.Digest), Limits: reviews.Packages.Reader.Limits}
	files, err := source.Files(ctx)
	if err != nil {
		return SkillPackage{}, domain.SkillImport{}, err
	}
	parsed, report, err := reviews.Packages.plan(ctx, tenantID, review.SourceID, files)
	if err == nil && parsed.Digest != review.Digest {
		err = fmt.Errorf("%w: the held files of skill source %s are not the content under review", domain.ErrConflict, review.SourceID)
	}
	return parsed, report, err
}

func (reviews *TableSkillImportReviews) get(ctx context.Context, tenantID int64, sourceID, digest string) (domain.SkillImportReview, error) {
	result, err := reviews.qs.Query(ctx, qSkillReviewGet, tenantID, sourceID, digest)
	if err != nil {
		return domain.SkillImportReview{}, fmt.Errorf("read import review of skill source %s: %w", sourceID, err)
	}
	if len(result.Rows) == 0 {
		return domain.SkillImportReview{}, fmt.Errorf("%w: import review of skill source %s", domain.ErrNotFound, sourceID)
	}
	return reviews.scan(result.Rows[0]), nil
}

func (*TableSkillImportReviews) scan(row []any) domain.SkillImportReview {
	return domain.SkillImportReview{
		SourceID: common.AsString(row[0]), Digest: strings.TrimSpace(common.AsString(row[1])), Locator: common.AsString(row[2]),
		Status:      domain.SkillImportReviewStatus(strings.TrimSpace(common.AsString(row[3]))),
		RequestedBy: domain.PrincipalRef{Kind: domain.PrincipalKind(common.AsString(row[4])), ID: common.AsString(row[5])}, RequestedAt: common.AsTime(row[6]),
		DecidedBy: domain.PrincipalRef{Kind: domain.PrincipalKind(common.AsString(row[7])), ID: common.AsString(row[8])}, DecidedAt: common.AsTime(row[9]),
	}
}

// prefix is where a held import's files wait; hashing the source id keeps it out of the key.
func (*TableSkillImportReviews) prefix(tenantID int64, sourceID, digest string) string {
	return fmt.Sprintf("scout/skill/%d/pending/%s/%s", tenantID, common.Sha256Hex(sourceID), strings.TrimPrefix(digest, "sha256:"))
}
