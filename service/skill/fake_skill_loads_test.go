package skill

import (
	"context"
	"time"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
)

// fakeSkillLoads answers Runs with a fixed count for tenant 1.
type fakeSkillLoads struct {
	contract.SkillLoads
	count domain.SkillRunCount
}

func (loads fakeSkillLoads) Runs(_ context.Context, tenantID int64, _, _, _ string, _, _ time.Time) (domain.SkillRunCount, error) {
	if tenantID != 1 {
		return domain.SkillRunCount{}, domain.ErrForbidden
	}
	return loads.count, nil
}
