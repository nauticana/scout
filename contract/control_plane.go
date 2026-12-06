package contract

import (
	"context"
	"time"

	"github.com/nauticana/scout/domain"
)

// AgentVersionRepository stores immutable tenant agent definitions.
type AgentVersionRepository interface {
	// Publish persists a new immutable agent definition version.
	Publish(ctx context.Context, tenantID int64, definition domain.AgentDefinition) error
	// Get returns one immutable agent definition version.
	Get(ctx context.Context, tenantID int64, agentID, version string) (domain.AgentDefinition, error)
	// List returns the published versions for an agent.
	List(ctx context.Context, tenantID int64, agentID string) ([]domain.AgentDefinition, error)
}

// AgentDefinitionReader reads one immutable definition; AgentVersionRepository satisfies it.
type AgentDefinitionReader interface {
	Get(ctx context.Context, tenantID int64, agentID, version string) (domain.AgentDefinition, error)
}

// AgentPublicationStore atomically persists an immutable definition and compiled graph.
type AgentPublicationStore interface {
	// Publish stores the definition and graph in one transaction.
	Publish(ctx context.Context, tenantID int64, definition domain.AgentDefinition, graph domain.ExecutionGraph) error
}

// AgentCompiler converts an agent definition into an executable graph.
type AgentCompiler interface {
	// Compile validates a definition and produces an immutable execution graph.
	Compile(ctx context.Context, definition domain.AgentDefinition) (domain.ExecutionGraph, error)
}

// ExecutionGraphRepository stores compiled execution graphs.
type ExecutionGraphRepository interface {
	// Put persists a compiled graph by tenant, agent, and version.
	Put(ctx context.Context, tenantID int64, graph domain.ExecutionGraph) error
	// Get returns a compiled graph by tenant, agent, and version.
	Get(ctx context.Context, tenantID int64, agentID, version string) (domain.ExecutionGraph, error)
}

// ExecutionGraphCache provides low-latency access to compiled graphs.
type ExecutionGraphCache interface {
	// Get returns a cached graph and whether it was found.
	Get(ctx context.Context, tenantID int64, agentID, version string) (domain.ExecutionGraph, bool, error)
	// Put caches a graph under its immutable version.
	Put(ctx context.Context, tenantID int64, graph domain.ExecutionGraph) error
	// Invalidate removes cached graphs matching an immutable version.
	Invalidate(ctx context.Context, tenantID int64, agentID, version string) error
}

// ToolRegistry manages immutable tenant tool contracts.
type ToolRegistry interface {
	// Register publishes an immutable tenant-scoped tool contract.
	Register(ctx context.Context, tenantID int64, tool domain.ToolDefinition) error
	// Get returns a tenant-scoped tool contract by immutable version.
	Get(ctx context.Context, tenantID int64, toolID, version string) (domain.ToolDefinition, error)
	// List returns the tool contracts available to an agent.
	List(ctx context.Context, tenantID int64, agentID, agentVersion string) ([]domain.ToolDefinition, error)
}

// ToolBinder pins registered tool versions to one immutable agent version.
type ToolBinder interface {
	// Bind is all or nothing: an unregistered version is ErrNotFound, and rebinding
	// a tool at a different version is ErrConflict.
	Bind(ctx context.Context, tenantID int64, agentID, agentVersion string, tools []domain.ToolReference) error
}

// SkillRegistry manages immutable tenant skills; publication binds them to agent versions.
type SkillRegistry interface {
	// Register publishes an immutable tenant-scoped skill version.
	Register(ctx context.Context, tenantID int64, skill domain.SkillDefinition) error
	// EnsureProfile creates the skill's profile before its first version; an existing
	// profile with a different display name is ErrConflict.
	EnsureProfile(ctx context.Context, tenantID int64, skillID, displayName string) error
	// Get returns a tenant-scoped skill by immutable version.
	Get(ctx context.Context, tenantID int64, skillID, version string) (domain.SkillDefinition, error)
	// List returns the skills an agent version binds, ordered by skill id.
	List(ctx context.Context, tenantID int64, agentID, agentVersion string) ([]domain.SkillDefinition, error)
}

// SkillSource lists the files of a skill source, such as a folder or an object storage prefix.
type SkillSource interface {
	Files(ctx context.Context) ([]domain.SkillSourceFile, error)
}

// SkillPackages imports skill packages into a tenant's registry, keeping every member's
// hash, and serves their versions and artifacts. Calls taking an actor authorize AGENT_SKILL.
type SkillPackages interface {
	// Import registers the source's new versions and records it as the source's last import;
	// a dry run reports the same without writing.
	Import(ctx context.Context, actor domain.StudioActor, sourceID, locator string, source SkillSource, dryRun bool) (domain.SkillImport, error)
	// Imported returns the versions the source's last import defined, ordered by skill id.
	Imported(ctx context.Context, tenantID int64, sourceID string) ([]domain.SkillReference, error)
	// Versions returns the skill's versions with their files, newest first.
	Versions(ctx context.Context, actor domain.StudioActor, skillID string) ([]domain.SkillDefinition, error)
	// Diff compares two versions of one skill.
	Diff(ctx context.Context, actor domain.StudioActor, skillID, from, to string) (domain.SkillDiff, error)
	// Artifacts links the artifacts of the skills the principal's pinned release binds.
	Artifacts(ctx context.Context, principal domain.Principal) ([]domain.SkillArtifactLink, error)
	// TypeSkills returns the skill versions an agent type offers.
	TypeSkills(ctx context.Context, actor domain.StudioActor, agentTypeID string) ([]domain.SkillDefinition, error)
	// LoadCount counts a release's runs settled in [from, to) and those that loaded the skill.
	LoadCount(ctx context.Context, actor domain.StudioActor, agentID, agentVersion, skillID string, from, to time.Time) (domain.SkillRunCount, error)
	// Sources lists the tenant's imported sources and those the server reads itself.
	Sources(ctx context.Context, actor domain.StudioActor) ([]domain.SkillSourceStatus, error)
	// ImportSource imports a source the server reads itself; a dry run reports its drift.
	ImportSource(ctx context.Context, actor domain.StudioActor, sourceID string, dryRun bool) (domain.SkillImport, error)
}

// SkillImportSeparation says whether a tenant holds skill imports for a second person.
type SkillImportSeparation interface {
	Required(ctx context.Context, tenantID int64) (bool, error)
}

// SkillImportReviews holds an import until a second person decides it. Hold keeps the exact
// files; Decide registers them on approval, by someone other than the requester.
type SkillImportReviews interface {
	Required(ctx context.Context, tenantID int64) (bool, error)
	Hold(ctx context.Context, actor domain.StudioActor, sourceID, locator, digest string, files []domain.SkillSourceFile) error
	// Reviews lists the tenant's reviews, newest first.
	Reviews(ctx context.Context, actor domain.StudioActor) ([]domain.SkillImportReview, error)
	// Review returns one review; a pending one carries what approving it would register.
	Review(ctx context.Context, actor domain.StudioActor, sourceID, digest string) (domain.SkillImportReview, error)
	Decide(ctx context.Context, actor domain.StudioActor, sourceID, digest string, approve bool) (domain.SkillImportReview, error)
}

// SkillCatalog holds immutable platform skill versions no tenant owns. A tenant
// uses one by registering a copy whose DerivedFrom names it; releases bind tenant
// versions only.
type SkillCatalog interface {
	// Register publishes an immutable catalog version. It carries no eval set or
	// DerivedFrom; its Requires name registered catalog versions, which each tenant
	// copy must hold copies of, and its Origin, when set, pins the external source.
	Register(ctx context.Context, skill domain.SkillDefinition) error
	// EnsureProfile creates the skill's profile before its first version; an existing
	// profile with a different display name is ErrConflict.
	EnsureProfile(ctx context.Context, skillID, displayName string) error
	// Get returns a catalog version.
	Get(ctx context.Context, skillID, version string) (domain.SkillDefinition, error)
	// Derived lists the tenant versions copied from a catalog version, across
	// tenants, so a withdrawal or fix can find them.
	Derived(ctx context.Context, origin domain.SkillReference) ([]domain.TenantSkillReference, error)
	// Dependents lists the catalog versions requiring one, so a withdrawal finds them.
	Dependents(ctx context.Context, required domain.SkillReference) ([]domain.SkillReference, error)
	// Imported lists the catalog versions whose origin has the locator or the digest,
	// so a withdrawn, relicensed, or compromised upstream skill finds the versions
	// built from it; Derived then finds their tenant copies.
	Imported(ctx context.Context, locator, digest string) ([]domain.SkillReference, error)
}

// GuardrailConfigRepository stores versioned tenant guardrail policies.
type GuardrailConfigRepository interface {
	// Publish persists a new immutable guardrail configuration.
	Publish(ctx context.Context, tenantID int64, agentID string, config domain.GuardrailConfig) error
	// Get returns the guardrails pinned to an agent version.
	Get(ctx context.Context, tenantID int64, agentID, agentVersion string) (domain.GuardrailConfig, error)
}

// TenantPolicyRepository provides tenant-specific runtime limits.
type TenantPolicyRepository interface {
	// GetRuntimePolicy returns the current tenant execution limits.
	GetRuntimePolicy(ctx context.Context, tenantID int64) (domain.TenantRuntimePolicy, error)
}

// TenantPolicyPublisher stores an immutable runtime policy version and makes it the tenant's current one.
// Republishing a version with different limits is ErrConflict.
type TenantPolicyPublisher interface {
	PublishRuntimePolicy(ctx context.Context, tenantID int64, version domain.RuntimePolicyVersion) error
}

// ModelAccessWriter grants and revokes a tenant's access to one model.
// Routing reads the granted set, so a model a product uses outside an agent
// definition — a probe, an embedder, a classifier — is only routable once it is
// granted. Grant is idempotent; a repeated grant only updates the priority class.
type ModelAccessWriter interface {
	Grant(ctx context.Context, tenantID int64, reference domain.ModelReference, priorityClass domain.PriorityClass) error
	Revoke(ctx context.Context, tenantID int64, reference domain.ModelReference) error
}

// AgentVersionTrafficManager controls tenant agent canaries and rollback.
type AgentVersionTrafficManager interface {
	// ResolveVersion selects an agent version using the tenant's traffic policy.
	ResolveVersion(ctx context.Context, request domain.VersionRequest) (string, error)
	// SetCanary assigns a percentage of tenant traffic to a canary version.
	SetCanary(ctx context.Context, tenantID int64, agentID, version string, percentage int) error
	// Promote makes a tested version the tenant's default.
	Promote(ctx context.Context, tenantID int64, agentID, version string) error
	// Rollback restores the tenant's previous stable version.
	Rollback(ctx context.Context, tenantID int64, agentID string) error
}

// ReviewedAgentVersionTrafficManager changes traffic only when the requested
// release is still the deployed stable or canary release.
type ReviewedAgentVersionTrafficManager interface {
	ReweightCanary(ctx context.Context, tenantID int64, agentID, version string, percentage int) error
	PromoteDeployed(ctx context.Context, tenantID int64, agentID, version string) error
	EndCanary(ctx context.Context, tenantID int64, agentID string) (string, error)
}

// AgentVersionResolutionExplainer is an optional AgentVersionTrafficManager
// capability that reports which precedence rule selected the version so audit
// and usage records can carry it.
type AgentVersionResolutionExplainer interface {
	// ExplainVersion resolves like ResolveVersion and names the winning rule.
	ExplainVersion(ctx context.Context, request domain.VersionRequest) (domain.AgentVersionResolution, error)
}

// AgentDeploymentStore persists a tenant agent's stable and canary traffic policy.
type AgentDeploymentStore interface {
	// Get returns the deployment; ErrNotFound when the agent has none.
	Get(ctx context.Context, tenantID int64, agentID string) (domain.AgentDeployment, error)
	// SetCanary assigns a percentage of new conversations to version.
	SetCanary(ctx context.Context, tenantID int64, agentID, version string, percentage int) error
	// Promote makes version stable and clears the canary.
	Promote(ctx context.Context, tenantID int64, agentID, version string) error
	// RestorePrevious clears the canary or, without one, restores the version
	// published before the current stable; it returns the version now stable.
	RestorePrevious(ctx context.Context, tenantID int64, agentID string) (string, error)
}

// AgentPublisher coordinates publication of immutable agent versions.
type AgentPublisher interface {
	// Publish validates, compiles, persists, and makes a version eligible for traffic.
	Publish(ctx context.Context, tenantID int64, definition domain.AgentDefinition) error
}
