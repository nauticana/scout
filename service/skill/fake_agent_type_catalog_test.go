package skill

import (
	"context"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
)

// fakeAgentTypeCatalog offers one descriptor per agent type id.
type fakeAgentTypeCatalog map[string]domain.AgentTypeDescriptor

var _ contract.AgentTypeCatalog = fakeAgentTypeCatalog(nil)

func (catalog fakeAgentTypeCatalog) Get(_ context.Context, _ int64, agentTypeID string) (domain.AgentTypeDescriptor, error) {
	descriptor, found := catalog[agentTypeID]
	if !found {
		return descriptor, domain.ErrNotFound
	}
	return descriptor, nil
}

func (catalog fakeAgentTypeCatalog) List(context.Context, int64) ([]domain.AgentTypeDescriptor, error) {
	return nil, nil
}
