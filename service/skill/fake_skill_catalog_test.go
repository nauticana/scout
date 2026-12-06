package skill

import (
	"context"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
)

// fakeSkillCatalog serves one origin for every catalog version.
type fakeSkillCatalog struct {
	contract.SkillCatalog
	origin domain.SkillOrigin
}

func (catalog fakeSkillCatalog) Get(_ context.Context, skillID, version string) (domain.SkillDefinition, error) {
	return domain.SkillDefinition{SkillID: skillID, Version: version, Origin: &catalog.origin}, nil
}
