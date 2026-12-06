package handler

import (
	"context"
	"time"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
)

// fakeSkillPackages records the files an import read and serves fixed skills and one review.
type fakeSkillPackages struct {
	files   []domain.SkillSourceFile
	dryRun  bool
	decided *bool
}

var (
	_ contract.SkillPackages      = (*fakeSkillPackages)(nil)
	_ contract.SkillImportReviews = (*fakeSkillPackages)(nil)
)

func (f *fakeSkillPackages) Import(ctx context.Context, actor domain.StudioActor, sourceID, _ string, source contract.SkillSource, dryRun bool) (domain.SkillImport, error) {
	if actor.TenantID != 7 {
		return domain.SkillImport{}, domain.ErrForbidden
	}
	files, err := source.Files(ctx)
	f.files, f.dryRun = files, dryRun
	return domain.SkillImport{SourceID: sourceID, DryRun: dryRun, Skills: []domain.SkillReference{{SkillID: "render", Version: "abc"}}}, err
}

func (*fakeSkillPackages) Imported(context.Context, int64, string) ([]domain.SkillReference, error) {
	return nil, nil
}

func (*fakeSkillPackages) Versions(context.Context, domain.StudioActor, string) ([]domain.SkillDefinition, error) {
	return []domain.SkillDefinition{{SkillID: "render", Version: "abc", Files: []domain.SkillFile{{Path: "SKILL.md", Kind: domain.SkillFileProcedure, Signature: "s"}},
		RegisteredAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), DerivedFrom: &domain.SkillReference{SkillID: "render", Version: "1"},
		Origin: &domain.SkillOrigin{Kind: domain.SkillOriginRepository, Locator: "https://example.test/skills", Revision: "r1"}}}, nil
}

func (f *fakeSkillPackages) TypeSkills(ctx context.Context, actor domain.StudioActor, agentTypeID string) ([]domain.SkillDefinition, error) {
	if agentTypeID != "editor" {
		return nil, domain.ErrNotFound
	}
	return f.Versions(ctx, actor, "")
}

func (*fakeSkillPackages) LoadCount(_ context.Context, _ domain.StudioActor, _, _, _ string, from, to time.Time) (domain.SkillRunCount, error) {
	return domain.SkillRunCount{Settled: int64(to.Sub(from).Hours()), Loaded: 3}, nil
}

func (*fakeSkillPackages) Sources(context.Context, domain.StudioActor) ([]domain.SkillSourceStatus, error) {
	return []domain.SkillSourceStatus{{SourceID: "bundled", Locator: "embedded:skills", Readable: true}}, nil
}

func (*fakeSkillPackages) ImportSource(_ context.Context, _ domain.StudioActor, sourceID string, dryRun bool) (domain.SkillImport, error) {
	return domain.SkillImport{SourceID: sourceID, DryRun: dryRun, Pending: !dryRun, Changed: []string{"render/SKILL.md"}}, nil
}

func (*fakeSkillPackages) Required(context.Context, int64) (bool, error) { return true, nil }

func (*fakeSkillPackages) Hold(context.Context, domain.StudioActor, string, string, string, []domain.SkillSourceFile) error {
	return nil
}

func (f *fakeSkillPackages) Reviews(ctx context.Context, actor domain.StudioActor) ([]domain.SkillImportReview, error) {
	review, err := f.Review(ctx, actor, "bundled", "sha256:d")
	return []domain.SkillImportReview{review}, err
}

func (f *fakeSkillPackages) Review(ctx context.Context, actor domain.StudioActor, sourceID, digest string) (domain.SkillImportReview, error) {
	skills, _ := f.Versions(ctx, actor, "")
	return domain.SkillImportReview{SourceID: sourceID, Digest: digest, Status: domain.SkillImportPending,
		RequestedBy: domain.PrincipalRef{Kind: domain.PrincipalHuman, ID: "41"}, Report: domain.SkillImport{SourceID: sourceID, Digest: digest}, Skills: skills}, nil
}

func (f *fakeSkillPackages) Decide(_ context.Context, actor domain.StudioActor, sourceID, digest string, approve bool) (domain.SkillImportReview, error) {
	if actor.Principal.ID == "41" {
		return domain.SkillImportReview{}, domain.ErrForbidden
	}
	f.decided = &approve
	return domain.SkillImportReview{SourceID: sourceID, Digest: digest, Status: domain.SkillImportApproved,
		RequestedBy: domain.PrincipalRef{Kind: domain.PrincipalHuman, ID: "41"}, DecidedBy: actor.Principal, DecidedAt: time.Now()}, nil
}

func (*fakeSkillPackages) Diff(_ context.Context, _ domain.StudioActor, skillID, from, to string) (domain.SkillDiff, error) {
	return domain.SkillDiff{SkillID: skillID, From: from, To: to, Changed: []string{"scripts/render.py"}}, nil
}

func (*fakeSkillPackages) Artifacts(context.Context, domain.Principal) ([]domain.SkillArtifactLink, error) {
	return nil, nil
}
