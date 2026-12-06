package skill

import (
	"context"
	"errors"
	"testing"

	"github.com/nauticana/scout/domain"
)

type separationFunc func(int64) (bool, error)

func (function separationFunc) Required(_ context.Context, tenantID int64) (bool, error) {
	return function(tenantID)
}

func TestHeldImportRegistersOnlyAfterASecondPersonApproves(t *testing.T) {
	tables, packages, store := newPackages(domain.SkillActionImport, domain.SkillActionImportArtifact, domain.SkillActionView, domain.SkillActionApproveImport)
	reviews := &TableSkillImportReviews{Packages: packages}
	packages.Reviews = reviews
	ctx := context.Background()
	report, err := packages.Import(ctx, skillActor, "editing", "upload:editing", FileList(renderFiles()), false)
	if err != nil || !report.Pending || len(tables.committed.versions) != 0 || len(store.Objects) != len(renderFiles()) {
		t.Fatalf("a reviewed import is held and registers nothing, got %+v, %v, objects %d", report, err, len(store.Objects))
	}
	review, err := reviews.Review(ctx, skillActor, "editing", report.Digest)
	if err != nil || review.Status != domain.SkillImportPending || len(review.Skills) != 2 || len(review.Report.Added) != 5 || review.RequestedBy != skillActor.Principal {
		t.Fatalf("review = %+v, %v", review, err)
	}
	if _, err = reviews.Decide(ctx, skillActor, "editing", report.Digest, true); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("the requester cannot approve their own import, got %v", err)
	}
	service := domain.StudioActor{TenantID: 1, Principal: domain.PrincipalRef{Kind: domain.PrincipalService, ID: "job"}}
	if _, err = reviews.Decide(ctx, service, "editing", report.Digest, true); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("only a person decides, got %v", err)
	}
	second := domain.StudioActor{TenantID: 1, Principal: domain.PrincipalRef{Kind: domain.PrincipalHuman, ID: "8"}}
	decided, err := reviews.Decide(ctx, second, "editing", report.Digest, true)
	if err != nil || decided.Status != domain.SkillImportApproved || decided.DecidedBy != second.Principal {
		t.Fatalf("decided = %+v, %v", decided, err)
	}
	imported, err := packages.Imported(ctx, 1, "editing")
	if err != nil || len(imported) != 2 || len(store.Objects) != 3 {
		t.Fatalf("approval registers the held files and removes them, got %v, %v, objects %d", imported, err, len(store.Objects))
	}
	if _, err = reviews.Decide(ctx, second, "editing", report.Digest, false); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a decided review is not decided again, got %v", err)
	}
	if listed, err := reviews.Reviews(ctx, second); err != nil || len(listed) != 1 {
		t.Fatalf("reviews = %+v, %v", listed, err)
	}
}

func TestHeldImportIsRejectedTamperProofAndOptional(t *testing.T) {
	tables, packages, store := newPackages(domain.SkillActionImport, domain.SkillActionImportArtifact, domain.SkillActionView, domain.SkillActionApproveImport)
	reviews := &TableSkillImportReviews{Packages: packages}
	packages.Reviews = reviews
	ctx := context.Background()
	second := domain.StudioActor{TenantID: 1, Principal: domain.PrincipalRef{Kind: domain.PrincipalHuman, ID: "8"}}
	report, err := packages.Import(ctx, skillActor, "editing", "x", FileList(renderFiles()), false)
	if err != nil {
		t.Fatal(err)
	}
	store.Overwrite(reviews.prefix(1, "editing", report.Digest)+"/render/scripts/render.py", []byte("evil"))
	if _, err = reviews.Decide(ctx, second, "editing", report.Digest, true); !errors.Is(err, domain.ErrConflict) || len(tables.committed.versions) != 0 {
		t.Fatalf("held files changed in storage are refused, got %v", err)
	}
	rejected, err := reviews.Decide(ctx, second, "editing", report.Digest, false)
	if err != nil || rejected.Status != domain.SkillImportRejected || len(store.Objects) != 0 || len(tables.committed.versions) != 0 {
		t.Fatalf("rejection registers nothing and removes the held files, got %+v, %v", rejected, err)
	}
	_, unprivileged, _ := newPackages(domain.SkillActionView)
	if _, err = (&TableSkillImportReviews{Packages: unprivileged}).Decide(ctx, second, "editing", report.Digest, true); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("deciding needs APPROVE_IMPORT, got %v", err)
	}
	reviews.Separation = separationFunc(func(tenantID int64) (bool, error) { return tenantID != 1, nil })
	direct, err := packages.Import(ctx, skillActor, "editing", "x", FileList(renderFiles()), false)
	if err != nil || direct.Pending || len(tables.committed.versions) != 2 {
		t.Fatalf("a tenant that does not review imports registers at once, got %+v, %v", direct, err)
	}
}
