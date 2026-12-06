package handler

import (
	"context"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
)

// fakeSkillPackages records the files an import read.
type fakeSkillPackages struct {
	files  []domain.SkillSourceFile
	dryRun bool
}

var _ contract.SkillPackages = (*fakeSkillPackages)(nil)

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
	return []domain.SkillDefinition{{SkillID: "render", Version: "abc", Files: []domain.SkillFile{{Path: "SKILL.md", Kind: domain.SkillFileProcedure, Signature: "s"}}}}, nil
}

func (*fakeSkillPackages) Diff(_ context.Context, _ domain.StudioActor, skillID, from, to string) (domain.SkillDiff, error) {
	return domain.SkillDiff{SkillID: skillID, From: from, To: to, Changed: []string{"scripts/render.py"}}, nil
}

func (*fakeSkillPackages) Artifacts(context.Context, domain.Principal) ([]domain.SkillArtifactLink, error) {
	return nil, nil
}
