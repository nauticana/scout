# Scout engineering reference

Scout is a shared Go foundation for building multi-tenant agent platforms. It defines provider-neutral domain types, application interfaces, reusable services, and a portable keel schema. Downstream applications supply product behavior, adapters, and deployable binaries.

Scout implements product-neutral behavior behind its public contracts, including reusable Studio HTTP handlers and MCP protocol adapters. It contains no deployable binary, product workflow, model provider, queue, cache, or frontend.

Scout is licensed under the [Apache License 2.0](../LICENSE).

## Contents

| Area | Sections |
|---|---|
| Foundations | [Repository contract](#repository-contract), [architecture](#architecture), [interfaces](#interface-map), [shared services](#shared-service-implementations) |
| Product surfaces | [Agent Studio](#agent-studio-contract), [agent runtime](#agent-runtime), [MCP](#mcp-extension-contract) |
| Adoption | [Downstream composition](#create-a-downstream-platform), [database schema](#database-schema), [configuration and providers](#configuration-and-providers) |
| Runtime | [Model routing](#model-routing-and-inference), [reliability](#reliability-and-isolation), [knowledge and tools](#knowledge-and-tools) |
| Governance | [Principals and scopes](#principals-and-scoped-configuration), [decisions and approvals](#governed-decisions-approvals-and-credentials), [agent organization](#agent-types-lifecycle-and-delegation) |
| Delivery | [Release safety](#release-safety), [evaluation](#quality-evaluation-and-rollout-gates), [testing](#testing-strategy), [implementation order](#recommended-implementation-order) |

## Repository contract

| Path | Purpose |
|---|---|
| `api/` | Versioned wire DTOs for the `studio-v2` HTTP and `mcp-v1` envelope profiles |
| `domain/` | Provider-neutral values exchanged across platform boundaries |
| `contract/` | Interfaces implemented or composed by downstream applications |
| `service/` | Product-neutral implementations of Scout contracts, injected by downstream composition |
| `handler/` | HTTP-only Agent Studio compatibility adapter |
| `mcp/` | MCP server, provider, envelope, resource, and conformance helpers |
| `provider/` | Outbound model and media vendor adapters behind `contract.ModelProvider` |
| `schema/` | Database-neutral table definitions compiled by keel, split into selectable modules |
| `internal/` | Mechanisms with no downstream call site, including shared test fakes |
| `doc/` | Database reference and one design reference per mechanism, linked from this guide |
| `doc/api_surface.md` | Agent Studio HTTP compatibility reference |
| `TODO.md` | Work still open |
| `migration_guide.json` | Versioned upgrade history; this guide documents only the current state |
| `go.mod` | Module identity and the pinned keel schema compiler tool |

Placement follows two questions. A package sits at the repository root when it crosses a boundary — inbound (`handler/`, `mcp/`), outbound (`provider/`) — or when it is shared language (`domain/`, `contract/`, `api/`, `schema/`). A package sits under `service/` when a downstream constructs and injects it; if no downstream ever names the type, it belongs in `internal/` instead. Each `service/` package maps to one `contract/` file.

Scout owns agent-platform vocabulary and invariants. [keel](https://github.com/nauticana/keel) owns horizontal infrastructure.

| Concern | Owner |
|---|---|
| Agent definitions, Studio drafts, prompt inheritance, releases, execution graphs, turns, usage, tools, knowledge, guardrails | Scout domain and contracts |
| Product-specific behavior, prompt content, baseline selection, workflows, and approval rules | Downstream application |
| Database repository, named query service, transactions, ID generation | keel |
| HTTP server, authentication, authorization, envelopes, generic REST | keel |
| Agent Studio lifecycle service, handler contract, and `studio-v2` adapter | Scout |
| Worker lifecycle, polling, leases, health endpoints | keel |
| MCP server, transports, protocol DTO projection, envelopes, and provider registration | Scout |
| MCP authentication, authorization, quota, client IP, secrets, and HTTP infrastructure | keel |
| MCP product definitions, caller context, and tool/resource/prompt operations | Scout domain and contracts |
| Flags, runtime configuration, secret providers, storage, cache | keel |
| Provider adapters and composition factories | Downstream application |

Do not add a Scout abstraction that duplicates a keel primitive. Add reusable horizontal behavior to keel; add agent-domain behavior to Scout; keep product behavior downstream.

## Architecture

Use separate control and data planes even when an initial deployment runs them in one process.

- The control plane publishes immutable agent, tool, guardrail, knowledge, policy, and rollout versions.
- The data plane admits turns, reserves budget, dispatches durable work, restores state, executes pinned graphs, and returns guarded output.
- Model, embedding, retrieval, and tool access pass through governed application interfaces.
- Workers checkpoint durable state before acknowledging work or refreshing a cache.
- Agent-version canaries and platform-release rings remain independent.

Recommended deployable roles:

| Binary | Responsibility | Scale signal |
|---|---|---|
| `control-api` | Agent Studio administration and immutable publication | Administrative request rate |
| `conversation-api` | Authentication, admission, reply subscription, client streaming | Connections and admitted turns |
| `runtime-worker` | Fair turn execution and durable checkpoints | Queue depth and execution latency |
| `platform-worker` | Compilation, compatibility runs, agent evaluations, scheduled release activations, rollout advancement | Pending control-plane jobs |
| `model-gateway` | Provider routing, quotas, capacity, output streaming | Tokens and provider latency |
| `tool-gateway` | Authorization, credentials, egress, retries, validation | Tool calls and dependency health |
| `mcp-server` | MCP tools/resources backed by application services | MCP sessions and calls |

A small installation may combine API roles, but background work remains in worker binaries. Never start durable or long-running goroutines from an HTTP handler.

## Core invariants

1. Every operation is tenant-scoped at the API, service, persistence, queue, cache, vector, and audit boundaries.
2. Published definitions are immutable; edits create a new version.
3. Draft and shared prompt edits use independent, explicit optimistic revisions.
4. Runtime reads only immutable definitions selected through an alias and deployment.
5. A conversation pins its agent, guardrail, tool, and knowledge versions.
6. The durable session store is authoritative; cache loss affects latency, not correctness.
7. Queue delivery is at least once; stable idempotency keys make step effects replay-safe.
8. Raw model or tool output never reaches a client before guardrail approval.
9. Model and tool credentials come from keel secret providers and never from agent definitions.
10. Every governed operation carries a resolved `domain.Principal`; the zero value is never authorized.
11. Inherited configuration may only narrow: a child scope that broadens what it inherits fails publication.
12. Policy fails closed: no match, no policy, or an evaluator error is a deny, and an obligation with no enforcer fails the call.
13. Work needing a human suspends and resumes; it never fails for lack of an approver, and never proceeds without one.
14. Credentials resolve per principal just in time; two agents on one tool version never share an identity.
15. An instance is never born broader than its type, and a running instance is never auto-upgraded.
16. Delegation only narrows: depth, budget, and scope shrink each hop, and a target already in the chain is refused.
17. Cost is stored as `int64` minor units with an explicit currency and currency exponent, attributed to a principal and scope.
18. Large inputs, outputs, state, and audit payloads live in object storage; relational rows store a URI and digest.
19. Provider selection occurs in composition factories controlled by `flag` values.

## Interface map

The interfaces are deliberately smaller than a complete runtime. Implement only the contracts required by a downstream vertical slice.

| File | Main contracts | Downstream responsibility |
|---|---|---|
| `contract/control_plane.go` | `AgentVersionRepository`, `AgentCompiler`, `AgentPublisher`, registries, traffic manager | Validate, compile, publish, and activate immutable definitions |
| `contract/studio.go` | Prompt compiler, baseline selector, draft validator/tester, kind/model catalogs, published resolver | Inject product rules and governed test execution |
| `contract/studio_http.go` | `AgentStudioHTTPBackend`, `StudioAuthorizer`, traffic, delegation, usage, pause, turn control (`StudioTurnControlBackend`), and runs (`StudioRunsBackend.Trace`) backends | Extend the shared service only where product behavior is required |
| `contract/studio_*.go`, `governance.go`, `pilot.go`, `publish_review.go`, `agent_evaluation.go`, `agent_comparison.go`, `production_review.go`, `agent_health.go` | Studio feature backends (among them `StudioCompareBackend`, `StudioEvaluationGateBackend`, `StudioReviewBackend`, `StudioHealthBackend`), `GovernanceSource`, `TriggerBindingVerifier`, `CharterObjects`, `PositionResolver`, `PublishSeparation`, `PublishReviewEvaluator`, `AgentDocumentCodec`, `AgentTemplateStore`, golden case and agent evaluation stores and queue, `DraftCaseExecutor`, `EvaluationBaselineStore`, `ProductionReviewIntake`, `AgentAlertNotifier` | Supply enterprise governance, trigger bindings, Charter object ids, positions, separation-of-duty rules, the document namespace, and alert delivery |
| `contract/agent_runtime.go` | `AgentExecutor`, `PricedAgent`, `ModelPricer`, provider factory, `ModelEndpointSource`, prompt renderer, run recorder/query/purger, `RunTraceQuery`, `CharterActionSource` | Execute, price, and record one published agent's work |
| `contract/mcp.go` | Server description, tool/resource/prompt operations, field catalog | Expose product capabilities through Scout MCP adapters |
| `contract/data_plane.go` | `ConversationIngress`, `ConversationRuntime`, dispatcher, requeuer, scheduler, weights, session, reply, step, record ports, `TurnCanceller`, `TurnStopper`, `TurnControl` (with takeover, operator acts, handback, and finish), `TurnControlWatcher`, `OperatorEntryReader`, `TurnHoldLapser` | Admit and execute turns with replay, streaming, fenced ownership, and people operating held turns |
| `contract/call_outcome.go` | `CallOutcomeStore`, `ToolOutcomeLookup`, `ToolOutcomeReconciler`, `OperationSeparation` | Record every non-read-only tool call before it leaves, answer a held call's outcome by idempotency key, and decide who may attest an unknown outcome |
| `contract/model_runtime.go` | Router, candidate catalog, capacity snapshots, gateway, provider registry, stream, serving signals | Govern provider selection and inference |
| `contract/tool_gateway.go` | Authorization, credentials, egress, transport, retry, fenced circuit breaker | Govern every external tool effect |
| `contract/guardrail.go` | `GuardrailEnforcer`, streaming sessions, classifiers, rule compiler, approval gate | Apply pinned policy at model and tool boundaries |
| `contract/knowledge.go` | Ingestor, loader/decoder/chunker, embedding, vector index, retriever, manifest, alias, CDC | Build and query immutable tenant knowledge versions |
| `contract/isolation.go` | Rate, budget (`TenantBudgetManager`, `PrincipalBudgetSpend`, `OperatorBudget`), execution, loop, cost, concurrency, latency-budget controls | Enforce tenant, agent, and fleet limits |
| `contract/release.go` | Compatibility runs, rollout state, leases, pins, bundles, drain, drills | Protect platform releases |
| `contract/evaluation.go`, `rubric_judge.go` | Manifests, golden sets, evaluators, `RubricJudge`, the production `HumanReviewQueue`, gate decisions, sampling, calibration | Supply rubrics, truth, and business outcomes |
| `contract/observability.go` | Audit sink, runtime metrics, observation recorder, label sink, tenant ledger | Export bounded fleet metrics and exact tenant accounting |
| `contract/principal.go` | `PrincipalResolver`, `PrincipalAuthorizer`, `DelegationVerifier`, external principal source | Resolve the acting subject and evaluate it against keel authorization objects |
| `contract/scope.go` | `ScopeRepository`, `ResourceMerger`, `NarrowingChecker`, `EffectiveConfigCompiler`, `PrincipalLimits`, release repository | Bind versioned configuration to a scope and freeze its compiled result |
| `contract/policy.go` | `PolicyDecisionPoint`, `PolicyResolver`, `ObligationEnforcer` | Decide whether a governed action is allowed, and enforce what rides along |
| `contract/restriction.go` | `RestrictionLayerReader`, `RestrictionLayerWriter` | Hold platform- and tenant-wide prohibitions that apply on top of every release |
| `contract/approval.go`, `approval_revision.go`, `approval_routing.go` | `ApprovalStore`, `ApprovalInbox`, `ApprovalDesk`, `ApproverRouter`, `EscalationPolicy`, `Notifier`, `EvidenceArchive`, `ProposalRevisions`, `ApproverResolver` | Resolve roles and positions to approvers, park work a human owes, route it, and resume on the verdict, including an edited call |
| `contract/mcp_confirmation.go` | `MCPConfirmationChecker`, `MCPConfirmedRunner`, `MCPConfirmationStore`, `MCPInboxAuthorizer`, `MCPInboxViewer` | Re-authorize, run, and record an MCP tool call a person confirmed |
| `contract/agent_type.go` | `AgentTypeRepository`, `AgentTypeService`, `AgentLifecycle`, `AgentVersionQuarantine`, capability packages | Publish templates, instantiate agents from them, and own their state |
| `contract/delegation.go` | `DelegationGrantRepository`, `DelegationAuthorizer`, `AgentInvoker`, `WorkItemStore` | Bound who may hand work to whom, and address work to a principal |
| `contract/health.go` | `HealthProbe` | Expose dependency readiness to composition code |

The `domain/` package contains transport- and provider-neutral DTOs. Provider SDK types must not cross these interfaces. `domain/` holds values and their small value-object methods (code validation such as `TurnStatus.Valid`, `TurnOwner.Check`); business behavior belongs to `service/`, `handler/`, or `mcp/`, where it can be injected and replaced.

## Shared service implementations

The `contract` package remains flat so consumers use one stable import path. Concrete implementations are grouped by responsibility, one package per contract file:

| Package | Contract | Implementations | Injected boundaries |
|---|---|---|---|
| `service/controlplane` | `control_plane.go`, `studio*.go`, `agent_type.go`, `governance.go`, `publish_review.go` | `StudioService`, `StudioDelegations`, `StudioGovernance`, `StudioGuardrails`, `StudioPublishReviews`, `StudioDraftComments`, `StudioApprovalRouting`, `StudioEvaluationGate`, `StudioPortability`, `StudioTemplates`, `TableAgentTemplateStore`, `BasePublishSeparation`, `ReleaseActivations`, `ReleaseActivationWorker`, `PromptRepository`, `AgentPublisher`, `PromptCompiler`, `PromptDraftAssembler`, `ModelCatalog`, `ModelAccess`, `AgentProvisioner`, `AgentTypeStore` | Keel database, baseline selection, product validation/testing, kind/model catalogs |
| `service/dataplane` | `base_data_plane.go`, `agent_health.go`, `run_trace_store.go` | `TurnRuntime`, `ToolLoopExecutor`, `TableLoopJournal`, `TurnIngress`, `QueueTurnDispatcher`, `FairTurnScheduler`, `DurableSessionStore`, `StepIdempotencyStore`, `ObjectStateStore`, `SessionCoordinator`, `DefinitionResolver`, `StepExecutorRegistry`, `AgentStepExecutor`, `TableWorkItemStore`, `StudioUsage`, `StudioLimits`, `StudioPause`, `StudioTurnControl`, `TableTurnControl`, `TurnHoldLapseWorker`, `CallOutcomeSweeper`, `TableCallOutcomeStore`, `MemoryCallOutcomeStore`, `TurnSettlementWriter`, `TableRunTrace`, `AgentHealth`, `AgentHealthWorker`, memory caches, `MemoryReplyHub`, `StreamPump`, `MemoryTurnControl`, `MemoryTurnFences`, `TurnLedger` | Durable stores, object storage, non-authoritative caches, metrics, guardrails, and step executors |
| `service/charter` | `runtime.go`, `governance_source.go`, `agent_document.go`, `run_actions.go`, `unit_scopes.go`, `document_objects.go` | `Runtime`, `Admission`, `Directory`, `IdentityBinding`, `GovernanceSource`, `PublishSeparation`, `AgentDocuments`, `CapabilityGateway`, `Transport`, `TriggerHandler`, `Adapter`, `Claim`, `RunActions`, `UnitScopes`, `DocumentObjects` | Charter corpus and governed runtime over Scout tools and keel: governance, identity, separation of duties, agent documents, admission, capability invocation, evidence, event delivery, conformance, organization-unit scopes, stored document ids |
| `service/isolation` | `isolation.go` | `ExecutionGovernor`, keel-backed rate-limiter factories, `DistributedTenantRateLimiter`, `LatencyBudgetAllocator`, `BudgetLedger`, `WindowedCostBreaker`, `MemoryLoopDetector`, `ReleaseLimits` | Keel database and cache, admission policy, budget policy, stage latency model, loop detection, and cost circuit breaking |
| `service/knowledge` | `knowledge.go` | `IngestPipeline`, `SectionChunker`, `PlainTextDecoder`, `DocumentDecoder`, `ObjectStorageLoader`, `PolicyRedactor`, `ManifestStore`, `VersionAliaser`, `GarbageCollector`, `PgVectorIndex`, `CachedRetriever`, `ShardedRetriever`, `BatchingEmbedder`, `HybridRetriever`, `TablePinnedKnowledge`, `ReleaseEntitlements` | Object storage, vector database, batch embedding providers, retrieval legs, and rerankers |
| `service/modelgateway` | `model_runtime.go` | `PolicyRouter`, `TableCandidateCatalog`, `MemoryCapacitySnapshotSource`, `SnapshotCache`, `Gateway`, `ResilientGateway`, `HedgingGateway`, `BudgetedGateway`, `GovernedEmbedder`, `ServingSignalCollector`, `ProviderRegistry`, `AdaptiveCapacityScheduler`, lease-owning streams | Rate limiting, capacity scheduling, model providers, and serving-signal export |
| `service/guardrail` | `guardrail.go` | `LayeredEnforcer`, `RuleSetCompiler`, `EvidenceValidator`, bounded output sessions | Classifier providers, approval gates, and safety event sinks |
| `service/release` | `release.go`, `pilot.go` | `RolloutController`, `TableRolloutStateStore`, `PinnedTrafficManager`, `TablePilotResolver`, `StudioTraffic`, `StudioPilots`, `TableConversationReleaseStore`, `SessionDrainer`, `BoundedShadowSampler`, `RollbackDrillHarness`, `ContractTestRunner` | Governed test execution, health evidence, alias switching, and capacity restoration |
| `service/evaluation` | `evaluation.go`, `agent_evaluation.go`, `agent_comparison.go`, `production_review.go`, `rubric_judge.go` | `Runner`, `ReleaseCaseExecutor`, `DraftCaseExecutor`, `ScriptSandbox`, `GoldenSetStore`, `GoldenCaseStore`, `AgentEvaluationStore`, `EvaluationBaselineStore`, `StudioEvaluation`, `AgentEvaluationWorker`, `ReviewQueueStore`, `ReviewIntake`, `StudioReview`, `ManifestBuilder`, `PairedScorer`, `GatewayJudge`, `GatewayRubricJudge`, heuristic evaluators, `TrajectoryScorer`, `SkillSelection`, `GateIssuer`, `GateHealthEvaluator`, `RetrievalScorer`, samplers and calibration | Golden sets, rubrics, judge models, human review, and business outcomes |
| `service/skill` | `control_plane.go`, `agent_runtime.go` | `TableSkillRegistry` (also the release writer that binds skills), `TableSkillCatalog`, `TableSkillLoads`, `UseSkill`, `UseSkillTool`, `Index` | Procedure content, the tenant's tool catalog, and the selection threshold |
| `service/observability` | `observability.go` | `BoundedRuntimeMetrics`, `LabelPolicy`, `TenantHeavyHitters`, `AuditingObservationRecorder`, `TableAuditSink`, `KeelMetricSink`, `VerifyTurnChain`, `VerifyTurnControl` | Metric backends, tenant ledger, and audit sink |
| `service/runtime` | `published_agent_runtime.go`, `studio_runs.go` | `PublishedAgentRuntime`, `PublishedAgentResolver`, `PromptRenderer`, `ProviderAgent`, `PricedAgent`, `MultimodalGenerator`, `AgentRunStore`, `StudioRuns`, `Registry` | Keel database, model pricing, provider factories, and quota accounting |
| `service/policy` | `policy.go`, `restriction.go`, `studio_restriction.go` | `SetEvaluator`, `ReleaseResolver`, `RestrictedResolver`, `TableRestrictionLayers`, `StudioRestrictions` | Optional external evaluators behind the decision point |
| `service/approval` | `approval.go`, `approval_routing.go` | `TableStore`, `Gate`, `ReleaseRouter`, `Resumer`, `BackupEscalation`, `Sweeper` | Keel database, the product's approver directory, notification transport, turn dispatch |
| `service/confirmation` | `store.go`, `executor.go`, `inbox.go`, `result.go` | `TableStore`, `Executor`, `Inbox`, `ToolResult`, `confirmationtest.Store` | Keel database, keel approval and outbox, product checker and runner |
| `service/principal` | `principal.go`, `delegation.go` | `RoleAuthorizer`, `TableResolver`, `ChainVerifier`, `TableGrants`, `GrantAuthorizer` | Keel database, external identity planes |
| `service/scope` | `scope.go` | `Compiler`, `MergerRegistry`, `LatticeChecker`, `TableScopeRepository`, `TableEffectiveReleaseStore`, `Explainer` | Keel database and product-registered resource mergers |
| `service/toolgateway` | `tool_gateway.go` | `GovernedGateway`, `TableToolRegistry`, `SchemaResultValidator`, `BindingAuthorizer`, `BoundCredentialProvider`, `TableCredentialBindings`, and jittered bounded `RetryPolicy` | Tool registry, authorization, credentials, egress, circuit breaking, transport, and result validation |

These services enforce ordering and failure semantics but do not provide no-op infrastructure. Cache failures fall back to durable storage and are reported through `RuntimeMetrics`; durable writes complete before cache invalidation; model capacity is released on every unary or streaming terminal path; and tool calls cannot bypass authorization, egress, circuit, credential, or result validation boundaries.

`dataplane.NewMemorySessionCache` and `NewMemoryGraphCache` expose the bounded internal adapters through public contracts. The owning composition supplies explicit capacity and TTL values and closes the cache at shutdown.

Tests share focused fakes under `fake`, which downstream applications import for their own compositions. Provider adapters, distributed queues, caches, secret stores, and product transports remain separate implementations behind injected contracts.

## Agent Studio contract

Studio separates mutable authoring state from immutable runtime state:

1. `agent_profile` owns identity, logical kind, display name, and the operational kill switch.
2. `agent_draft` owns revisioned model, enabled, and product-extension settings; the agent's governance fields (`agent_governance`) and own guardrail rules (`agent_draft_guardrail`) sit behind the same revision.
3. Prompt compilation folds the platform baseline and the `prompt_section` bindings of every scope on the agent's chain, widest first.
4. `agent_alias` maps a logical tenant role to one named agent and carries the shared prompt-profile revision.
5. Publication freezes compiled prompts, each section with the provenance of the layer that decided it, into canonical `agent_version.definition` JSON.
6. `agent_deployment` selects each agent's stable and optional canary versions; publication deploys every agent unless it names a future `effective_at`, which records an `agent_release_activation` a worker applies later, and a conversation addresses its type's alias target or a named agent of that type.

`controlplane.StudioService` implements `AgentStudioHTTPBackend` and `StudioAuthorizer`. It owns named SQL, per-agent authorization, prompt resolution, common validation, optimistic revisions, creation, rename, archive, kill-switch updates, publication, restore, reset, history, release sections, and lifecycle audit. `handler.StudioHandler` authenticates through keel, derives `domain.StudioActor`, calls one backend method, and maps `studio-v2` DTOs and errors.

Publication has three extension points on `StudioService`. A `contract.PublishGuard` in `Guards` may refuse a publish or restore before its transaction, and a scheduled activation or enabling an agent, offered as an admitted release with `Activation` set; a `contract.DefinitionSection` in `Sections` freezes a named part into `AgentDefinition.Sections`, which the definition digest covers and drift reports as `section:<name>`; a `ReleaseWriter` in `ReleaseWriters` writes inside the publish and restore transaction. Shared Studio features compose through them: `StudioGovernance` is a section and a guard, `StudioGuardrails` a section and a writer, `StudioPublishReviews` a guard and a writer, and `StudioEvaluationGate` a guard that also decides again inside the publish and restore transaction (`controlplane.EvaluationGateGuard`). Composing only one half is refused or leaves a gap, as [Composition](#4-add-http-handlers) states. Where the tenant's `contract.PublishSeparation` requires two-person publish, a publish needs the agent's latest review approved for the candidate digest by a person who authored none of the change, no open draft comment, and a publisher who is not an author unless the separation exception the requester named still excuses them; the publish consumes the review. Restore reviews are a separate track of the same table (`restore_version` set): where the separation also requires restores (`PublishSeparation.Required` with kind `restore`), a restore needs the agent's latest restore review, approved by someone other than its requester for exactly that version and definition digest over the release still active, and a restorer who is not the requester unless the exception the requester named still excuses them; the restore transaction consumes the review. Scheduled activations are not reviewed again. Where restores are reviewed, `release.StudioTraffic` only re-weights the current canary, promotes the current canary or stable, and ends a canary, so no traffic move returns an older release to service.

An agent bound to an `evaluation_gate` setting publishes only on a current passing or overriding decision for the candidate digest, and publish and restore refuse it when no `EvaluationGateGuard` is composed; removing or loosening its gate needs `OVERRIDE_GATE` and `StudioService.Audit` ([evaluation gate](governance.md#evaluation-gate)).

Publication, restore, and scheduled activation also check the release's frozen budget: a cost ceiling must name a catalog currency with its frozen exponent, and every selected model must be priced (`StudioService.Pricer`, which `ModelCatalog` implements) in that currency. The catalog is `scope.CurrencyCatalog` (keel's `geo.Currencies`): `StudioService.Currencies`, `AgentPublisher.Currencies`, `isolation.BudgetLedger.Currencies`, and `dataplane.StudioLimits.Currencies` take one, and each defaults to keel's catalog over its `DB`; `fake.CurrencyCatalog` stands in for tests.

`controlplane.StudioPortability` exports an agent's active release as a Charter `AgentDefinition` document — governance members from the frozen governance section, `derivedFrom` provenance, and `scout:definition`, `scout:agent`, and `scout:digest` extensions carrying the frozen definition, the agent-scope bindings, and byte-exact settings — and imports one as a new agent or over an existing draft. `charter.AgentDocuments` is its codec, with `Namespace` required and `Enterprise` optional. Import re-renders the document and requires byte equality, recomputes the definition and settings digests, checks the type, models, tools, skills, captions, and guardrails against the importing tenant, compiles the bindings over the target scope chain like a settings save, and requires every knowledge and entitlement value and approval route approver to be mapped to one of the tenant's own. Credentials, other scopes' bindings, product binding kinds, and publishers never travel. `controlplane.StudioTemplates` over `StudioService.Templates` (`TableAgentTemplateStore`) keeps immutable, sequentially versioned templates of an agent's own bindings: tenant templates are private until shared with listed tenants or all (`TEMPLATE_PUBLISH`), platform templates register through `RegisterPlatform`, knowledge and entitlement values and approval route approvers become named slots, and a create from a template maps every slot. An imported or template-created draft records its origin in `agent_draft_origin`; every freeze copies it into `AgentDefinition.DerivedFrom`, which the definition digest covers only when set and drift reports as `derived_from`.

Product applications implement `PromptBaselineSelector`, `AgentDraftValidator`, `AgentDraftTestExecutor`, `AgentTypeCatalog` (asked per tenant, so agent types may be tenant data), and `StudioModelCatalog`, and may implement `AgentActivityReporter`. Scout owns the inheritance vocabulary and lifecycle contract but never hard-codes product agent types, prompt text, capability catalogs, or provider construction.

`AgentDraftValidator` receives a `domain.ValidationPhase`: `ValidateDraft` for an ordinary save, `ValidateRelease` before a test or publish. Requirements that only executable state must satisfy — provider credentials, entitlements — belong to the release phase so authoring is never blocked by them.

`controlplane.ModelCatalog` implements `StudioModelCatalog` over `model_definition`, `model_capability`, and `model_price`, so a product only implements that port when it needs tenant scoping or a display scale of its own — decorate the shared catalog rather than replacing it. Modality lives in `model_capability` (one row per modality; a model may serve several) and pricing in `model_price`, which covers tokens, images, video seconds, and grounding searches in currency minor units. Validation rejects a model that is unknown, withdrawn, or does not declare the modality its slot needs. Routing reads `tenant_model_access`, which `AgentProvisioner` and publishing write for the models an agent definition names; `controlplane.ModelAccess.Grant`/`Revoke` writes it for a model a product chooses itself — an embedder, a probe engine, a classifier — idempotently and under a scheduling class.

`AgentActivityReporter` supplies product-owned last-successful-run times per agent id. `ListAgents` merges them with Scout's own Studio test events and reports the newer of the two. Products report only their own executions; Scout records the `TEST` lifecycle event around `AgentDraftTestExecutor.Execute` itself.

### Provisioning and deployment reads

Two services cover the generic control-plane access a product would otherwise re-implement in its own SQL:

- `controlplane.AgentProvisioner` idempotently registers the tenant and seeds agent profiles, drafts, and aliases from `[]domain.AgentSeed`. `TenantIdentity.DefaultPolicy` is written as the tenant's runtime policy only while it has none, so a provisioned tenant can run a turn. Which agents to seed, the policy values, and whether the resulting set is usable, stay product decisions.
- `runtime.DeployedAgentIndex` returns each alias with its operational state and deployed definition, so products can derive readiness views without querying `agent_alias`, `agent_profile`, `agent_draft`, `agent_deployment`, or `agent_version` directly.

See the [Agent Studio API surface](api_surface.md) for the HTTP compatibility profile.

### Shared prompt compiler

Prompts inherit through the same engine as every other scoped resource. A section's layers are the product's `prompt_baseline` row, then the `prompt_section` binding (`config_scope_binding`, resource id `<section id>/<language>`) of each scope on the agent's chain, widest first. `controlplane.PromptCompiler` folds them through `scope.PromptMerger`, and `PromptDraftAssembler` pairs the layers with the text the compiler makes of them; both are free of database and provider dependencies.

1. `A` (append) adds the layer's instruction, and its output contract, a paragraph below what it inherits; a layer may add an output contract alone.
2. `R` (replace) drops everything inherited and needs an instruction.
3. `sealed` is set by the layer's own scope: any narrower layer under it fails with `ErrSealed`, so a company clause cannot be overridden by the agent it constrains.
4. Sections are ordered by display order and then prompt-section id.
5. Each `CompiledPromptSection.Source` is the `domain.Provenance` of the layer that decided it. Provenance is no part of the prompt digest, so a prompt whose text did not change keeps its digest.

`DefinitionDigest` includes agent kind, model provider/model pairs, enabled, canonical extension JSON, sorted compiled-language digests, the bound tools, tool loop, and skills, the settings digest, and every frozen section. Identity, version, revision, publication, and release-note fields are excluded because they do not change runtime behavior. Stored language digests are verified before a definition digest is produced.

```go
compiler := &controlplane.PromptCompiler{}

compiled, err := compiler.Compile(languageCode, resolved.Sections)
if err != nil {
    return err
}

definition.Languages = append(definition.Languages, compiled)
definition.DefinitionDigest, err = compiler.DefinitionDigest(definition)
```

`controlplane.PromptRepository` implements `PromptSourceRepository` over `prompt_baseline` and the bindings of the agent's scope chain (`contract.ScopeRepository`). The injected `PromptBaselineSelector` supplies ordered product keys; Scout selects the first matching baseline per section and never embeds product precedence. A `contract.PromptScopeLayout` places the agent in the tenant's tree; `BasePromptScopeLayout` is the convention `AgentProvisioner` creates — `tenant` → `t:<agent type>` → `a:<agent>` — and the repository, the provisioner, and `StudioService` must share one layout. Studio edits the agent's scope and its type's scope, behind the draft and prompt-profile revisions; a layer of any other scope is read-only. Bindings are temporal, so an edit ends the open binding and binds a new one, and a save that would bind under a sealed layer is refused before anything is written.

`runtime.PublishedAgentResolver` resolves an active alias, or a named agent of the alias's type, to its immutable stable or sticky canary definition, enforces the operational kill switch (the agent's state admits work and its draft is enabled, as a turn requires), and validates the requested language. An empty agent id serves the alias target; a named agent that cannot serve is `ErrNotFound` or a `domain.AgentNotReadyError` (an `ErrNotReady` naming the agent and why: inactive, disabled, unpublished, no text model, or no language) and never falls back to the target, so a queued job can run the writer it named. The choice of agents is `TurnIngress.Selectable`.

## Agent runtime

Between an immutable definition and a provider call sit two shared pieces.

`runtime.PromptRenderer` implements `contract.PromptRenderer`: it turns a definition's `[]domain.CompiledPromptSection` plus a `domain.AgentTask` (task, context, input, output format, past performance) into the payload string a provider receives. Its layout is part of published behavior — an agent validated under one layout produces different output under another — so the renderer is frozen and pinned by a byte-for-byte test. Introduce a second renderer rather than editing it. `runtime.StyleHint` condenses the same sections for media prompts, which take no structured configuration.

`runtime.PublishedAgentRuntime` composes `PublishedAgentResolver`, `AgentProviderFactory`, and `PromptRenderer`. It selects the requested compiled language with an explicit fallback, binds text/image/video executors, and returns immutable release provenance. The live profile state enforced by `PublishedAgentResolver` is the only runtime kill switch; a historical definition's `Enabled` value is never re-applied. `runtime.ProviderAgent` is the reusable executable binding and can be embedded by products that add billing or quota concerns.

`runtime.MultimodalGenerator` composes those executors into one turn: it runs the text executor, then any requested media, and styles the media prompts from the agent's own compiled sections so illustrations match its configured voice. A nil `Image` or `Video` on the `domain.MultimodalTask` means that modality is not requested; requesting one the release has no model for is `ErrNotReady` rather than a silently text-only result, and a media failure fails the whole turn. Products supply `OutputFormat` and `AssetBaseName`; Scout returns `domain.NamedMedia` with an extension derived from the provider's content type, plus each media model's `domain.ModelUsage` (`Image`, `Video`): the asset count or seconds and, for a token-priced image model, its tokens, which `dataplane.PriceModelUsage` prices on that model's own rates.

```go
result, err := runtime.MultimodalGenerator{
    Text: agents.Text(), Image: agents.Image(), Video: agents.Video(),
}.Generate(ctx, domain.MultimodalTask{
    AgentTask:     domain.AgentTask{Task: topic, OutputFormat: "Please generate a blog post in HTML format."},
    Image:         &domain.ImageRequest{Count: 1, AspectRatio: "16:9"},
    AssetBaseName: slug,
})
```

`provider/` holds the concrete inference adapters behind `contract.ModelProvider` and `contract.MediaProvider`. It sits at the repository root because it is an outbound boundary adapter, not an injectable service:

| Adapter | Text | Image | Video |
|---|---|---|---|
| `provider.Anthropic` | Messages API | — | — |
| `provider.OpenAI` | Chat Completions | Images API (GPT Image: size from the aspect ratio, `Quality`, `OutputFormat`, token usage) | — |
| `provider.Google` | Gemini (Vertex ADC or Developer API) | Imagen | Veo |

`provider.OpenAI` with `ProviderID` and `BaseURL` serves an OpenAI-compatible vendor's Chat Completions, text only. `provider.Factory` builds `perplexity` (`https://api.perplexity.ai`) and `xai` (`https://api.x.ai/v1`) this way with the `<provider>_api_key` credential unless `CredentialRefs` names another. Perplexity's top-level `citations` and `search_results` become `ModelResult.Citations`, numbered as the answer's `[n]` markers; malformed ones are `ErrInvalidModelOutput`. xAI serves web search only through its Responses API, so a grounded `xai` call goes there with the `web_search` tool, the conversation as input items, and function tools and JSON schema output as on Chat Completions; `url_citation` annotations and top-level `citations` become `Citations`, and `SearchQueries` counts the `web_search_call` items. xAI cannot bound its searches or take a location, so `MaxSearches` and `Location` are `ErrCapabilityUnsupported`.

Any other provider id is a registered endpoint: `FactoryConfig.Endpoints` (`contract.ModelEndpointSource`, normally `modelgateway.TableEndpointSource`) returns its active `model_provider` row, and one with `protocol_code` `O` (OpenAI compatible) — a self-hosted server such as Ollama's `/v1`, vLLM, or llama.cpp — is served by `provider.OpenAI` for text, model listing, and embeddings; `N` (native) rows are the vendors above, and an unregistered id is `ErrNotFound`. Its key is optional: an empty `credential_ref` sends no `Authorization` header. The URL must be http or https without credentials or query, and its host must be in `FactoryConfig.EndpointAllowlist` (`agent_model_endpoint_allowlist`); every dial re-checks the resolved address, so a listed host name reaches public addresses only and a private address needs its IP or CIDR listed, which also defeats DNS rebinding. Proxies are not used, redirects are refused, a response past `EndpointMaxResponseBytes` fails, and `max_concurrency` bounds the endpoint's calls in this process, a stream holding its slot until its body closes and a waiting call giving up with its context. Such a model is cataloged, priced (a zero `model_price` row is an explicit free price), and granted like any other.

Vertex serves Veo only on regional endpoints, so `FactoryConfig.GoogleVideoLocation` (`Google.VideoLocation`) names the location of `GenerateVideo` where `GoogleLocation` is `global`; `ListModels` then adds the Veo models served there and nothing else. Empty uses `GoogleLocation`.

`Factory.ListModels(ctx, providerID)` (`contract.ModelLister`) returns the model ids a provider serves now, read with the credential its adapters use: OpenAI, xAI and Anthropic through their models endpoints, Google through its base-model list (Vertex or Gemini API). Perplexity publishes no Sonar model list and is `ErrCapabilityUnsupported`.

Credentials, endpoints, and sampling defaults are injected at construction; an adapter never reads configuration and never prices a call — it reports `domain.Usage` in tokens and leaves cost to the product. All three text adapters stream natively: `ModelProvider.Stream` emits one frame per provider text delta and then one terminal frame carrying the tool calls, citations, finish reason, and the usage of the whole call, so a streamed call reports exactly what the unary one does. Where a vendor's frames would drop part of the answer — OpenAI reports web-search annotations only on the complete message — the adapter falls back to one frame followed by `io.EOF` rather than streaming an answer without its sources.

```go
renderer := runtime.PromptRenderer{}
prompt := renderer.Render(definition.AgentID, compiled.Sections, domain.AgentTask{Task: task, InputData: input})

adapter := &provider.Anthropic{APIKey: key} // no sampling parameters unless Temperature is set
result, err := adapter.Generate(ctx, domain.ModelSelection{Provider: provider.AnthropicProviderID, Model: definition.Models.Text.ModelID},
    domain.ModelRequest{Prompt: []byte(prompt), MaxOutputTokens: provider.DefaultMaxOutputTokens})
```

`ModelRequest.Instructions` goes in the vendor's own instruction slot — Chat Completions system message, Anthropic `system`, Gemini `SystemInstruction` — and never into `Prompt` or `Messages`, so framing a call does not change the question it asks. The gateway estimates and budgets it as input, and `BeforeModel` inspects it with the prompt.

Adapters send no sampling parameter by default: several model families reject any non-default `temperature`, and a rejected parameter fails every call. `provider.Factory` forwards `FactoryConfig.Temperature` only to models its `Sampling` lookup accepts — `controlplane.ModelCatalog` answers from the `SM` (sampling) capability code — and to none when no lookup is composed. `agent_temperature` has no default.

`domain.AgentTask.Output` carries a JSON Schema constraint through `ProviderAgent` and `MultimodalGenerator` to the provider; the prompt renderer ignores it. `ProviderAgent` validates the answer against the schema itself, because its provider may be a bare adapter, and returns `ErrInvalidModelOutput` together with the result's usage. `PricedAgent.GenerateText` likewise returns token counts with an error, so an unusable answer can still be billed — `TurnLedger.FailWithUsage` settles the reservation at that usage, finishes the turn `F` (failed), and writes the usage event and `OnSettled` in one transaction. Adapters project a schema onto what their vendor's structured-output mode accepts (Anthropic drops numeric and length bounds; OpenAI uses strict mode only for schemas that close and require every property) while Scout keeps validating the full schema.

`runtime.AgentRunStore` records every settled execution — `C` (completed), `F` (failed), or `X` (cancelled) — only after the tenant, agent, and version (and the digest, when given) match `agent_version`. A run names its turn's request id, recorded once, so a product joins its own outcome to the run; `Runs` pages them newest first with an exclusive id cursor, and `LastRun` feeds Studio's last-run display from completed runs. `TurnLedger.Activity` and `TurnRuntime.Runs` record each terminal turn; `BaseDataPlane` composes the store. Its `Purge` accepts the app-loaded `agent_run_retention_days` value and deletes in bounded batches, so a periodic worker can drain a backlog across ticks instead of one long delete; zero retains activity forever. `runtime.AgentOpsEventStore` records tenant-scoped operational failures that can happen before an agent profile exists. Products supply open task/event names while Scout owns persistence.

`controlplane.ModelCatalog.Cost` prices a `domain.ModelUsage` — input, output, and prefix-cache tokens, generated images, whole video seconds, grounding searches — against `model_price`, returning integer minor units and the catalog currency. Token rates are per million and divide last, so rounding error stays below one minor unit; an unpriced model is an error rather than a free one. Never price usage in floating point: these are money amounts, and the currency exponent belongs to the currency, not the caller.

`runtime.PricedAgent` decorates any `AgentExecutor` with a `ModelPricer` so a task surface can quote work before running it and bill exact usage afterwards, without resolving the catalog itself. Its `GenerateText` returns output text with token counts for callers that do not need the full `ModelResult`, and `Cost` returns minor units with the currency they are denominated in. `PublishedAgentRuntime.ResolvePriced` applies that decoration to all three modalities of a resolved alias at once.

`runtime.For(db)` returns the `Registry` of long-lived services bound to one database — definitions, run store, ops events, deployed index, model catalog — each cached so its named-SQL QueryService compiles once. Hold the registry rather than re-caching services downstream.

`runtime.BaseDraftTester` is a complete `AgentDraftTestExecutor`: quota gate, language selection, execution, pricing, and usage accounting. Products supply the metered resource name and an agent builder, not a subclass. A pricing failure aborts the test — billing at zero is never the safe default — while a ledger write failure is reported through `OnAccountingError` and survived, because an accounting fault must not discard work the owner already saw.

`runtime.ReadinessResolver` narrows `DeployedAgent.Readiness()` with the two checks that live outside Agent Studio: whether the published model is still offered by the catalog, and whether its provider credential exists. Each is evaluated once per tenant and per provider rather than once per agent. A model the catalog does not list is unavailable, never silently ready.

`domain.DeployedAgent.Readiness()` derives `disabled` / `unpublished` / `missing_model` / `ready` from control-plane state alone. Products layer their own checks — model-catalog availability, provider credentials, quota — on top of a `Ready` result instead of re-deriving the base states.

## MCP extension contract

Scout separates product MCP behavior from the MCP protocol implementation:

- `domain.MCPServerDefinition`, `MCPCaller`, and the tool, resource, prompt, result, evidence, and task-reference types contain no `mcp-go` values.
- `contract.MCPToolBackend` combines caller-specific discovery and bounded execution shared with HTTP services and workers.
- `contract.MCPResourceBackend` combines discovery and reads for browsable or URI-addressed product data.
- `contract.MCPPromptBackend` combines discovery and rendering for client-guidance templates; rendering never executes tools.
- `contract.MCPServerDescriber` supplies product values mapped into Scout `mcp.ServerConfig`.

`mcp.BaseCallerResolver` derives `MCPCaller` from authenticated Keel context. Tenant, actor, credential, scopes, client IP, session, transport, and trust state are never accepted as tool arguments. Each `Serve*` method stamps its transport into the request context; an unstamped context is treated as remote, so remote calls fail closed without authentication. Host trust is opt-in through `BaseCallerResolver.TrustHost` and applies only to a locally executed `stdio` composition. `mcp.Authorize` enforces `MCPToolPolicy` scopes before the backend is reached, and the same check hides unusable backend tools from `tools/list`; tools registered directly with `Register` are not caller-scoped; `MCPResourcePolicy` scopes guard `resources/read` and narrow both resource listings the same way. Standard annotations are client hints and never authorization rules. A long-running operation returns `MCPTaskReference` after durable dispatch and completes in a worker.

Registering a backend binds an SDK-neutral contract to the protocol in one call:

```go
srv := scoutmcp.NewServerFor(productDescriber, scoutmcp.BaseCallerResolver{})
if err := srv.RegisterToolBackend(ctx, productToolBackend); err != nil { ... }
if err := srv.RegisterResourceBackend(ctx, productResourceBackend); err != nil { ... }
```

`RegisterToolBackend` registers the tools `MCPToolCatalog.Catalog` returns, independent of any caller; `ListTools` serves `tools/list` only, so a per-caller view that refuses some identity never empties the registered catalog. Resource and prompt catalogs are enumerated once at composition time with `mcp.HostCaller()`, so `ListResources` and `ListPrompts` must return the full catalog for a host-trusted caller and the caller's visible subset for anyone else; a resource outside that subset cannot be read. A resource entry carrying `URITemplate` registers as a template; otherwise it registers as a fixed URI.

An `OutputSchema` tool returns `MCPToolResult.Data` as structured content beside the text envelope. Registration rejects schemas Scout cannot enforce; missing, unencodable, or non-conforming data is a tool error. `ServerConfig.OmitOutputSchemas` keeps the schemas out of `tools/list`, which they otherwise dominate in a large catalog, while every result is still validated against them; the server then registers `get_tool_schema` (`mcp.ToolSchemaToolName`), which answers `{name, input_schema, output_schema}` for one tool exactly as `tools/list` would carry it, and only for a caller whose catalog lists the tool with its scopes held; any other name reads as not found. A backend tool of that name is `ErrConflict` at registration. A tool whose input schema takes `offset` and whose output schema does not name `pagination` gets the `pagination` key (`mcp.PaginationSchema`, the `mcp-v1` `PaginationMeta`), and its `MCPToolResult.Meta.Pagination` is copied into the structured content unless the data carries the key itself. `mcp.PaginationInstructions` explains the key once for the server's instructions.

### Tenant-aware tool listing

A multi-tenant product lists a tool only where the caller could call it. `MCPToolPolicy.Tenant` marks a tool that acts in one tenant; `ActionLevel`, `OwnTenantOnly`, `Grants` (all required, or any one with `AnyGrant` when the call's arguments select the grant), and `Sources` describe what the tenant must admit. `mcp.ToolLister.List(ctx, caller, definitions)` keeps a tool when some tenant from the product's `mcp.TenantView` admits its level, relationship and ready sources, and its principal holds the grants. It reads one keel `GrantSet` per distinct principal through `mcp.GrantReader` (keel's `port.DatabaseRepository`), one readiness per tenant through `mcp.SourceReadiness` (keel's `connect.ReadinessResolver`) only when a tool names sources, and drops grants whose scope `Delegable` refuses in a delegated tenant (keel's `agency.TenantResolver.Delegable`). A host-trusted caller sees every definition; when tenants, grants or sources cannot be read, `List` returns the definitions unchanged with the error, so a failed lookup never hides a tool the call would admit. Listing never authorizes: the backend's `ExecuteTool` checks the tenant, level and grant of every call, and `LookupTool` stays a catalog lookup. The product's `TenantView` resolves its own identities, typically from keel's `agency.TenantResolver`, and maps each tenant's relationship and delegation level to a `Principal` and `ActionLevel`.

A backend reports a failure the client should act on with `MCPToolResult.Error` (`domain.MCPToolError{Code, Message, Details}`) and no other result field. Scout returns an `isError` result whose text and structured content are the same `api.ToolError` object, so a client reads the code and details (a link, choices, a reset time) without parsing prose; error results are exempt from the tool's output schema. A blank code or message, unencodable details, or an error mixed with data is `ErrContractFailed`. `mcp.WrapToolError` renders the same result for directly registered tools.

A backend tool call is checked once, in its handler: the caller must be resolved, and the tool must be in the caller's catalog with its scopes held; the client sees any catalog refusal as an unknown tool. The check reads the catalog through `contract.MCPToolLookup.LookupTool` when the backend implements it, and through one `ListTools` otherwise, so a product whose listing is expensive answers a single tool without building or caching the whole view. `ServerConfig.OnDenied` observes every such refusal: an unresolved caller (`ErrUnauthorized`), a tool outside the caller's catalog, or missing scopes (`ErrForbidden`). The hook runs synchronously on the request, so keep it to auditing; `NewServerFor` does not take it, so build the server with `NewServer`.

`BaseServer.NotifyToolsChanged(ctx, match)` sends `notifications/tools/list_changed` to matching live sessions. Another process requests it with `mcp.PublishToolsChange`; each server instance subscribes with `BaseServer.ToolsChangedHandler`.

`MCPToolResult.Elicit` asks for a form when `Schema` is set, or a URL interaction otherwise. Scout repeats the call with `MCPToolCall.Elicited` and the echoed `State`, using input-required results from protocol 2026-07-28 and `elicitation/create` before it. `MCPCaller.ElicitForm` and `ElicitURL` report supported modes. Unsupported modes are `ErrCapabilityUnsupported`, and malformed answers are refused before execution. Answers and state remain untrusted. Resources added directly with `RegisterResource` stay visible to every caller.

Scout owns `mcp.BaseServer`, `ToolProvider`, `ResourceProvider`, caller resolution, policy authorization, protocol projection, stdio/SSE/Streamable HTTP setup, envelopes, resources, text bundles, field discovery, and manifest conformance checks. Keel remains responsible for authentication middleware, authorization, quota, secrets, trusted client-IP context, and HTTP infrastructure.

Protocol frames and manifest entries belong to `mcp-go`; Scout defines only what a frame carries. That payload is the `mcp-v1` profile in `api/` — `Envelope`, `EnvelopeMeta`, `ProvenanceMeta`, `SourceAttrib`, `PaginationMeta`, and `FieldDescriptor` — projected from the tag-free `domain/` values by `mcp/wire.go`, as `handler/` projects the HTTP profiles.

### Confirmed tool calls

An MCP tool call that must not run until a person confirms it is not a turn, so the turn `approval` module cannot hold it. `confirmation.TableStore.Prepare` records the exact payload, a preview, and the product's authorization requirements under an action digest (`confirmation.ActionDigest`); an identical open action returns the maker's own confirmation and is `ErrConflict` for anyone else. `confirmation.ToolResult` then asks the maker through an elicitation form, or returns the status and the product's inbox link. Set `MCPConfirmationDraft.ApprovalRequired` before preparing a maker-checker action; direct decisions then fail closed before and after `AttachApproval`. Wire `TableStore.DecideApprovalTx` into `approval.Service.OnDecided`.

`Executor.Execute` claims an approved confirmation under a store-clock lease and a new fence, re-checks maker and decider through the product's `contract.MCPConfirmationChecker`, and runs the stored payload, never a re-sent one, through `contract.MCPConfirmedRunner`. A runner error wrapping `domain.ErrEffectUnknown`, a success whose result cannot be stored, a cancellation, or a lost claim never becomes success or a retry: the confirmation is `U` (unknown) until a person the checker admits as reconciler records what happened with `Executor.Reconcile`. `confirmation.Inbox` is the person-facing surface across the tenants a product's `contract.MCPInboxAuthorizer` grants: it lists, decides (directly or through keel's maker-checker request), withdraws, and reconciles, and its `OnDecided` is wired into `approval.Service.OnDecided`. A product worker calls `RunApproved`, `TableStore.MarkLapsed`, `ExpireDue`, and `Purge`. `Executor.Store` is a `contract.MCPConfirmationStore`; `confirmationtest.Store` keeps confirmations in memory under the same guards, so product tests run the real executor without a database, and `confirmationtest.RunStoreSuite` is the conformance suite both stores pass. A confirmed tool declares the result `ToolResult` returns with `confirmation.ResultSchema(preview, result)`, built from the product's preview and executed-result schemas; `confirmation.StatusSchema` is its status enum and `confirmation.Instructions` explains the statuses once for the server's instructions. Credits, tiers and product-specific safety statuses stay in the product's own result schema. See [Confirmed MCP tool calls](governance.md#confirmed-mcp-tool-calls).

### Migrating an existing MCP server

| Replaced | Use |
|---|---|
| `domain.Envelope` | `api.Envelope`, built by `Envelopes.Wrap` |
| JSON tags on `domain.EnvelopeMeta`, `ProvenanceMeta`, `SourceAttrib`, `PaginationMeta` | The `api/` twins; pass domain values to `Envelopes.*` and let the adapter project |
| JSON tags on `domain.FieldDescriptor` | `mcp.WireField` / `mcp.WireFields` before marshaling |
| A per-product `ToolProvider` struct wrapping a definition and handler | `mcp.Tool(definition, handle)`, or `RegisterToolBackend` for a full catalog |
| A per-product scope guard inside each tool handler | `MCPToolPolicy.RequiredScopes`, enforced by `mcp.Authorize` |
| A per-product caller or client-IP lookup | `mcp.BaseCallerResolver` |

A value marshaled straight from `domain/` now emits Go field names. Route it through the `api/` projection before it reaches a client.

## Turn lifecycle

```mermaid
sequenceDiagram
    participant Client
    participant API as Conversation API
    participant Reply as Reply Broker
    participant Queue as Turn Dispatcher
    participant Worker as Runtime Worker
    participant State as Session Coordinator
    participant Gateway as Model or Tool Gateway

    Client->>API: Submit turn with request ID
    API->>API: Authenticate, limit, reserve budget
    API->>Reply: Subscribe by tenant and request
    Reply-->>API: Return opaque reply route
    API->>Queue: Enqueue turn and reply route
    Queue-->>Worker: Lease fairly scheduled work
    Worker->>State: Load durable snapshot through cache
    Worker->>Gateway: Execute governed step
    Gateway-->>Worker: Return guarded result or stream
    Worker->>State: Commit checkpoint and idempotency result
    Worker->>Reply: Publish ordered reply frame
    Reply-->>API: Deliver frame
    API-->>Client: Stream approved output
    Worker->>Queue: Acknowledge completed turn
```

Subscribe before enqueueing so a fast worker cannot publish before the response route exists. Reply frames carry tenant, request, conversation, route, and sequence identity. The reply broker may retain frames briefly for reconnect, while the final result remains durable.

The order of durability inside a turn is fixed: the step idempotency result, then the checkpoint, then guarded intermediate frames, then the terminal result and its settlement, and only then the final frame and the queue acknowledgement. Intermediate frames are deduplicated by sequence, so a replay republishes identical sequences rather than re-executing a step, and the final frame is never client-visible before the record that makes it replayable exists.

### Starting latency budget

Treat these values as an initial measurement plan, not a universal guarantee.

| Stage | p95 target |
|---|---:|
| Edge, authentication, admission, budget | 20–40 ms |
| Reply subscription and durable dispatch | 10–30 ms |
| Fair scheduling and worker lease | 20–50 ms |
| Session and graph cache reads | 5–20 ms |
| Prompt construction and optional retrieval | 50–150 ms |
| Model time to first token | 600–900 ms |
| Output guardrail and reply delivery | 20–60 ms |
| Expected first approved response | 725–1,250 ms |

Measure accepted client bytes through the first approved frame written to the socket. Record admission, queue, state load, retrieval, provider, guardrail, and reply spans separately by tenant tier, model, region, and outcome.

## Create a downstream platform

### 1. Add Scout and keel

Use released module coordinates; never use a local `replace` or filesystem dependency.

```bash
go get github.com/nauticana/scout@<version>
go get github.com/nauticana/keel@v1.3.21
```

Import Scout contracts and keel infrastructure directly:

```go
import (
    keelport "github.com/nauticana/keel/port"
    scoutcontract "github.com/nauticana/scout/contract"
)
```

### 2. Start with a layered layout

```text
cmd/
  httpsrv/                 HTTP composition root
  runtime/                 runtime worker composition root
  platform/                compilation and rollout worker
  mcpsrv/                  MCP composition root
internal/
  common/                  flags and application configuration
  handler/                 HTTP-only adapters and controller wiring
  mcp/                     MCP tool and resource providers
  model/                   product-specific DTOs
  port/                    product-specific interfaces
  service/                 business logic and persistence
  worker/                  keel worker implementations
```

Add only the binaries the product needs. Each `cmd/<binary>/main.go` parses flags, constructs dependencies, and starts one keel runtime. Composition roots contain no business logic.

### 3. Implement services behind interfaces

Choose one vertical slice, such as agent publication or conversation admission, and implement the smallest Scout contract set it requires.

```go
type AgentPublishingService struct {
    DB       keelport.DatabaseRepository
    Versions scoutcontract.AgentVersionRepository
    Compiler scoutcontract.AgentCompiler
}

var _ scoutcontract.AgentPublisher = (*AgentPublishingService)(nil)
```

Services own repositories and query services. Use keel's named SQL pattern: constants name every query, one package-level map holds SQL, and the query service is initialized once. Use keel transactions for multi-statement atomic changes. Never add a database repository interface to Scout.

Return typed sentinel errors from services. HTTP and MCP adapters map those errors at their boundary.

### 4. Add HTTP handlers

Handlers parse and authenticate a request, call one service operation, and shape the response. They do not query tables, construct SQL, enforce business transitions, or start background work.

Prefer keel's handler adapters and `service.HttpBackend` for routing, authentication, authorization, CORS, health, and shutdown:

```go
backend := keelservice.HttpBackend{
    Journal:      journal,
    DB:           db,
    Secrets:      secrets,
    UserService:  users,
    QuotaService: quotas,
}
backend.Handle(controller.GetPublicHandlers(ctx))
backend.Handle(controller.GetAuthenticatedHandlers(ctx))
backend.Run(ctx)
```

Keep `controller.go` as wiring only. If an operation is meaningful without `http.ResponseWriter`, it belongs in a service. Use keel's metadata-driven REST support for ordinary table CRUD; write a custom handler only for a business operation.

For Agent Studio, construct `controlplane.StudioService` with its `Principals` and `Roles` (`principal.TableResolver` and `principal.RoleAuthorizer`), `MaxAgentsPerType` from `agent_studio_max_agents_per_type`, a `Pricer` (`controlplane.ModelCatalog`) so a release with a cost budget can publish, and, with delegation, `Delegations`; then mount every route returned by `handler.StudioHandler.Routes()`. Each optional feature is a `handler.Studio*Handler` over one backend that takes the Studio service as its `contract.StudioAuthorizer` or its `Studio`; mount its routes and append its `Feature()` to `StudioHandler.Features`. Some backends must also join the Studio service or the data plane:

| Feature | Backend | Also compose |
|---|---|---|
| `delegation`, `usage`, `feedback` | `controlplane.StudioDelegations`, `dataplane.StudioUsage`, `dataplane.TurnFeedback` | — |
| `pause` | `dataplane.StudioPause` with the Studio service as `Studio` and the data plane's `Control` as its `Canceller` | `Control`, the data plane's `TableTurnControl`, without which the `suspend` policy is refused, and an optional `Audit` sink for its holds |
| `turn_control` | `dataplane.StudioTurnControl` with the Studio service as `Authorizer`, `principal.TableResolver` and `principal.RoleAuthorizer` as `Principals` and `Roles`, and `Limits` from `ScoutConfig.LiveTurnLimits()` | `Control`, `Budget`, `Estimator`, `Outcomes`, and `Journal` are the data plane's `TableTurnControl`, budget ledger, turn estimator, call outcome store, and loop journal; `Reconciler` (the data plane's) enables `turn/outcome/lookup`; `Separation`, a product `contract.OperationSeparation`, is required to attest, and `Evidence` (a `contract.EvidenceObjectVerifier`) to cite evidence; operator tool calls need `Tools`, `Gateway`, `OperatorBudget` (the budget ledger), and `Dispatch`, and replies and finish `Guardrails`, `Definitions`, and `Publisher` (the reply hub), with `GuardrailConfigs` and `Claims` (the evidence validator) as the release requires; `Audit` is optional |
| `runs` | `runtime.StudioRuns` | `Traces`, optional (`runs/trace` is `503` without it): a `dataplane.TableRunTrace` with the evidence archive holding the loop journal as `Objects`, `Limits` from `ScoutConfig.RunTraceLimits()`, and optionally `charter.RunActions` as `Charter` |
| `traffic` | `release.StudioTraffic` | `Separation`: the same `contract.PublishSeparation` as the publish reviews, or `controlplane.BasePublishSeparation{}` for none |
| `limits` | `dataplane.StudioLimits` | its `ReleaseLimits` is the data plane's `PrincipalLimits` and its `Spend` the data plane's `BudgetLedger` |
| `decisions` | `observability.StudioDecisions` with `principal.TableResolver` and `principal.RoleAuthorizer` as `Principals` and `Roles` | `Audit`, the data plane's `TableAuditSink` |
| `restrictions` | `policy.StudioRestrictions` | `Layers` and `Writer` are one `policy.TableRestrictionLayers` with its rule compiler and audit sink |
| `guardrails` | `controlplane.StudioGuardrails` | in both `Sections` and `ReleaseWriters`, with the runtime enforcer's rule compiler, the restriction reader, `guardrail.DefaultBaseline(...).Rules`, and `observability.TableSafetyEventSink` for safety events |
| `governance` | `controlplane.StudioGovernance` | in both `Sections` and `Guards`; `Required` from `agent_governance_required_fields`, an optional `contract.GovernanceSource` such as `charter.GovernanceSource`, and a `contract.TriggerBindingVerifier`, without which schedule and event triggers are refused |
| `publish_review`, `comments` | `controlplane.StudioPublishReviews`, `controlplane.StudioDraftComments` | reviews in both `Guards` and `ReleaseWriters`, with a `contract.PublishSeparation`: `charter.PublishSeparation` over Charter separation-of-duty constraints (`Restore` names the restore capability; `StudioPublishReviews.Objects` and the `enterprise_agent` module let a review name an exception), or `controlplane.BasePublishSeparation` for every or listed tenants (`Restores` reviews restores too) |
| `approval_routing` | `controlplane.StudioApprovalRouting` | in `Guards`, with the runtime's `contract.ApproverResolver`, the `ToolRegistry`, and the enforcer's `Baseline` and `Restrictions` |
| `portability` | `controlplane.StudioPortability` | `Documents` is `charter.AgentDocuments`; `Guardrails`, without which a document carrying guardrails is refused |
| `templates` | `controlplane.StudioTemplates` | `StudioService.Templates` (`controlplane.TableAgentTemplateStore`) and `TemplateLimits` from `agent_studio_max_templates_per_type` and `agent_studio_max_template_versions`; without `Templates` a create from a template is refused |
| `pilot` | `release.StudioPilots` (`MaxMembers` from `agent_pilot_max_members`) | `release.TablePilotResolver` as `PinnedTrafficManager.Pilots` in the data plane's `Versions`, with the product's `contract.PositionResolver` |
| `evaluation` | `evaluation.StudioEvaluation` over `GoldenCaseStore` (`MaxTurns`, `MaxTools`, and `MaxToolOutputBytes` from `agent_evaluation_case_*`) and `AgentEvaluationStore`, with the Studio service as `Drafts` | `Outputs` reading the evaluation worker's `Outputs` bucket; `MaxTrajectoryBytes` on both from `agent_evaluation_trajectory_max_bytes`; the evaluation worker |
| `compare` | the same `evaluation.StudioEvaluation` behind `handler.StudioCompareHandler` | `BaselineStore` (`evaluation.EvaluationBaselineStore` with `MaxOutputBytes` and `MaxBaselines` from `agent_evaluation_baseline_max_bytes` and `agent_evaluation_max_baselines`), `Outputs` reading the evaluation worker's `Outputs` bucket, `MaxPageAnswerBytes` from `agent_evaluation_compare_page_bytes`, optional `Releases` (default `scope.TableEffectiveReleaseStore`); the evaluation worker with `PairJudge` and `Outputs` |
| `evaluation_gate` | `controlplane.StudioEvaluationGate` (`MaxResults` from `agent_evaluation_gate_max_results`) | in `Guards`, which is mandatory for an agent bound to a gate; its `Audit` sink, without which overrides and restores over the gate are refused; `StudioService.Audit`, without which removing or loosening a gate is refused |
| `review` | `evaluation.StudioReview` over `evaluation.ReviewQueueStore` (`MaxPending` from `agent_review_max_pending`), the `GoldenCaseStore`, and an `Objects` reader bound to `agent_state_bucket`, where turn inputs and responses live, with `PageSize`, `MaxPageSize`, and `MaxTurnBytes` from `agent_review_*` | one `evaluation.ReviewIntake` over the same queue, the production sampler, and the sampling policies (`FeedbackThreshold` from `agent_review_feedback_threshold`) as `BaseDataPlane.Review` and `TurnFeedback.Review` |
| `activation` | `controlplane.ReleaseActivations` | the release activation worker |
| `health` | `dataplane.AgentHealth` with the Studio service as `Authorizer` and `Settings` from `ScoutConfig.AgentHealthSettings()` | the agent health worker, whose `AgentHealth` takes the product's `contract.AgentAlertNotifier` as `Notifier` |

Handlers own no SQL or lifecycle rule. Products retaining a legacy display-credit scale set the handler's model and test-result mappers. Scout seeds the `AGENT_STUDIO`, `AGENT_RESTRICTION`, `AGENT_AUDIT`, `AGENT_CONVERSATION`, and `AGENT_OPERATION` actions and the `AGENT_ADMIN` and `AGENT_OPER` roles; keel's `SUPER` role holds every Scout action at `*` but `TEMPLATE_PUBLISH` and `OVERRIDE_GATE`; the application assigns roles to users. `AGENT_OPERATION` `VIEW` and `OPERATE`, operating an agent's live turns, are seeded to `AGENT_ADMIN` and `AGENT_OPER` and implied by no authoring action. No seeded role holds `TEMPLATE_PUBLISH`, which shares a template with other tenants; grant it at `template_audience:tenants` or `template_audience:all`. No seeded role holds `OVERRIDE_GATE` either; grant it at `agent:<id>` or `*` to the people who may publish past an evaluation gate. `REVIEW` is seeded to `AGENT_ADMIN` and `SUPER`. [API surface](api_surface.md) lists every route.

For approvals, construct `approval.Resumer` over the approval `TableStore` (store and inbox), `approval.RoleAuthorizer`, the turn record store, and the `dataplane.QueueTurnDispatcher` as its `Queue`, and mount `handler.ApprovalHandler`. An edited verdict needs `Resumer.Archive` (`dataplane.ObjectStateStore` is a `contract.EvidenceArchive`), and the revised call runs only when `BaseDataPlane.Approvals` is an `approval.Gate` with the same `Archive`. Decision links need keel's `action_token` schema group, `Resumer.Links` (`actiontoken.Service` with a keel idempotency ledger), and `LinkMaxRisk`. To route approvals by role or position, implement `contract.ApproverResolver` and compose `approval.ReleaseRouter` (`Releases`, `Resolver`, and `Authorizer` required) as both `Gate.Router` and `approval.Sweeper.Policy`; a product with unrouted requests sets its `BackupEscalation` as `ReleaseRouter.Unrouted`, never as `Sweeper.Policy` directly. `Sweeper.Records` is required, and `Sweeper.Notifier` is set only when `TableStore.NotifyThroughOutbox` is off. A worker runs `Sweeper.SweepDue` to visit every tenant with due requests. Set `ApprovalHandler.Inbox` to the `confirmation.Inbox` to serve MCP confirmations on the same desk.

### 5. Add workers

Embed `worker.AbstractWorker` and implement either keel's `worker.QueueWorker` for a standard claim/process loop or `worker.JobWorker` for a custom periodic pass. Use `worker.LeasedQueueWorker` when stale workers must be unable to commit after lease expiry.

```go
w := &appworker.RuntimeWorker{
    AbstractWorker: keelworker.AbstractWorker{
        Caption:    "runtime",
        Interval:   1,
        HCPort:     8101,
        LoadConfig: common.LoadConfig,
    },
}
if err := w.Run(context.Background(), w); err != nil {
    log.Fatal(err)
}
```

A queue worker supplies named pending, claim, and reclaim queries plus one-job logic. Its service calls still own business state changes. Add a compile-time assertion for every worker contract.

Scout ships five workers a product runs from its own `cmd/<worker>` binaries:

| Worker | Built by | Configured by |
|---|---|---|
| Turn runtime (`turn_queue`) | `dataplane.NewComposingRuntimeWorker`; each leased row is the `TurnClaim` its turn is acquired with, and a delivery whose turn failed, or that is refused as stale or held, is acknowledged, or dropped once its lease is gone, never retried; a failure's redacted cause goes to the worker's journal | `agent_queue_*`; see [Composing the data plane](#composing-the-data-plane) |
| Agent evaluation (`evaluation_run`, queue `agent-evaluation`) | `evaluation.NewAgentEvaluationWorker(lease, batch, maxAttempts)`, then `Queue` (`AgentEvaluationStore`), `Examples` (`GoldenSetStore`), `Payloads` (`knowledge.ObjectStorageLoader` bound to the `GoldenCaseStore` bucket, which also reads recorded baseline outputs, so `EvaluationBaselineStore` writes to the same bucket), `Drafts` (an `AgentDraftTestExecutor` such as `runtime.BaseDraftTester`) and `Releases` (`ReleaseCaseExecutor` with `ReleaseLimits` set to the data plane's `PrincipalLimits` and `Sandboxes` set to `evaluation.ScriptSandbox`), `DraftReplays` for scripted draft examples (`evaluation.DraftCaseExecutor` over `controlplane.ToolLoopGraphCompiler`, the runtime guardrail enforcer, a `Requests` function returning a `dataplane.ReleaseLoopRequestBuilder` bound to the frozen draft, the router, model gateway, tool and skill registries, the same `Payloads`, and `ScriptSandbox`), `Evaluators`, an optional `Judge` (`evaluation.NewGatewayRubricJudge` over the governed model gateway, an object reader, and the pricer, when `ScoutConfig.RubricJudgeSettings().Configured()`), an optional `Trajectory` (`evaluation.TrajectoryScorer`), `Outputs` (required: object storage for every executed case's trajectory and each comparison answer), for comparisons `PairJudge` (a strict `evaluation.GatewayJudge` with its `Pricer`), `Concurrency`, `MaxRunCostMinorUnits`, `Currency`, `MaxTrajectoryBytes` | `agent_evaluation_*` |
| Scheduled release activation (`agent_release_activation`) | `controlplane.NewReleaseActivationWorker(caption, compose, settings, loadConfig)` | `agent_activation_*` through `ScoutConfig.ReleaseActivationSettings()` |
| Agent health and alerts (`agent_alert`, `agent_health_state`) | `dataplane.NewAgentHealthWorker(caption, compose, settings, loadConfig)`, composing a `dataplane.AgentHealth` with its `Notifier` | `agent_health_*`, `agent_alert_*` through `ScoutConfig.AgentHealthSettings()` |
| Operator lease lapse (`conversation_turn` in `O`) | `dataplane.NewTurnHoldLapseWorker(caption, compose, settings, loadConfig)`, composing the data plane's `TableTurnControl` as the `contract.TurnHoldLapser` and its audit sink | `agent_hold_lapse_period`, `agent_hold_lapse_batch` through `ScoutConfig.OperatorSettings()` |
| Due unknown call outcomes (`turn_call_outcome`) | The product's own worker calling `Sweep(ctx, limit)` on `BaseDataPlane.OutcomeSweeper()` each period | The product's own period and limit |
| Approval escalation (`turn_approval_request`) | The product's own worker calling `approval.Sweeper.SweepDue(ctx, tenants)` each period | The product's own period and tenant page |

The evaluation worker is a keel `LeasedQueueWorker`: each recorded result renews the lease on the store clock, an example an earlier attempt recorded is not run again, an example an earlier attempt recorded with a scoring failure fails the run, and a run stops early once its settled cost, judge spend and both comparison arms included, reaches the ceiling. The activation worker is a keel `JobWorker` that composes its `ReleaseActivations` on the first poll, takes its interval from the poll period once configuration loads, and journals each pass; the agent health worker is composed and timed the same way, and a pass opens and resolves agent alerts (see [agent health](observability.md#agent-health-and-alerts)). The hold-lapse worker is a `JobWorker` composed and timed the same way: each pass holds again, batch by batch until a batch comes back short, every operated turn whose lease lapsed by the store clock, and audits each `turn_hold_lapsed` ([persistence](persistence.md#turn-fence)):

```go
w, err := controlplane.NewReleaseActivationWorker("agent-activation",
    func(ctx context.Context, db keelport.DatabaseRepository) (*controlplane.ReleaseActivations, error) {
        return &controlplane.ReleaseActivations{DB: db, Studio: newStudioService(db)}, nil
    },
    func() domain.ReleaseActivationSettings { return scout.Config().ReleaseActivationSettings() },
    common.LoadConfig) // loads keel's and Scout's sections, as scout.LoadConfig does
```

At its effective time, by the database clock, an activation rechecks what publication checked — the scheduler's `PUBLISH` authority, the definition and settings digests, every publish guard, and the agent's state — then compare-and-swaps `agent_deployment` against the versions it was scheduled over. A definite failure refuses it with a reason code; a transient one is retried with linear backoff up to `agent_activation_max_attempts`.

For runtime turns, preserve this order:

1. Claim with a lease token.
2. Load the pinned graph and newest durable snapshot.
3. Acquire tenant concurrency and execution permits.
4. Begin the step idempotency record.
5. Execute through governed model, knowledge, or tool interfaces.
6. Commit the idempotency result and durable checkpoint atomically where possible.
7. Refresh cache and publish approved reply frames.
8. Acknowledge the queue message.

### 6. Add an MCP server

Implement `contract.MCPToolBackend`, `MCPResourceBackend`, or `MCPPromptBackend` on a product service, plus `MCPServerDescriber` for the server identity. Keep transport decoding out of that service so HTTP, MCP, workers, and tests can call the same behavior. The product writes no protocol code: `domain.MCPToolDefinition` declares the tool, and `domain.MCPToolResult` returns the data, evidence, and any task reference.

The composition root builds the server and hands it the backends:

```go
srv := scoutmcp.NewServerFor(catalogService, scoutmcp.BaseCallerResolver{})
if err := srv.RegisterToolBackend(ctx, catalogService); err != nil {
    return err
}
```

Scout then performs every boundary step: resolving `domain.MCPCaller` from Keel context, projecting schemas and annotations into the protocol manifest, authorizing declared scopes, calling one `MCPToolExecutor`, `MCPResourceReader`, or `MCPPromptRenderer` method, and projecting the result through the `mcp-v1` envelope with evidence resource links. Quota, approval, audit, credential, and egress policy remain the backend's own responsibility, enforced with Keel infrastructure.

A server that needs direct control over protocol values keeps using `srv.Register` and `srv.RegisterResource`; `mcp.Tool` and `mcp.Resource` bind a definition to its handler without a per-product provider type.

Tool annotations describe expected behavior to clients but do not grant access. Keep read and write scopes distinct, fail closed when caller context or required provenance is unavailable, and dispatch long-running work to a worker instead of holding an MCP request open.

Select transport in the binary:

- `stdio` is appropriate for a locally executed client under host trust.
- Streamable HTTP or SSE requires authentication, quota middleware, trusted proxy configuration, and a public health endpoint. `ServeStreamableHTTP` and `ServeSSE` accept mcp-go transport options; Scout keeps its own context hook, so configure request context through `ServerConfig.ClientIPHook`.
- OAuth-protected MCP routes should use keel's OAuth resource middleware.

Behind a reverse proxy on the same host, mcp-go refuses every request that reaches a loopback listener with a Host other than localhost (DNS-rebinding protection): discovery served elsewhere succeeds, OAuth completes, and every tool call answers 403. Rewrite Host on the MCP path at the proxy rather than disabling the protection:

```caddyfile
handle /mcp {
	reverse_proxy 127.0.0.1:8090 {
		header_up Host localhost
		flush_interval -1
	}
}
```

nginx uses `proxy_set_header Host localhost;`. Wrap the handler with `mcp.WarnUnrewrittenHost(handler, warn)` to log the fix once when a proxied request arrives with an unrewritten Host.

Run `mcp/mcptest` conformance checks before publishing a server: manifest and tool-text checks for directly registered providers, and `AssertToolBackend` and `AssertPromptBackend` for backend catalogs (descriptions, object schemas, consistent annotations, a scope on every tool not marked read-only, coherent tenant policy, a host listing naming only catalog tools, and prompts naming only published tools). `AssertCatalogBudget(t, catalog, maxBytes)` bounds the encoded `tools/list`, which clients load into every conversation; `CatalogSize` reports the description, input and output schema bytes and the largest tools, and the assertion logs that report, so `go test -v` shows it.

## Database schema

Scout's schema is the relational source of truth. Do not maintain handwritten DDL beside it. It is modular: a downstream generates only the modules its product uses, so a Studio-only installation creates 61 Scout tables rather than all 159.

The schema uses portable types supported by keel's PostgreSQL and MySQL dialects. Structured definitions are canonical JSON stored as `TEXT` and validated at service or compilation boundaries. Timestamps use `TIMESTAMP`; large data stays outside the relational database behind URI and digest columns.

Two tables are deliberately PostgreSQL-only and pass their native types through the dialect mapper: `conversation_turn_detail` uses `JSONB`, and `knowledge_chunk_vector` uses `VECTOR`, `TSVECTOR`, and `JSONB` because entitlement predicates and approximate nearest-neighbor search must run inside the query. Deployments that need MySQL run vector retrieval on a separate index behind `contract.KnowledgeVectorIndex`. The `vector` extension and per-width HNSW indexes are a deployment step: install the extension, then call `PgVectorIndex.EnsureIndexes` once per embedding dimension.

Every deployment installs keel `tenant_management` because `agent_tenant` is a child of keel's `business_partner`. Keel declares `tenant_management` as depending on both `core` and `geo`, so all three groups must be generated and installed in dependency order: `core`, `geo`, `tenant_management`, then Scout. The `approval` module also needs keel `outbox`, whose `outbox_event` its notification column references. Scout does not copy or fork those infrastructure tables. See [Database reference](database.md) for the dependency boundary and Scout-only ER diagrams.

### Schema modules

Scout's schema is twenty-one modules so a downstream installs only what its product uses. Each module is a directory under `schema/` with an `ab_meta.yml` listing its tables in dependency order, and every table lives in its own `<table>.yml`.

| Module | Tables | Purpose | Depends on |
|---|---:|---|---|
| `catalog` | 14 | Priority, lifecycle, usage, scope, resource-kind, decision, approval, risk, agent-state, release-activation, and MCP confirmation catalogs | — |
| `tenancy` | 4 | Tenant identity, active policies, and quotas | `catalog` |
| `prompt` | 2 | Prompt sections and platform baselines | — |
| `model` | 6 | Providers, model definitions, capabilities, routes, pricing, tenant access | `catalog`, `tenancy` |
| `agent` | 27 | Types and type versions, capability packages, profiles, drafts, governance and guardrails, platform and tenant templates with their versions and publications, draft origins, published versions and publish and restore reviews, scheduled activations, deployments, safety events, health alerts and the last health measurement, comments, quarantine, and Studio audit | `catalog`, `tenancy`, `prompt`, `model` |
| `tool` | 5 | Tool profiles, immutable versions, egress rules, agent bindings, principal credential bindings | `tenancy`, `agent`, `agent_authorization` |
| `execution_graph` | 4 | Compiled execution graphs, steps, entries, transitions | `agent` |
| `knowledge` | 9 | Knowledge bases, versions, documents, chunks, agent bindings and their whole-read documents, manifests, aliases, source events | `tenancy`, `agent` |
| `knowledge_vector` | 1 | PostgreSQL-resident chunk embeddings and full-text vectors | `knowledge` |
| `runtime` | 19 | Conversations, turns, checkpoints, replay, tool-loop journal, tool call outcomes and their attestations, working set candidates, durable turn queue and dead letters, budgets, usage per model, turn feedback, activity, principal-addressed work items | `catalog`, `tenancy`, `model`, `agent`, `execution_graph`, `agent_authorization`, `configuration`, `tool` |
| `release` | 16 | Platform artifacts, bundles, rings, rollout state and transitions, version pins, pilots, cohorts, conversation release identity, compatibility results | `catalog`, `tenancy`, `agent`, `runtime` |
| `skill` | 17 | Platform skill catalog with its requirements and import origins, tenant skill profiles, immutable procedure versions, the tools and skills each uses, selection examples, the hashed files of each version, imported skill sources, held import reviews, agent bindings, the skills each turn loaded | `tenancy`, `agent`, `tool` |
| `evaluation` | 21 | Manifests, agent golden sets and cases with their scripted turns and tool responses, immutable set versions, run subjects and results, human baselines, pairwise comparisons, platform and agent gate decisions, the production review queue, production samples | `catalog`, `tenancy`, `model`, `agent`, `knowledge`, `release`, `runtime`, `skill` |
| `agent_authorization` | 2 | Agent-to-role assignments and typed delegation grants | `catalog`, `agent` |
| `configuration` | 8 | Configuration hierarchy, scoped bindings, compiled effective releases, governed decision records, platform and tenant restriction layers | `catalog`, `tenancy`, `agent` |
| `approval` | 2 | Durable turn approval requests with the release, route, and approver reference that routed them, their verdicts, and the outbox event that notified the approver | `catalog`, `tenancy`, `agent`, `configuration`, `agent_authorization`, keel `outbox` |
| `memory` | 2 | Product-defined memory sections and each tenant's bounded, provenance-stamped memory body | `tenancy` |
| `mcp_confirmation` | 2 | MCP tool calls held for a person's confirmation and run once under a fenced lease, and the runtime tool calls waiting on them | `catalog`, `tenancy`, `runtime`, keel `approval`, keel `outbox` |
| `enterprise_configuration` | 1 | The configuration scope a stored Charter organization unit is attached to | `configuration`, Charter `charter_organization` |
| `enterprise_agent` | 1 | The stored Charter separation-of-duties exception a publish review names | `agent`, Charter `charter_authority` |
| `enterprise_release` | 1 | The stored Charter assignment an assignment pin serves | `release`, Charter `charter_organization` |

`schema/dependency.yml` declares those modules, their dependencies, and their seed files; [Database reference](database.md#module-dependency-graph) draws the graph. `agent` is the common core every other module reaches through; `catalog` and `tenancy` sit under it. Module boundaries follow the `contract/` and `service/` boundaries, so a downstream picks modules by the Scout packages it actually constructs.

Surrogate-ID tables declare explicit sequence metadata and rely on keel's core `table_sequence_usage` registry. Clients never choose surrogate IDs.

### Generate dialect-specific DDL

The Go tool declaration pins keel's compiler. Pass the keel groups first, then the Scout modules the product needs, and pass the matching seed directories. Scout seeds reference keel's seeded authorization actions and menus, and the compiler rejects a seeded foreign key whose parent row is not in the same run, so the selected keel groups' seed files join the run:

```bash
keel="$(go list -m -f '{{.Dir}}' github.com/nauticana/keel)/schema"
keel_groups=(core geo tenant_management outbox approval) # dependency.yml order, parents first; outbox for approval, both for mcp_confirmation
keel_in="" keel_seed=""
for group in "${keel_groups[@]}"; do
  keel_in="${keel_in:+${keel_in},}${keel}/${group}"
  keel_seed="${keel_seed:+${keel_seed},}${keel}/seed/${group}.yml"
done
scout_in="schema/catalog,schema/tenancy,schema/prompt,schema/model,schema/agent,schema/agent_authorization,schema/configuration,schema/approval,schema/tool,schema/execution_graph,schema/knowledge,schema/knowledge_vector,schema/runtime,schema/release,schema/skill,schema/evaluation,schema/memory,schema/mcp_confirmation"
scout_seed="schema/seed/catalog,schema/seed/tenancy,schema/seed/prompt,schema/seed/model,schema/seed/agent,schema/seed/agent_authorization,schema/seed/configuration,schema/seed/approval,schema/seed/tool,schema/seed/execution_graph,schema/seed/knowledge,schema/seed/runtime,schema/seed/release,schema/seed/skill,schema/seed/evaluation,schema/seed/mcp_confirmation"

go tool schemagen -dialect pgsql -input "${keel_in},${scout_in}" -seed "${keel_seed},${scout_seed}" -out build/scout_pgsql.sql
go tool schemagen -dialect mysql -input "${keel_in},${scout_in}" -out build/scout_mysql.sql
```

That full set is 52 selected keel tables and 161 Scout tables; keel's `tenant_management` needs the PostgreSQL `btree_gist` extension, which the generated DDL creates. Drop the modules the product does not use:

| Downstream profile | Scout modules | Scout tables |
|---|---|---:|
| Agent Studio authoring and publication | `catalog`, `tenancy`, `prompt`, `model`, `agent`, `configuration` | 61 |
| … plus agent principals and delegation | `+ agent_authorization` | 63 |
| … plus compiled execution graphs | `+ execution_graph` | 67 |
| … plus governed tools and credential bindings | `+ tool` | 72 |
| … plus durable human approvals | `+ approval` (and keel `outbox`; keel `action_token` for decision links) | 74 |
| … plus knowledge and retrieval | `+ knowledge`, `knowledge_vector` | 84 |
| … plus the durable turn runtime | `+ runtime` | 103 |
| … plus versioned skills | `+ skill` | 120 |
| Everything, including rollout and evaluation | `+ release`, `evaluation` | 157 |
| … plus confirmed MCP tool calls | `+ mcp_confirmation` (and keel `approval`, `outbox`) | 159 |
| … plus tenant memory | `+ memory` | 161 |
| … plus references into stored Charter documents | `+ enterprise_configuration`, `enterprise_agent`, `enterprise_release` (and Charter's schema modules) | 164 |

The `enterprise_*` modules hold foreign keys into Charter's relational document store, so the Charter modules they reference join the run between keel's and Scout's, with their seed files: `charter_organization` for `enterprise_configuration` and `enterprise_release`, `charter_authority` for `enterprise_agent`, each with every Charter module it depends on. Charter's `sdk/schema/dependency.yml` lists them; `charter_authority` reaches these eleven, 111 tables:

```bash
charter="$(go list -m -f '{{.Dir}}' github.com/nauticana/charter)/sdk/schema"
charter_in="" charter_seed=""
for group in json object identity system work information organization capability process evidence authority; do
  charter_in="${charter_in:+${charter_in},}${charter}/${group}"
  if [ -f "${charter}/seed/${group}.yml" ]; then charter_seed="${charter_seed:+${charter_seed},}${charter}/seed/${group}.yml"; fi
done
scout_in="${scout_in},schema/enterprise_configuration,schema/enterprise_agent,schema/enterprise_release"

go tool schemagen -dialect pgsql -input "${keel_in},${charter_in},${scout_in}" -seed "${keel_seed},${charter_seed},${scout_seed}" -out build/scout_pgsql.sql
```

The Charter documents these rows reference must be the ones Charter's keel `DocumentStore` keeps in the same database, so compose `charter.DocumentObjects` over that store, and `charter.UnitScopes`, `charter.PublishSeparation`, and the organization provider over its `Source`.

Seed directories mirror module directories, and only the modules with reference data have one: `catalog`, `tenancy`, `prompt`, `model`, `agent`, `configuration`, `approval`, `tool`, `execution_graph`, `knowledge`, `runtime`, `release`, `evaluation`, `skill`, and `mcp_confirmation`. Pass only the seed directories whose modules you installed — a seed file inserts into its own module's tables, so seeding a module you did not install produces DDL that fails on apply. Pointing `-seed` at the parent `schema/seed` directory silently seeds nothing, because the generator does not descend into subdirectories.

The explicit input order respects keel's declaration that `tenant_management` depends on `core` and `geo`. Run both commands in CI for whichever profile you ship. The compiler validates table order, foreign-key targets, primary keys, sequences, indexes, and duplicate constraint names before producing DDL. Never commit a dialect-specific SQL file as another schema source.

The seed YAML is authoritative: `catalog` seeds currencies, the lifecycle catalogs (`turn_status` among them, with `H` held and `O` operated), and the configuration resource kinds with their narrowing rules (`health_alerts` with `alerts` among them), `prompt` the platform prompt sections and language codes, `model` the stock providers and capability constants, `agent` the Studio and restriction authorization objects and verbs, roles, menu entry, config flags, guardrail, publish-review, draft-comment, release-activation-reason, and agent alert kind and status constants, and REST metadata, `approval` the rule-source and approver-kind constants, `execution_graph` the execution-step kinds, `knowledge` the binding-mode and source-operation constants, `runtime` the turn-queue status, agent-run status, turn hold code (`turn_hold_code`), working set assurance (`working_set_assurance`), call outcome (`turn_call_outcome_status`, `turn_call_resolution`, `turn_call_origin`, `turn_call_attested`), and operator entry kind (`turn_operator_entry_kind`) constants and the `AGENT_CONVERSATION` and `AGENT_OPERATION` authorization objects, verbs (`AGENT_OPERATION` `VIEW`, `OPERATE`, `PREEMPT`, `RECONCILE`), and role grants, `runtime` and `model` their foreign-key lookup rows, `agent`, `approval`, and `configuration` the caption lookups of the release activation state, approval status, and audit outcome catalogs, `release` the ordered `rollout_stage` catalog and the pin-scope and pilot-subject constants, and `evaluation` the comparison, agent gate decision, review source, status, and verdict, run status, role, and subject, golden scope, and rollout health verdict constants, and `skill` the origin-kind constants. Each constant domain maps its consuming column through `constant_lookup`. The pinned keel seed emitter currently produces PostgreSQL `ON CONFLICT` syntax, so the MySQL command validates DDL without appending seed DML; revisit seed emission if MySQL becomes a deployment target.

### Persistence rules

- Use keel `DatabaseRepository`, `QueryService`, `TxQueryService`, and table services.
- Keep named SQL in services, not handlers or workers.
- Treat `TableService.Update` as a full-row update; use read-modify-write or targeted named SQL.
- Use composite foreign keys to preserve tenant ownership through every relation.
- Treat every foreign-key constraint name as a public keel REST relation name: use the child collection name for its owning parent and a role-qualified collection name for additional parents.
- Never rename a foreign key casually; update `foreign_key_lookup`, `rest_api_child`, generated clients, and compatibility contracts together.
- Store accounting values in minor units and derive display precision from `currency.exponent`.
- Use object storage for definition payloads, conversation content, checkpoints, and audit payloads that can grow without bound.
- Treat vector storage, caches, queues, and reply brokers as external provider concerns behind Scout contracts.

## Configuration and providers

Only bootstrap settings needed before the database is available are Go `flag`s declared in the downstream `internal/common/variables.go`. Runtime settings live in `application_config_flag` and `application_config_value`; do not read environment variables directly.

`scout.ScoutConfig` implements keel's `config.ApplicationConfig` for the flags seeded by Scout. A downstream loader calls `config.LoadRows` once, applies fresh keel, Scout, and application config sections, then publishes all three only after every section succeeds:

```go
rows, err := config.LoadRows(ctx, db, *common.NodeId)
if err != nil {
    return err
}
kc, sc, ac := &config.KeelConfig{}, &scout.ScoutConfig{}, &AppConfig{}
for _, section := range []config.ApplicationConfig{kc, sc, ac} {
    if err := section.Apply(rows); err != nil {
        return err
    }
}
config.SetConfig(kc)
scout.SetConfig(sc)
setAppConfig(ac)
```

For a binary with no application-specific config section, use `scout.LoadConfig(ctx, db, nodeID)` directly.

Use that same loader for startup, `config.ReloadFunc`, and every worker's `LoadConfig` hook so a failed reload leaves all previously published snapshots active.

Secrets contain only secret material and come from keel's configured secret provider. Schema rows store secret references, never secret values or credentials embedded in URLs.

Every Scout limit is a validated constructor or struct field, never a package global or an environment read, and an unsafe zero or negative combination is rejected at construction rather than at the first request. [Configuration](configuration.md) maps each one to the `flag` a downstream binary should declare. Every service that owns timers or goroutines exposes an idempotent `Close` the composing binary calls at shutdown, and every clock is an injected `Now func() time.Time` so a downstream test drives windows, TTLs, leases, and budgets deterministically.

For each pluggable concern:

1. Depend on a Scout or downstream interface.
2. Put each provider in its own `internal/service/<concern>_<provider>.go` file.
3. Select it in a composition factory using `--<concern>_mode`.
4. Fail startup when the selected provider lacks required configuration.
5. Add `var _ Interface = (*Provider)(nil)`.

Typical provider concerns include model inference, embeddings, vector search, durable dispatch, reply delivery, hot session cache, object storage, and tool transport.

## Model routing and inference

`modelgateway.PolicyRouter` is the reference `ModelRouter`. It decides from immutable injected evidence only: a `ModelCandidateCatalog` of the routes a tenant may use, a `CapacitySnapshotSource` carrying health, drain state, predicted queue delay, and freshness, and the tenant's `RoutingPolicy`. Candidates are filtered by required capabilities, prompt and output size against the model's limits, `AllowedRegions`, and capacity — an unhealthy, draining, stale, or unknown route is ineligible — then ranked by quality class, session affinity, warmth, locality against `TenantContext.Region`, estimated minor-unit cost from `ModelPricer`, and predicted latency, with deadline-infeasible routes dropping out first. Degradation is never implicit: when no preferred route is feasible the router walks `RoutingPolicy.Fallbacks` in order and otherwise returns `domain.ErrNoRoute`. Every selection carries `ModelVersion`, `Region`, `RouteID`, a `RoutingGeneration` folded deterministically from the catalog and snapshot generations, and an auditable `Reason`; an `AuditSink` records the same with both raw generations.

`modelgateway.ResilientGateway` decorates any `ModelGateway` with three independent streaming budgets — time to first token, idle-token gap, and total — each surfacing as a typed `StreamDeadlineError` attributed to `StageModel`. A bounded, jittered retry runs only *before* the first token; once a token has been delivered, an interrupted stream ends with `FinishReason` `interrupted` and a partial completion, never a restart or spliced output. `SnapshotCache` keeps the last good candidate set, routing policy, and quota policy under an HMAC signature and a TTL, so routing survives a control-plane outage and then fails closed with `domain.ErrStaleEvidence`. `HedgingGateway` adds one delayed second attempt on a different route for idempotent requests only, behind a per-tenant hedge budget and a kill switch; every started attempt holds its own fenced reservation and settles against provider-confirmed usage, because a cancelled loser is still billable. `BudgetedGateway` is that reservation on its own: a caller whose work is not a conversation turn — a probe, a classifier, a batch job — composes it to estimate, reserve, settle, and release without starting a duplicate attempt to get a budget, over a ledger that holds such work; `isolation.BudgetLedger` charges every hold to a conversation's agent and refuses one without a turn.

```go
router, _ := modelgateway.NewPolicyRouter(catalog, snapshots, policies, 30*time.Second)
router.Pricer, router.Audit = catalog, auditSink
gateway, _ := modelgateway.NewGateway(rateLimiter, providers, capacity)
gateway.Observer, gateway.Signals = metrics, collector
resilient, _ := modelgateway.NewResilientGateway(gateway, modelgateway.StreamDeadlines{
    FirstToken: 2 * time.Second, Idle: 5 * time.Second, Total: 90 * time.Second,
}, 2, 50*time.Millisecond)
```

### Tool calls and constrained output

A `domain.ModelRequest` is provider-neutral beyond its prompt. `Tools` offers pinned tool versions as `ModelTool` values, `Messages` continues the conversation with earlier `ModelToolCall`s and the `ModelToolObservation`s answering them, and `Output` asks for a JSON Schema-constrained answer. `ModelResult.ToolCalls` and `ModelChunk.ToolCalls` carry what the model proposed, with `FinishReason` normalized to `tool_calls`. No SDK type crosses `domain` or `contract`: the Anthropic, OpenAI, and Google adapters map tools, parallel calls, call ids (synthesized per assistant turn and position where Gemini sends none, so they stay unique across loop iterations), observations, the provider state a call must carry back (Gemini's thought signature, kept in `ModelToolCall.Signature`), and the provider's native structured-output mode, and refuse an output mode they cannot enforce with `ErrCapabilityUnsupported` rather than serving free text.

Offering tools implies the `TL` (tools) capability and a constrained output implies `SO` (structured output); `modelgateway.RequiredCapabilities` is what both the router and the gateway check. The gateway confirms the selected route against its `Catalog` before the provider is invoked and fails closed — no catalog, or a route the catalog does not list, is `ErrCapabilityUnsupported`. Before the call it validates the conversation in `Messages` — roles, offered tools, argument schemas, and that every call id is unique and answered by exactly one observation. After the call it validates usage and every tool call (offered name, a call id unused anywhere in the conversation, arguments against the tool's input schema) and the terminal output against the requested schema; a violation is `ErrInvalidModelOutput`. `Stream` applies the same checks per frame and at the terminal frame, so unary and streamed calls are equivalent.

```go
gateway.Catalog = catalog // required once a request offers tools or constrains output
request.Tools = []domain.ModelTool{{Name: "lookup", ToolID: "lookup", ToolVersion: "3", InputSchema: schema}}
request.Output = domain.OutputConstraint{Mode: domain.OutputModeJSONSchema, SchemaName: "answer", Schema: answerSchema}
```

`TableCandidateCatalog` reads `model_route` when a model has rows there: each active route is one candidate with its own model version, region, and quality class. A model with no routes stays one derived route in the deployment region; a model whose routes are all inactive offers nothing.

### Prompt caching

`BaseDataPlane.PromptCache` (`ReleaseLoopRequestBuilder.PromptCache`) renders what a release fixes — compiled prompt, whole-mode knowledge, skill index — as `ModelRequest.Instructions`, identical across its turns, ahead of the task, working set, and memory in `Prompt`, and sets `ModelRequest.PromptCache`. The gateway clears the flag on a route without the `PC` capability, which then serves uncached. Anthropic marks the instructions with a cache breakpoint; OpenAI and Google cache a matching prefix themselves. `Usage.CacheReadTokens` and `CacheWriteTokens`, and their `ModelSpend` shares, are kept out of `InputTokens` and priced by `model_price.cache_read_minor_units_per_million` and `cache_write_minor_units_per_million`; such tokens without a rate are unpriced, so a cost-bounded turn fails closed. Declare `PC` on a route only once its model has those rates. Token budgets and usage report columns count input and output tokens only; cache tokens reach them through cost.

### Grounded answers and citations

`domain.ModelRequest.Search` asks the selected route to answer from the provider's own web search — OpenAI web search, Google Search grounding, Anthropic web search — and requires the `WS` (web search) capability, so a route that does not declare it is `ErrCapabilityUnsupported` and never answers ungrounded. `ModelResult.Citations` and `ModelChunk.Citations` carry the sources back provider-neutrally as `domain.Citation{URL, Domain, Title, Snippet, Position}`, in the provider's own order; URLs must be unique and positions contiguous from 1 — across every frame of a stream — or the result is `ErrInvalidModelOutput`. `SearchGrounding.MaxSearches` is refused by adapters whose vendor cannot bound its own searches, rather than accepted and ignored. `SearchGrounding.Location` runs the searches from an approximate place: OpenAI and Anthropic take city, region, ISO country and IANA timezone, Google takes coordinates only, Perplexity none, and an adapter given a location its vendor cannot honour refuses it rather than searching from the vendor default; `provider.SupportsSearchLocation(providerID, location)` answers the same check before a call. `Citation.URL` is the link the vendor returned — Google's is its own grounding redirect — and `Citation.Domain` is the publisher's host: Vertex's reported domain, the link's host, or the Gemini API title naming the host behind the redirect; empty when unknown.

A published agent asks for grounding through `domain.AgentTask.Search`, which `ProviderAgent` passes to the request exactly as it passes `Output`; the sources come back on `ModelResult.Citations`, and `MultimodalResult.Citations` carries them through the multimodal generator. In a tool loop the published step decides: `ToolLoopConfig.Search` permits search and sets its ceiling, the task asks, may only narrow `MaxSearches`, and its `Location` replaces the step's (`ToolLoopConfig.NarrowedSearch`), and a task that asks on a step permitting none is `ErrValidation`. The sources of every grounded call of the loop are merged in first-seen order onto `StepResult.Citations`, pass the output guardrail with the answer, reach the client as the `citations` turn event, and end on `TurnResult.Citations`.

Searches are priced and metered like tokens: `domain.Usage.SearchQueries` reports what the provider ran, `model_price.search_minor_units` prices it under the `web_search` rate category, `modelgateway.EstimatedSearches` is what the router and the hedge budget reserve before the call, and `usage_event.search_queries` records what was settled.

Scout is not a GPU scheduler. It closes the loop with the serving control plane instead: `ServingSignalCollector` aggregates queued prefill tokens, decode token-seconds, queue-wait percentiles, TTFT and TPOT percentiles, admission rejections, and capacity outcomes per route, and `Flush` hands them to a `ServingSignalExporter` an external autoscaler consumes. A draining route admits nothing new and its running streams end with an explicit partial completion at `DrainDeadline`. See [Serving signals](serving_signals.md).

### Media input

`domain.ModelRequest.Media` hands the model stored images and videos to read with the prompt, and `ModelMessage.Media` does the same on a later user message; no other role carries media. A `domain.MediaReference` is never the bytes: it is the `ObjectRef` of a tenant-scoped object (`<scheme>://bucket/key` and its SHA-256 hex digest), a lowercase `image/*` or `video/*` content type, the size in bytes, and for a video its duration in milliseconds. The gateway refuses a malformed reference, and one that arrives with `AccessURL` already set, as `ErrValidation`.

| Step | Behavior |
|---|---|
| Routing | Each reference implies `II` (image input) or `VI` (video input) in `modelgateway.RequiredCapabilities`, so a route that does not declare it is `ErrCapabilityUnsupported`. `IM` and `VD` remain the generation capabilities. |
| Guardrails | `LayeredEnforcer.BeforeModel` refuses a request carrying media unless a blocking `media_allowlist` rule inspects it; see [Guardrails](guardrails.md). |
| Resolution | `Gateway.Media` (`contract.MediaResolver`) proves each reference and returns the short-lived URL the vendor reads it from, set as `AccessURL` on the gateway's copy of the request. Without a resolver the request is `ErrCapabilityUnsupported`. |
| Estimate | `modelgateway.MediaTokens` adds the media to the input estimate that routing and budget reservation use, from `agent_media_image_tokens` and `agent_media_video_tokens_per_second`; a started second of video counts whole. |
| Usage | The provider's reported input tokens include the media and settle the call like any input. |

`modelgateway.ObjectMediaResolver{Storage, KeyPrefix, DigestAttribute, URLSeconds}` resolves media kept in one keel object storage bucket. The object must be in that bucket under `KeyPrefix(tenantID)`, hold the referenced size and content type, and carry the referenced digest in its `DigestAttribute` object attribute (default `sha256`), which whoever stores the object records; it then signs a read URL that lives `agent_media_url_seconds`. Another tenant's key is `ErrForbidden`, a missing object `ErrNotFound`, and any mismatch `ErrValidation`. The URL must be one the model vendor can fetch.

The Google adapter sends images and videos by URL; the Anthropic and OpenAI adapters, OpenAI-compatible endpoints included, send images and refuse video. An adapter given media without an access URL refuses it, so media never reaches a vendor around the gateway.

### Embeddings

`modelgateway.GovernedEmbedder` is the `contract.BatchEmbedder` behind knowledge ingestion and retrieval: one batch on one pinned route, under the controls a text call passes — the `EM` (embeddings) capability confirmed against the tenant's catalog, the tenant rate limit, a capacity lease, a budget reservation, and settlement from confirmed usage. The route's own `model_route.embedding_dimensions` is the width it asks the vendor for and the width it holds the answer to, so a vector of another width can never reach an index built at the first. A vendor that reports no token count of its own is settled at the estimate rather than billed as free, and vectors that arrived but failed validation are settled too, because the provider ran the call either way. `knowledge.BatchingEmbedder` wraps it into the `EmbeddingGateway` the pipeline consumes.

`provider.Factory.BuildEmbedder` builds the adapters, and `FactoryProviderRegistry` serves them on first use beside the text ones. OpenAI reports the batch's prompt tokens, which the adapter attributes across the inputs in proportion to their length so a caller summing per-vector usage reproduces the call's total; Gemini reports none. Anthropic, Perplexity, and xAI publish no embedding endpoint, so they have no adapter and are `ErrCapabilityUnsupported`; a registered endpoint embeds through `/embeddings`. An embedding model is priced through `model_price.input_minor_units_per_million` — its usage is input tokens — and granted to a tenant like any other model.

```go
embedder, _ := modelgateway.NewGovernedEmbedder(route, registry, rateLimiter, capacity, budgets, pricer, catalog)
gateway := &knowledge.BatchingEmbedder{Batcher: embedder}
```

## Observability

Streaming and retrieval measure themselves through `internal/stage`: a span opens at stage start and closes into a `domain.Observation` carrying stage, component versions, timing including TTFT and TPOT, usage, outcome, and an error class derived from the `domain/errors.go` sentinels with `errors.Is` — never from error text. A wrapped stage error re-attributes the observation to the stage that actually failed, so a publication failure during generation is reported against `publish`, not `model`. `StreamPump` and `HybridRetriever` take an optional `Observer contract.ObservationRecorder`; leaving it nil skips measurement entirely.

`service/observability` is the safe default sink chain. `BoundedRuntimeMetrics` implements both `contract.RuntimeMetrics` and `contract.ObservationRecorder` and writes only names from its fixed catalog, always through `LabelPolicy`: `tenant_id`, `request_id`, `conversation_id`, prompt and document keys are refused, and label values are bounded in length and charset so free text cannot enter through a value. A sample that violates the policy is dropped and counted, never exported. Exact per-tenant accounting is the optional `contract.TenantLedger` — the only consumer allowed to key on tenant identity — and a ledger failure is counted without suppressing the fleet series. For operational top-N, `TenantHeavyHitters` decorates the recorder with a Count-Min sketch and a bounded top-K heap over a rolling window, exporting exactly K stable `tenant_rank` slots with identity resolved outside the metrics backend. Per-agent health reads exact records instead: `dataplane.AgentHealth` measures each agent against its `health_alerts` setting, serves Studio's `health` and `alerts` routes, and its worker opens and resolves `agent_alert` rows. See [Observability](observability.md).

```go
metrics, err := observability.NewBoundedRuntimeMetrics(observability.BoundedRuntimeMetricsConfig{
    Sink: sink, Release: "2026.08.1", Ledger: ledger,
})
pump := &dataplane.StreamPump{Guardrails: guardrails, Publisher: publisher, Observer: metrics}
```

## Reliability and isolation

### Durable dispatch and fairness

Use a fixed partition pool rather than one physical queue per tenant. Deterministically shuffle-shard tenants over a small partition subset, preserve conversation ordering, and schedule bounded tenant-local ready queues by weight and concurrency availability.

The queue supplies durability and backpressure. Fairness belongs in `FairTurnScheduler`, not in an assumption about broker behavior. Dedicated tenants may receive isolated partitions and worker pools without changing the contract.

`dataplane.QueueTurnDispatcher` accepts an admitted turn into `turn_queue`: the tenant is shuffle-sharded over a fixed partition subset, the partition is keyed on tenant and conversation so a conversation's turns stay ordered, and the request ID deduplicates redeliveries — identical input is a no-op, different input is `domain.ErrConflict`. `dataplane.QueueTurnScheduler` leases from that queue: expired leases are reclaimed, tenants are ordered by leased work per `contract.TenantWeightPolicy` weight and capped by their concurrency ceiling, a principal at its own `PrincipalCeiling` is passed over while the tenant's other principals keep running (`turn_queue.principal_kind`/`principal_id`), and every claim carries a lease token that fences `Extend`, `Ack`, and `Nack`. Retry exhaustion marks the row `D` (dead) and publishes to `TableDeadLetterQueue` in one transaction, including when the exhausted entry is found through an expired lease rather than an explicit `Nack`.

`dataplane.TurnIngress` admits a turn in the only safe order — rate limit, durable turn record, budget reservation, reply subscription, durable dispatch — and refunds the reservation, fails the record, and closes the subscription if dispatch fails. A client that disconnects only ends delivery: usage is metered from provider-confirmed results, never from frames delivered. `dataplane.TurnRuntime.HandleTurn(claim)` executes one delivery. It first acquires the turn with the delivery's queue claim, which moves the turn's fence, and presents that `TurnOwner` on every durable write; a write refused with `domain.ErrFenceLost` ends the delivery with no terminal record, settlement, or final frame, and a turn found held, operated, or suspended is `domain.ErrTurnHeld` before anything runs. Per step it claims or replays the idempotency result, executes, commits, guards, checkpoints, then publishes the frame; after the last step it settles the reservation, writes one usage event, persists the terminal result, and only then publishes the final frame. A crash after terminal persistence replays that frame at the same sequence and never re-executes. A hold requested while the turn runs is taken at its next durable checkpoint: the turn goes to `H` (held) under a new fence, keeps its reservation, and ends the delivery on a final `held` frame ([persistence](persistence.md#turn-fence)). A failed or cancelled turn settles the work already performed rather than refunding it — only a hold with no usage behind it is released — so provider work is never given away because the turn ended badly.

Reference adapters ship for in-process use (`dataplane.NewMemoryTurnQueue`, `MemoryReplyHub`, `MemoryTurnControl`, `MemoryTurnFences`) and for a runtime that runs in a worker process (`CacheReplyHub`, `TableTurnControl`, below), and vendor adapters prove themselves with the same conformance suites Scout runs: `dataplanetest.RunDispatcherSuite`, `RunSchedulerSuite`, `RunIdempotencySuite`, `RunReplySuite`, and `RunFenceSuite`, which checks that each fenced write succeeds for the current owner and is refused for a missing, superseded, held, or forged one.

```go
// runtime-worker: a keel LeasedQueueWorker driving the scheduler and the runtime.
func (w *RuntimeWorker) LeaseClaim() bool { return true }

func (w *RuntimeWorker) QueueQueries() (pending, claim, reclaim, name string) {
    return w.pending, w.claim, w.reclaim, "runtime"
}

func (w *RuntimeWorker) HandleJob(ctx context.Context, journal logger.ApplicationLogger,
    db keelport.DatabaseRepository, quota keelport.QuotaService, qs keelport.QueryService, jobID int64, row []any) error {
    lease, err := w.Scheduler.LeaseFromClaimRow(ctx, row)
    if err != nil {
        return err
    }
    claim, err := leaseClaim(lease, w.WorkerID) // queue id, lease token, worker id, and dispatch
    if err != nil {
        return err
    }
    _, err = w.Runtime.HandleTurn(ctx, claim)
    switch {
    case errors.Is(err, domain.ErrTurnTerminal), errors.Is(err, domain.ErrFenceLost), errors.Is(err, domain.ErrTurnHeld):
        // Never retried: the failure is recorded, or whoever moved the fence owns the turn. A lease already gone drops the delivery.
        if ackErr := w.Scheduler.Ack(ctx, lease.Message.MessageID, w.WorkerID); !errors.Is(ackErr, domain.ErrConflict) {
            return ackErr
        }
        return nil
    case err != nil:
        return w.Scheduler.Nack(ctx, lease.Message.MessageID, w.WorkerID, err.Error())
    }
    return w.Scheduler.Ack(ctx, lease.Message.MessageID, w.WorkerID)
}
```

Build the query set with `dataplane.TurnQueueWorkerQueries(workerID, leaseDuration, batch, maxAttempts)`. Call `Scheduler.Claim` directly instead of the keel loop when weighted fairness, not just priority and age, must decide the order.

### Composing the data plane

`dataplane.BaseDataPlane` is the whole table-backed wiring behind `contract.DataPlane` (`Runtime`, `Scheduler`, `Ingress`, `Replies`, `Stopper`): object state, turn records, durable sessions behind a memory cache, the graph resolver, the execution governor, step idempotency, the layered enforcer over `DefaultBaseline`, the audit and safety sinks, `CacheReplyHub`, `TableTurnControl` (as `Control`), the queue scheduler with its dead-letter queue, the dispatcher, `TurnIngress`, and a `ToolLoopExecutor` over `FactoryProviderRegistry`, `PinnedModelRouter`, `TableToolRegistry`, the governed gateway, `TableLoopJournal`, `TableCallOutcomeStore`, and `EvidenceValidator`. A product injects what is its own — database, cache, object storage, provider factory, tool transport, budget manager (a `contract.TenantBudgetManager` that is also a `dataplane.TurnBudgetSettler`, normally `isolation.BudgetLedger`), pricer, metrics, currency, usage category and a distinct `OperatorUsageCategory`, the operator `Operation` settings (`ScoutConfig.OperatorSettings()`), the tenant `Memory`, the `Policy` decision point (normally `policy.SetEvaluator` over `RestrictedResolver`; without one no policy statement or standing denial is evaluated at the tool gateway), and, for tools whose outcomes can be recovered, `ToolOutcomes` and `OutcomeLookup` — and `Compose` builds the rest.

Every default is an exported field that `Compose` fills only while it is nil. Assign another implementation before `Compose` to replace one collaborator; embed `BaseDataPlane` to extend the whole. A refused composition leaves the plane untouched.

```go
controls := scout.ActiveControls()
plane := &dataplane.BaseDataPlane{
    DB: db, Cache: shared, Storage: objects, Providers: factory, Transport: transport,
    Budget: budgets, Pricer: catalog, Metrics: metrics,
    RateLimiter: controls.RateLimiter, Capacity: controls.Capacity,
    Settings: scout.Config().DataPlaneSettings(), Limits: scout.Config().ToolLoopLimits(),
    Currency: "USD", UsageCategory: "agent", TaskKind: "ask",
    MaxOutputTokens: int64(scout.Config().AgentMaxTokens), OnSettled: mirrorUsage,
}
if err := plane.Compose(); err != nil {
    return err
}
defer plane.Close()
worker, err := plane.Worker(workerID, 0, 0) // for an already-composed process; 0 takes the configured lease and batch
```

A dedicated runtime-worker process should let keel create its database, secret provider,
and configuration before composing the plane. keel's worker storage is bound to the product's
`storage_bucket`, so the composer binds its own to `agent_state_bucket` with
`dataplane.NewStateStorage`; `Compose` refuses storage bound to any other bucket.
`NewComposingRuntimeWorker` composes on its first claimed job and closes the plane when `Run` returns; a failed
composition fails that job, closes the partial plane, and is retried on the next claim.
Its queue SQL is built from `QueueTuning` once keel has loaded the configuration, so
`agent_queue_lease`, `agent_queue_batch` and `agent_queue_max_attempts` reach it; an
explicit field overrides the configured one, and a tuning that resolves to nothing fails
the worker at startup. An explicit attempt ceiling is also applied to Scout's composed
`QueueTurnScheduler`, keeping its nack path aligned with the queue SQL. A negative override
is refused, and so is a lease that does not outlast the composed plane's loop deadline:

```go
worker, err := dataplane.NewComposingRuntimeWorker(
    func(ctx context.Context, db port.DatabaseRepository, secrets secret.SecretProvider) (contract.DataPlane, error) {
        objects, err := dataplane.NewStateStorage(ctx, secrets, scout.Config().DataPlaneSettings())
        if err != nil {
            return nil, err
        }
        plane := newProductDataPlane(db, secrets, objects)
        return plane, plane.Compose()
    }, workerID, dataplane.QueueTuning{Settings: func() domain.DataPlaneSettings {
        return scout.Config().DataPlaneSettings()
    }},
)
worker.Caption, worker.Interval, worker.HCPort = "agent-runtime", 1, 8105
worker.LoadConfig = common.LoadConfig
err = worker.Run(ctx)
```

Every worker's `Caption` is its `service_registry` name: keel refuses an empty one or one longer than `worker.MaxServiceNameLen` (16 characters) with `worker.ErrCaption`, and a worker that cannot register does not run.

The default model gateway and the default router share one `TableCandidateCatalog`, stamped
with `agent_model_region`: a tool-bearing or schema-constrained request is confirmed against
the same tenant catalog that routed it. Assign `Catalog` to replace both at once.

`Knowledge` and `Entitlements` are injected, not defaulted: they need a loader bound to the chunk bucket, and a plane without them reads no knowledge whole. `agent_state_bucket` has no default and an empty value is `ErrNotReady`: turn input and conversation state must never land in a bucket a product serves publicly. `agent_step_claim_lease` must outlast `agent_loop_deadline`, or composition is refused. A tool transport other than `InProcessTransport` needs `Credentials` set. The default cost breaker has no limits and only records spend; assign `Governor` to enforce one. Build one `isolation.ReleaseLimits` and use it as the plane's `PrincipalLimits`, as `BudgetLedger.Releases`, which `Compose` refuses to leave unset, and as the `ReleaseLimits` of `StudioLimits` and `ReleaseCaseExecutor`, so Studio, evaluation, and the runtime read one frozen release the same way.

`scout.NewControlSet(cfg)` builds the tenant rate limiter and model capacity scheduler from the `agent_*_rate`, `agent_*_burst`, `agent_max_tenants`, and `agent_model_capacity*` flags. `scout.ActiveControls()` is the same pair following the active configuration: it is rebuilt when `SetConfig` publishes a new one, and a configuration it cannot be built from fails every admission. Share one set per process — a second one doubles every limit.

### Limits, retry advice, and stage attribution

Limiters with a known retry time return keel `limiter.LimitError`, which preserves Scout's domain sentinel and implements keel's `port.RetryAfterError` and `handler.HeaderCarrier`, so `Retry-After` reaches the client. An exhausted day or month release budget advises the end of its period; rolling and tenant budget denials do not invent a reset time. Streaming and retrieval use internal stage wrappers; durable fleet attribution belongs in structured observations rather than behavior in the value-only `domain/` package.

`isolation.BudgetLedger` implements attempt-aware reserve-then-settle. A live attempt replays idempotently, before any admission check, so cancellation and `TurnRuntime.Abandon` always recover it; a nonterminal turn may replace an expired attempt after fencing it. `Commit` records actual usage, including overruns, and `Expire` reclaims dead holds. `ReserveOperatorAction` (`contract.OperatorBudget`) holds one tool call a person makes in a turn they operate against the tenant envelope only, charged to the person with its own attempt numbering, never to the release budget. Every hold is charged to its turn's conversation agent and must fit both the tenant's rolling envelope (`TenantBudgetPolicy`) and the agent's frozen release budget, read through `Releases`:

- A release `budget` names its period — `turn`, `rolling` over `window_seconds`, or a calendar `day` or `month` in an IANA `timezone` — and a cost ceiling freezes its currency's exponent. A child scope narrows a budget only within the same period, window, timezone, currency, and exponent.
- A per-turn budget narrows the turn's token and cost caps. Each step receives what is left as `StepInput.Spend`, the tool loop narrows its limits by it and needs a `Pricer` when a cost ceiling applies, and a governed turn hold is clamped to the ceiling.
- A rolling, day, or month budget sums the agent's settled usage and live holds in the current period, computed from the database clock and correct across DST. A hold above the whole ceiling is `ErrBudgetExceeded`; one that does not fit beside earlier use is a `LimitError` scoped `agent_budget` (`isolation.AgentBudgetScope`). A spent axis admits nothing, and a hold quoting no cost against a cost ceiling is refused, so the turn estimator must quote cost.
- A budget the ledger cannot enforce — no window, no or an unknown currency, a changed exponent, another currency, no cost quote — is `*domain.BudgetUnenforceableError`, which is `ErrDegraded`, so the turn fails closed. `BudgetLedger.Spend` (`contract.PrincipalBudgetSpend`) reports the current period's settled and held use, and the Studio limits report shows it beside the budget or its problem code.

A delegated hop settles for itself: `dataplane.TurnAgentInvoker` runs the delegate as its own turn, under its own principal and the authority chain of its delegator, holding no more cost than the budget passed down, and the delegating step reports no usage of its own. Cost-breaker tracking capacity rejects in `Allow`; `Record` preserves completed work and counts records with an untracked scope. `isolation.NewTenantRateLimiter` builds the shared process limiter used by turn, tool, and model gateways; `modelgateway.NewFairCapacityScheduler` builds the tenant-fair model capacity pool.

### Distributed admission and latency budgets

`isolation.NewDistributedTenantRateLimiter` names Scout's three lanes — `turn`, `tool`, `model` — over keel's `limiter.DistributedRateLimiter`, mapping each tenant onto keel's admission partner. keel owns the machinery: partner and fleet windows charged as one all-or-nothing `cache.CacheService.Admit` decision, hot-key coalescing to the exact boundary, locally refused exhausted windows, and an epoch-aligned local fallback carrying `FallbackFraction` of each limit while the store is unreachable. `Degraded()` and `Close()` pass through; a rejection is a `limiter.LimitError` scoped `<lane>.partner` or `<lane>.fleet`. `isolation.NewTenantRateLimiter` is the single-process form over `limiter.LocalRateLimiter`.

`isolation.NewLatencyBudgetAllocator` turns the caller's deadline, or `TenantRuntimePolicy.TurnTimeout` when it is shorter, into a `domain.TurnBudget`. Generation is reserved first from an injected `contract.StageLatencyModel` — `StaticStageLatencyModel` ships the starting p95 table above — then prompt build and guardrail take their configured slices, and embedding, retrieval, and rerank receive what remains above their floors. A deadline that cannot cover admission, prompt build, minimum generation, and guardrail is rejected with `domain.ErrDeadlineInfeasible` before any work starts. `isolation.ApplyBudget` stamps the retrieval slice onto a `domain.KnowledgeQuery` so retrieval and reranking stop inside their share instead of eating generation time.

```go
budget, err := allocator.Allocate(ctx, request, policy)
if errors.Is(err, domain.ErrDeadlineInfeasible) {
    return reject(err) // never start a turn that cannot finish
}
query, err = isolation.ApplyBudget(query, budget)
```

Every limit in both services is a validated constructor input; [Configuration](configuration.md) maps each one to the `flag` a downstream binary should declare.

### Streaming, cancellation, and reconnect

`handler.ConversationHandler` exposes the common HTTP transport over any composed
`contract.DataPlane`: `POST <base>/turn`, `GET <base>/turn/stream?request_id=&cursor=`
as SSE, `POST <base>/turn/cancel` through the plane's `Stopper`, `GET <base>/agents?agent_type=`, and, with `History`
(`dataplane.TurnHistory`, with `EndUserRef` when the ledger keys conversations by the product's
own end-user ref), `GET <base>/turns`, the person's turn history. Inject its
`CallerResolver` to map the authenticated product session to the tenant context and the
person a turn acts for (`handler.SessionCaller` takes the session's partner and user), and
set `BasePath` when mounting it outside `/api/conversation/`. The data plane resolves the
serving agent from `agent_type` and an optional `agent_name`, resolves its principal, and
authorizes the person; see [API surface](api_surface.md#conversation). An expired replay cursor is answered with
the terminal frame rebuilt from the durable turn record; admission and cancellation errors
retain their typed 4xx/5xx status and limiter `Retry-After` advice. `cursor` is the next
sequence wanted (the last rendered sequence plus one; sequences start at 0). Frames are
`event: turn`; a failure after the stream opened is one `event: error` carrying
`api.ConversationStreamError` (the status it would have had, 410 for a cursor that expired
under a turn still running) before the stream closes. Like regular HTTP errors, 5xx stream
errors expose only a correlation request id; their real detail is logged server-side. A turn
suspended for approval ends its delivery with a frame that is `final`, carries an
`error_code`, and whose last event is `approval_pending`; the resumed turn reuses that
frame's sequence, so a client keeps its cursor on it and reconnects once the approval is decided.
A held turn ends its delivery the same way on a `held` event (error code `held`) and continues
at that sequence once released; a turn held at once, whose stream the cache does not hold,
gets that frame rebuilt from its durable record.

`dataplane.StreamPump` guards every emitted payload, cancels generation after publication failure, and stops after the observed output budget. Non-publication failures get one bounded terminal-publish attempt. `dataplane.MemoryReplyHub` disconnects slow subscribers and supports retained replay through `SubscribeFrom`; a retained sequence retries only when its content matches, while divergent or trimmed retries fail. A publisher treats `ErrReplayExpired` from an older sequence retry as success-equivalent because the stream has advanced beyond verification. Both hubs advance a stream's `(fence, sequence)` atomically: a frame below the stream's fence is `ErrFenceLost`, and only a higher fence may replace the frame at the head, which is where a resumed or released turn continues. `MemoryTurnControl.Watch` lets cancellation stop a turn without ending its conversation and `RequestHold` ask it to hold; it has no fence authority, so the memory stores refuse a fenced-out owner's writes instead.

When the runtime runs in a worker process, replies and turn control cross processes:

- `dataplane.CacheReplyHub` is the same publisher and replaying subscriber over the shared keel cache, so any ingress process serves any reconnect. Frames are a delivery buffer that expires after `Retention` (10m), never the record of a turn: a cursor behind an expired frame is `ErrReplayExpired`, and for a request the cache holds nothing for, `Records` supplies the final frame of a turn that already ended or is held, so losing the cache never loses an answer. A wake-up travels over one cache pub/sub channel per process and `PollInterval` (500ms) covers a lost one. A suspended or held turn's final frame ends that delivery only; the resumed turn continues the stream at the same sequence under its higher fence. The head advances by keel `CompareAndSet`, and the frame is stored by compare-and-set too, so a publisher overtaken by a higher fence stores nothing; a stream the cache no longer holds restarts at any fence.
- `dataplane.TableTurnControl` records a cancellation (`cancel_requested_at`, `cancel_reason`) or a hold request (`hold_requested_at`, `hold_reason`) on `conversation_turn`, so neither can be lost and either also reaches a turn that is queued or picked up later. `RequestHold` holds a queued or suspended turn at once and asks a running one to hold at its next durable checkpoint; `Release` returns a turn held at the expected fence to the queue. `TurnRuntime.Control` (`contract.TurnControlWatcher`) derives the turn's context from it: the worker polls cancellation, hold request, fence, and status every `PollInterval` (1s), an optional `Cache` wake-up makes it immediate, a cancellation or a moved fence stops the turn, a hold request only raises the flag the next checkpoint reads, and a state that cannot be read three times in a row stops the turn with that error. Cancelling a suspended, held, or operated turn returns it to the queue under a new fence in the same transaction; the worker that picks it up runs no step, ends it `X` (cancelled), and releases the reservation the turn kept. It is also where people operate held turns: `TakeOver`, `IntendCall`, `Act`, `HandBack`, and `Finish` run under the holder's store-clock lease ([turn takeover](turn_takeover.md) §5), `OperatorEntries` feeds `TurnRuntime.Operator`, which hands each step its entries through `StepInput.Operator`, and `LapseHolds` is what `TurnHoldLapseWorker` runs.
- `turn_queue.acting_context` carries who a turn acts as — principal with its authority chain, `OnBehalfOf`, delegation bounds, work item, and tenant context; references and bounds, never a credential — so a delegated turn crosses the queue intact. A row whose context names another tenant is `ErrForbidden`. `QueueTurnDispatcher.Enqueue` of an already acknowledged delivery requeues it when its turn is queued again, which is how a resumed or released turn reaches a worker.
- A runtime turn's history row is completed with it: `DurableSessionStore.Complete` writes `result_kind` and `result_payload` (`json` verbatim, `text` wrapped, `reference` above 64 KiB) and `TableTurnRecordStore.Fail` writes `error_text`, each in the statement that ends the turn.

### Checkpoint and replay

Persist each completed step before beginning the next. A replacement worker loads the latest revision and uses `StepIdempotencyStore.Begin` to reuse a committed result or replay only unfinished work. External tools receive the same stable idempotency key when supported.

Write the durable checkpoint before refreshing the hot cache. Reject optimistic revision conflicts and invalidate stale cache entries. Never acknowledge work from cache state alone.

`dataplane.DurableSessionStore` is the authoritative store over `conversation_turn`, `step_checkpoint`, and `session_snapshot`. State bytes never enter a row: an injected `ObjectStateCodec` — `dataplane.ObjectStateStore` over keel object storage — dehydrates them to a content-addressed object and the row commits only URI and SHA-256 digest, which `Load` verifies before returning state. `Checkpoint` uploads first, then runs one transaction that inserts the checkpoint and compare-and-swaps `session_snapshot.revision` from the expected value to expected+1, where expected 0 creates it; a moved revision is `domain.ErrRevisionConflict` and the upload is discarded unless a durable row already references the same digest. The store never invents a missing fingerprint, currency, or digest — an incomplete checkpoint is `domain.ErrValidation`.

`dataplane.StepIdempotencyStore` makes interrupted steps replayable over `step_idempotency` with a configured `ClaimLease`; every call presents the turn's owner and is refused with `ErrFenceLost` once its fence moved. `Begin` claims an unknown step, replays a committed result from object storage, rejects a live claim with `domain.ErrConflict`, and re-claims a lease-expired or abandoned row. A worker that crashes after `Commit` but before acknowledgement replays the stored result, never the side effect; duplicate delivery of the same result is a no-op.

`SessionCoordinator` keeps the cache subordinate to durable state: the durable write completes first, cache entries carry `Revision`, a revision older than one this process wrote is never served, an in-flight read overlapping a write invalidates instead of repopulating, and `MemoryCacheConfig.RemoteTTL` bounds the local TTL so a local entry never outlives the shared one. [Persistence](persistence.md) states the transaction boundaries, order of durability, and orphan cleanup in full.

```go
store := &dataplane.DurableSessionStore{
    DB: db,
    Objects: &dataplane.ObjectStateStore{
        Storage: stateObjects, KeyPrefix: "state", MaxBytes: 8 << 20,
    },
}
coordinator := &dataplane.SessionCoordinator{Store: store, Cache: sessions, Metrics: metrics}
```

### Guardrails

Apply input policy before model submission, tool policy before arguments leave the platform, tool-output policy before results re-enter the graph, and output policy before each reply frame is published. Policies that require wider context may buffer output at an explicit latency cost.

`guardrail.LayeredEnforcer` composes a release-independent baseline with the tenant's pinned `GuardrailConfig`. Both layers run at every stage and their hits are unioned, so release rules may strengthen policy but can never disable a baseline rule. Rules are a typed, versioned envelope validated at publication by `RuleSetCompiler` and compiled once per `RulesDigest`; runtime recomputes the digest and fails closed on mismatch. Structural rules — sizes, small JSON schemas, tool and destination allowlists, phrases, bounded regex, untrusted-content fencing, irreversible-tool approval — are deterministic and shipped, while PII, toxicity, malware, prompt-injection, and jailbreak rules call injected `ClassifierProvider`s — `guardrail.ModelClassifier` serves all five through the model gateway as the inspected subject's tenant and principal — and fail closed when a provider is missing. Every hit produces a redacted `SafetyEvent` carrying rule ids, layer, action, severity, versions, and duration, never the inspected content.

`EnforcerConfig.Restrictions` adds the platform's and the tenant's restriction layers between the baseline and the release, read at each inspection through a `contract.RestrictionLayerReader`. `BaseDataPlane` composes `policy.TableRestrictionLayers`, so a new prohibition reaches running agents within its read TTL (`DefaultRestrictionTTL`), with no redeploy or republish; an unreadable layer, or one whose content no longer matches its digest, fails the inspection. See [Restriction layers](governance.md#restriction-layers).

A Studio release's own rule set is its type's `AgentTypeDescriptor.Guardrails`, each replaced in place by the agent's rule with the same id, followed by the agent's other rules. A reused id must tighten what it inherits from the baseline, the restriction layers, or the type (`guardrail.CheckTightening`), and `controlplane.StudioGuardrails` freezes the set as the release's `guardrails` section and stores it as its `guardrail_config` version in the publish transaction, so the enforcer runs exactly the rules that were reviewed. A safety event carries the agent whose release was inspected and the request id, and Studio pages an agent's events through `contract.SafetyEventQuery`.

Streamed output uses the optional `StreamingGuardrail.OpenOutputSession` capability instead of per-chunk inspection: the session holds back one lookback window so a phrase or bounded regex spanning chunk boundaries is caught before either half is published, and after a violation it releases nothing further. `TerminalFrame` builds the payload-free policy-safe final reply. See [Guardrails](guardrails.md).

The tool path is unavoidable rather than optional: `GovernedGateway` runs `BeforeTool` after authorization and before credentials, egress, and transport, so blocked arguments never leave the platform, and `AfterTool` after output validation. `toolgateway.NewCircuitBreaker` is the default `ToolCircuitBreaker` — closed → open → half-open with one generation-fenced recovery probe, LRU-bounded tenant × tool state, and optional shared destination health — with an injected failure classifier so cancellation, tenant input errors, and authorization rejections never trip a dependency breaker.

```go
gateway, err := toolgateway.NewGovernedGateway(toolgateway.GovernedGatewayConfig{
    Registry: registry, RateLimiter: limits, Authorizer: authz, Credentials: creds,
    Egress: egress, Transport: transport, Validator: validator,
    Guardrails: enforcer, GuardrailConfigs: configs,
    RetryAttempts: 3, RetryBaseDelay: 50 * time.Millisecond, Timeout: 5 * time.Second,
})
```

`toolgateway.ReleaseGuardrailConfigs` is the `ToolGuardrailConfigResolver` over a `GuardrailConfigRepository`: it reads the policy of the release the calling agent principal is pinned to, which the runtime pins to the conversation's version, so tool-stage guardrails enforce the release's rules and not the baseline alone. An agent principal with no release is refused; a principal that is not an agent runs no release and gets the baseline.

`guardrail.MarkUntrusted(label, content)` fences externally authored text with the enforcer's own marker for callers that build a prompt outside the runtime, such as a one-shot `ProviderAgent` call; `guardrail.UntrustedContentNotice` states the rule once per prompt. The closing marker is removed from the content in any letter case, including one that only forms after an inner occurrence is removed.

### Tenant controls

Admission limits, token and cost reservations, weighted scheduling, concurrency leases, provider quotas, bounded queues, and cost circuit breakers must all use tenant identity. Regulated or high-volume tenants can opt into dedicated capacity through policy rather than provider-specific branches in business services.

## Knowledge and tools

Knowledge is versioned independently because it requires ingestion, immutable document bindings, embeddings, tenant-filtered vector search, and source attribution. Revalidate relational document bindings after vector search before loading content.

### Ingestion

`knowledge.IngestPipeline` is a bounded synchronous batch executor behind `contract.BulkKnowledgeIngestor`: load and verify the SHA-256 source digest, decode, chunk deterministically, optionally redact, embed, then publish. Stages hand off through buffered channels with independent worker counts, so a slow index applies real backpressure instead of growing a queue, and every stage closes only after its writers exit. Results come back correlated in input order: a systemic failure — canceled context, provider outage, invalid configuration — cancels the batch and returns an error, while an isolated bad document records a terminal item result. Chunk content goes to object storage first, vectors next, and relational `knowledge_document` and `knowledge_chunk` rows last in one transaction; a failed transaction removes the vectors it just wrote. `SectionChunker`, `PlainTextDecoder`, `DocumentDecoder` (PDF and DOCX through keel's `extract.TextExtractor`), `ObjectStorageLoader`, and `PolicyRedactor` are the reference ports, and product-specific decoders stay downstream.

Immutability is enforced by versioning services rather than in-place edits. `VersionPublisher.EnsureVersion` is the control-plane call that creates a `knowledge_base` and `knowledge_base_version` before ingestion — a replay for the same embedding, `ErrConflict` for a different one, since a published version never changes — and the pipeline never creates them. `ManifestStore` builds a document's new version fully, switches the active pointer, and marks the old one for garbage collection; `Tombstone` hides a deleted document from retrieval long before its rows are reclaimed. `VersionAliaser.Swap` is a compare-and-set on the knowledge-base generation pointer, so a rechunk or re-embed lands as a side-by-side version that becomes visible atomically. `TableSourceChangeSource` is the CDC/outbox port producers write to inside their own transaction, `Reconciler` reports freshness lag and orphan chunks, and `GarbageCollector.Sweep` drains superseded and tombstoned versions in bounded batches — chunk objects through its required `Objects` (`ObjectChunkStore.DeleteChunks` removes a document version's prefix, so objects whose rows are already gone go too) before the rows, inside the same transaction, so a failed delete keeps the rows for the next sweep. Scout ships no ingestion binary: compose these into a keel `worker.JobWorker` as shown in [Knowledge ingestion](knowledge_ingestion.md).

### Retrieval

`knowledge.PgVectorIndex` is the reference `KnowledgeVectorIndex` over `knowledge_chunk_vector`. It compiles the whole visibility scope into the query — tenant partition, immutable knowledge version, entitlement labels, and an existence check that the chunk's version is still the document manifest's active, untombstoned version — so a forbidden or superseded chunk is never a nearest neighbor the application has to discard afterwards. A document with no manifest row is invisible rather than unfiltered. Chunks carry a JSON array of grant labels, a `KnowledgeQuery` carries the labels its principal holds plus `EntitlementsDigest`, and the index fails closed with `domain.ErrForbidden` when either is missing, malformed, or stale. Deployment installs the `vector` extension and calls `EnsureIndexes(ctx, dimensions)` once per embedding width; `PgVectorRetriever` and `PgTextRetriever` are the cosine and `tsvector` legs a `HybridRetriever` fuses.

`NewCachedRetriever` decorates any retriever with a bounded LRU keyed by tenant, knowledge base and version, TopK, entitlements digest, query digest, and the `RetrievalCacheKeyer` scope of embedding model version, index generation, and policy version; call `Invalidate` after an entitlement or index-generation change. `NewShardedRetriever` fans one query out to shard retrievers under a concurrency bound and k-way merges their sorted results with score-bound early termination.

Not every document is a corpus to search. `knowledge.TablePinnedKnowledge` resolves the bindings an agent version marks `mode_code = whole` — standing rules, a compliance pack, a client-memory section — into full, version-pinned documents, reassembled from the same authorized, redacted chunks retrieval searches, under the same tenant, manifest, tombstone, and entitlement rule. It reads only `knowledge` tables, so a product that never searches installs neither `knowledge_vector` nor an embedder: `IngestPipeline` without `Embedder` and `Index` ingests for whole reads alone. `agent_knowledge_document` names which documents a binding reads whole; naming none reads every document of the bound version, in binding order. A binding above its `max_whole_tokens` ceiling is `domain.ErrExecutionLimit` and a bound document with no authorized chunk left is `domain.ErrNotFound` — neither is silently truncated or skipped. A release binding nothing whole needs no entitlements; one that does and whose release grants none is `ErrForbidden`. Similarity retrieval stays the default for everything else.

The documents reach the turn through `ReleaseLoopRequestBuilder`: with `BaseDataPlane.Knowledge` and `Entitlements` set (`TablePinnedKnowledge` over a loader bound to the chunk bucket, `ReleaseEntitlements`), every loop step reads the bindings of the principal's pinned agent version and appends them to the task context as fenced data (`knowledge.PinnedContext`), bounded by `agent_guardrail_max_input_bytes` and fail closed above it. Similarity retrieval for a turn stays a product's `Task` hook, since its query and usage are product decisions.

```go
index := &knowledge.PgVectorIndex{DB: db, Embedder: embedder}
hybrid := &knowledge.HybridRetriever{Legs: []contract.KnowledgeRetriever{
    &knowledge.PgVectorRetriever{Index: index}, &knowledge.PgTextRetriever{Index: index},
}}
cached, err := knowledge.NewCachedRetriever(hybrid, keyer, knowledge.CachedRetrieverConfig{
    Capacity: 10_000, TTL: 5 * time.Minute, LoadTimeout: 10 * time.Second,
})
```

### Working set

What an agent remembers is not what it may reason over for one turn. `contract.WorkingSetCompiler` selects a turn's minimum authoritative working set: the smallest model-active context that keeps the required evidence and the controlling authority. `workingset.Compiler` is the deterministic implementation; it makes no model call and reads a product's `contract.WorkingSetCandidateSource`. Each `domain.WorkingSetCandidate` carries content or a digested reference, provenance, authority rank, its standing (`current`, `stale`, `superseded`, `outranked`, `conflicted`) as the source judged it, reliability, token cost, and the `Required` and `Controlling` flags; the source also names the keys the turn requires. The compiler never re-judges standing: for Charter facts, `charter.FactCandidates` maps `evidence.Queries.CurrentFacts` (maxAge, supersession, `factAuthority.ranks`, equal-rank conflict) onto candidates keyed by attribute.

Scout offers a release's own context as sources, merged with a product's through `workingset.Sources`. `knowledge.ReleaseCandidates` retrieves the task from every retrieval-mode binding of the pinned release under the caller's entitlements (`Entitlements`, `Retriever`; `TopK` from `agent_working_set_retrieval_top_k`), and, with `Pinned`, offers each whole-mode document as a required candidate, so a document over the budget fails the step rather than being cut. `memory.Candidates` offers each memory section, ranked below knowledge. Composed this way, leave `BaseDataPlane.Knowledge` and `Memory` nil, or the same text is also appended unbounded. A graph step of kind `K` has no executor and fails closed: retrieval runs when the loop step compiles its set, because a step's state is published to the client before its next step reads it. What a source spends offering its candidates, such as query embeddings, travels as `WorkingSetCandidates.Usage` into `WorkingSet.Usage` and out of `ToolLoopRequestBuilder.Build`, even when the build fails; `GovernedEmbedder` attributes each vector's tokens to its route, so the loop prices them through its `ModelPricer` and settles them with the model usage, under the same cost bound and in the same usage report. A cost-bounded loop refuses retrieval usage attributed to no model. A resumed step compiles, and so spends, again; a retrieval cache hit spends nothing. The set keeps every candidate offered in `Offered`, which an evaluation's control arm replays ([evaluation](evaluation.md#preservation-and-assurance-metrics)).

Only current and conflicted candidates are eligible. Required, controlling, and conflicted candidates, and every current candidate of a required key, are kept; if they exceed `agent_working_set_max_tokens` the compilation fails with `ErrExecutionLimit` rather than truncating. The remaining current candidates fill the budget by rank, then reliability, then cost. A source offering more than `agent_working_set_max_candidates` fails the same way. The assurance (`working_set_assurance`) is `C` conflicted when any candidate is conflicted, else `I` insufficient evidence when a required key has no current candidate, else `U` unverified when nothing is required, else `B` bounded when the budget left out current context, else `V` verified.

With `BaseDataPlane.WorkingSet` (or `ReleaseLoopRequestBuilder.WorkingSet` with a `WorkingSetRecords`) set, every loop step compiles the set, records its assurance in `conversation_turn.working_set_code` and each selected and excluded candidate id in `turn_working_set_item` (`TableWorkingSetRecorder`, behind the owner's fence), and appends the selected items to the task context as fenced data. A `C` or `I` set stops the step with `ErrWorkingSetUnassured` before the model is asked, and the runtime holds the turn with hold code `E` for a person, who takes it over to clarify, reply, or finish it ([turn takeover](turn_takeover.md)). The request carries the assurance to every tool call, and `GovernedGateway` refuses a non-read-only call unless it is `V` or `B` (`ErrForbidden`, recorded as a denied `tool_invoke` decision with reason `unassured`). Without a compiler the request, the record, and the gateway behave as before.

The model never calls a destination directly. A governed tool path resolves the registered immutable version, validates the arguments against its input schema, authorizes tenant and agent access, retrieves scoped credentials, validates egress, applies timeout/retry/circuit-breaker policy, validates output, and records a redacted audit event.

### Running tools in process

`toolgateway.InProcessTransport` serves tools implemented in the same binary: register one `InProcessHandler` per tool id and register the tool with `InProcessEndpoint(toolID)` (`inprocess://<tool id>`). The handler receives the `ToolCall` the gateway authenticated, so the tenant and principal come from the call and never from model-supplied arguments; other endpoints go to `Next`. `InProcessCredentials` answers those tools with no secret under the principal's own authority and delegates the rest. `TableEgressPolicy` admits an in-process endpoint without a rule and any network endpoint only when the tenant holds a `tool_egress_rule` of that tool version for its exact protocol, host, and port; its `Allow` records that rule for a registered tool version's endpoint. A tool's registered `Timeout` and `MaxAttempts` win over the gateway defaults. `ToolCall.OnBehalfOf` names the human the turn acts for — recovered from the conversation for a queue-delivered turn — so a handler can authorize per user without a query.

```go
transport := &toolgateway.InProcessTransport{}
_ = transport.Register("site_audit", auditHandler)
gateway.Transport, gateway.Egress = transport, &toolgateway.TableEgressPolicy{DB: db}
gateway.Credentials = &toolgateway.InProcessCredentials{Transport: transport, Next: boundCredentials}
```

### Verified effects

A provider accepting a mutation is not the mutation having landed. A tool registered with `ToolDefinition.VerifyEffect` succeeds only once `GovernedGateway.Effects`, a `contract.ToolEffectVerifier`, reads its postcondition back; without a verifier the call is refused before the transport. The verifier never mutates, stores what it saw as immutable `ObjectRef` evidence, and returns a `domain.EffectObservation`.

| Observation | Outcome |
|---|---|
| satisfied before the mutation | the effect already landed: the transport is not invoked and the verifier's `Output` is the result (`Reconciled`) |
| violated before the mutation | the mutation runs |
| satisfied after it | the call succeeds with `ToolResult.Effect` |
| violated after it | `ErrEffectViolated`; sent again under the same idempotency key, within the attempt ceiling, only when the tool declares `RetryWhenEffectAbsent` |
| failed, unrecognized, or without evidence | `ErrEffectUnknown`: never success, and no blind mutation |

The gateway observes before every attempt, so a retry or a redelivered call reconciles instead of repeating the effect. The tool loop journals the observation with the call and emits it as the typed `effect` event, so replay keeps the evidence without a second call and the model sees only the `effect_violated` class; an unknown effect holds the turn (below).

### Call outcomes

`GovernedGateway.Invoke` classifies every failure by what became of the call, and the tool loop records each non-read-only call in `turn_call_outcome` through a `contract.CallOutcomeStore` before it leaves ([turn takeover](turn_takeover.md) §4, [persistence](persistence.md#call-outcomes)):

| Error | Meaning | Row |
|---|---|---|
| `ErrNotSent` | Refused before it left: validation, rate limit, registry, authorization, policy, approval, `BeforeTool`, egress, admission, credentials, or the first pre-observation | `F`, or retracted when the loop ends |
| `ErrNoEffect` | Sent, and definitely no effect: a retryable answer, a transport proving it never reached the tool, or a tool refusing before acting (an in-process handler wraps it) | `F` |
| `ErrEffectViolated` | The verified effect is absent | `F` |
| `ErrOutputWithheld` | Took effect, but breaker settlement, `AfterTool`, or the invocation audit failed after it | `C`; the model sees only the class |
| `ErrEffectUnknown` | Any other failure of a sent mutating call, invalid output included | `U`, and the turn holds |

A read-only tool's failures are not reclassified, and a custom gateway or transport follows the same classes; a plain error from a mutating call holds the turn. A tool may answer asynchronously with `ToolResult.Acceptance` (`domain.ToolAcceptance`) only when the composition declares its lookup support in `GovernedGateway.Outcomes` (`domain.ToolOutcomeTraits`), and the same declaration's `DedupesByKey` is the only thing that lets an unobserved call be sent again. `GovernedGateway` is also the `contract.ToolOutcomeReconciler`: `Reconcile` settles an unobserved call from its effect verifier or the composed `ToolOutcomeLookup` without sending it, passing a completed result through output validation and `AfterTool`. `TableCallOutcomeStore` is the table store and also the `confirmation.ReconciledCalls` hook; `MemoryCallOutcomeStore` is the single-process store for tests and the evaluation sandbox. How a product reads a field back, compares business state, or remediates a mismatch stays downstream. `charter.Runtime.Observer` is the matching injection point for Charter postconditions and required structured evidence; it returns the observed `Facts` and the records stating them, which predicate preconditions and required evidence items read before a mutation is submitted. A mutating contract that requires evidence is denied without an observer.

### Tool registry

`toolgateway.TableToolRegistry` is the `ToolRegistry` and `ToolBinder` over `tool_profile`, `tool_version`, and `agent_tool_binding`. `Register` compiles and canonicalizes both JSON Schemas — a schema using a keyword Scout cannot enforce (`pattern`, `format`, `oneOf`, `$ref`, …) is rejected, never half-enforced — and writes the profile and its version in one transaction; registering identical content again is a no-op in any formatting, and different content under the same `(tenant, tool, version)`, or a different display name for an existing profile, is `ErrConflict`. `Get` is tenant-scoped and answers another tenant's tool with `ErrNotFound`. `Bind` pins registered versions to one agent version all-or-nothing, and `List` returns only what that pinned agent version binds — which is what `BindingAuthorizer` enforces at invoke time. `SchemaResultValidator` is the matching `ToolResultValidator`.

### Bounded model↔tool loop

`dataplane.ToolLoopExecutor` is the `StepExecutor` for the `L` (tool loop) step kind: model → governed tool calls → observations → model, until the model answers without calling a tool. It offers exactly the tools the principal's pinned release binds, reaches them only through `contract.GovernedToolGateway`, and carries the principal, tenant, authority chain, and a stable per-call `ToolCall.IdempotencyKey` through every iteration.

Every model decision and every observation is appended to a `contract.LoopJournal` (`TableLoopJournal` over `step_loop_entry`, first writer wins, under the turn owner's fence) before the loop moves on. A requested hold is taken before each iteration after the first and before each call that is not read-only, once its decision is journaled, so a mutation is held before its effect. A redelivered step replays the journal, so a decision is never re-asked and a committed tool effect never repeats. A call that needs approval returns `ErrApprovalPending`, which suspends the turn; on resume the journaled proposal is presented again unchanged, so the digest the reviewer approved still matches. An edited proposal is refused with `ErrProposalRevised`, and its revision, read through `ToolLoopExecutor.Revisions` (`approval.Gate`, which `BaseDataPlane` wires when its `Approvals` implements `contract.ProposalRevisions`) and journaled as a `revision` entry, runs in its place under a fresh idempotency key through the whole governed gateway again, so it may park for approval once more; a call takes at most 8 revisions. A definite tool failure is returned to the model as an error observation carrying only its error class; limits, identity, and authority failures end the loop. A non-read-only call is recorded in flight before it leaves and settled together with its observation, and one whose outcome is unknown is never shown to the model as a failure: the turn holds until the call is reconciled (see [call outcomes](#call-outcomes)). A decision that leaves a call id empty or reuses one of the step is invalid output.

`domain.ToolLoopLimits` bounds iterations, tool calls, tokens, cost, identical repeated calls, and wall-clock time, the delegated budget in `StepInput.Bounds` bounds cost, and the per-turn release budget left in `StepInput.Spend` bounds tokens and cost. Each fails closed with `ErrExecutionLimit`, `ErrBudgetExceeded`, or `ErrLoopDetected`; a step's `ToolLoopConfig` may narrow every limit, never widen one, permits web search only when it sets `search`, and unknown configuration keys are rejected. A cost limit, a delegated budget, or a release cost ceiling requires a `Pricer` and a matching currency, or the step fails closed with `ErrDegraded`. A failed loop reports what it already spent through `LoopError`, and the runtime settles that usage instead of refunding it. The release's frozen `limits` setting, read through `contract.PrincipalLimits.ExecutionLimits` and carried in `StepInput.Limits`, lowers the loop's tool-call ceiling and deadline and the tenant's step and turn-duration ceilings, never raising one; its `turns_per_minute` is counted by the database clock when a turn opens, and a turn beyond it is `ErrRateLimited` with retry advice while a replayed request is never refused. `LoopTrajectory` projects a journal onto `domain.TrajectoryEvent`s for `evaluation.TrajectoryScorer`.

A release becomes executable at publication. The tools, tool loop, and skills its `AgentTypeDescriptor` declares, narrowed by the agent's `tool` and `skill` settings, are frozen into the definition (and its digest), and `StudioService.ReleaseWriters` run inside the publish and restore transaction: `TableToolRegistry` writes the bindings and `controlplane.TableExecutionGraphRepository` compiles and stores the graph (`ToolLoopGraphCompiler` yields the one-step `L` graph), so a release, its tools, and its graph commit together or not at all. After the writers run, the transaction re-reads the bindings: a release without an execution graph, or whose tools or skills no writer bound, is `ErrNotReady`, so a release that cannot run never publishes. A product that also governs its agents through Charter adds `charter.IdentityBinding` to the writers: it refuses a release whose agent id names no Charter `AgentIdentity` in the tenant's namespace, or whose version no definition of that identity in the same namespace declares as `definitionVersion` — a definition in another namespace never counts — so authority never splits between the two libraries. When the release froze its governance from a Charter `AgentDefinition`, that snapshot must name one of those declaring definitions at the release version, or the write is `ErrConflict`. `charter.GovernanceSource` (`Documents`, `Namespace`, optional `Link` and `Now`) is the matching `contract.GovernanceSource` for `StudioGovernance.Source`: it resolves the identity and its definitions by the same tenant-namespace rule, requires exactly one definition in force — lifecycle empty or active and validity containing today's UTC date — and fails closed otherwise. Composed together, release N publishes only while the definition declaring N is the one in force. Scout's foreign keys into Charter's stored documents name their `enterprise_object` ids, which only `contract.CharterObjects` resolves: `charter.DocumentObjects` (`Store`, Charter's keel `DocumentStore`, and `Namespace`) maps a tenant's identifiers of one kind to ids, a document not stored as that kind being `ErrNotFound`, and ids back to identifiers. `charter.UnitScopes` (`DB`, `Organization`, `Scopes`, `Objects`) attaches the tenant's configuration scopes to Charter organization units (`config_scope_unit`): `Attach` refuses a unit whose scope does not descend from the scope of its nearest attached ancestor, so scoped configuration inherits along the organization tree, and `Resolve` maps a unit, a position, or an assignment to a position or unit onto the nearest attached scope, or the tenant root as an empty scope id, for the product's principal resolution.

Governed tool-loop calls can run through Charter too. `charter.Runtime.Compose` resolves information shapes and evaluates CEL predicates (`predicate.CEL`), so typed inputs and outputs and predicate conditions are enforced as Charter's agent-runtime profile requires. `BaseDataPlane.WrapToolGateway` wraps the composed gateway; return a `charter.CapabilityGateway` whose `Invoker` and `Reconciler` come from `charter.Runtime.Compose` over a `Transport` that reaches the gateway it was given. A tool that `Capabilities` maps for the call's tenant (`charter.CapabilityMap` for a fixed map) is invoked as its Charter capability, and `MappedBinder.Tools` (`charter.BindingMap`) resolves a binding to its tool per tenant the same way: the product's `charter.Invocations` names the actor, assignment, scope, measures, and subjects, the gateway fixes the capability, inputs, idempotency key, and execution context, and Charter's authority, approval, separation of duties, ledger, effect verification, and `ActionRecord` govern the call before Scout's gateway performs it. Charter maps the tool's declared outcome from its output as validated, before the tool-output guardrails fence it; the loop keeps the guarded result, and a business error Charter declares over a successful output reaches the loop without the outputs the guardrails rewrote. Action and reconciliation times are microsecond-precise. A replayed key returns the recorded outcome without a second effect, and a call parked for approval releases its key. The execution context is the turn's request id, so Charter's `evidence.Queries.ActionsIn` lists a run's actions — denials, unknown outcomes, and the records reconciling them. With a `Reconciler`, an unknown outcome is reconciled from observation: at once while the attempt holds its fence, or when a redelivered call finds the key an earlier attempt left unknown, which Charter reclaims. A denied call is `ErrNotSent`, a call Charter settles failed `ErrNoEffect`, and any other non-executed status `ErrEffectUnknown`. The gateway is also a `contract.ToolOutcomeLookup`: `Lookup` reads the run's latest actions through `Actions` (at most `MaxActions`, default 1000 and hard limit 10000), picks the latest unreconciled unknown attempt with the same material inputs, or its latest record, and reconciles it without sending the call. Compose it as `BaseDataPlane.OutcomeLookup` and declare `Lookup` for those tools in `ToolOutcomes`.

The remaining collaborators have table-backed or default implementations: `controlplane.TableTenantPolicyRepository`, which also publishes an immutable policy version and moves the tenant's current pointer in one transaction (`PublishRuntimePolicy`), `TableGuardrailConfigRepository`, and `TableAgentDefinitionReader`; `observability.TableSafetyEventSink` over `safety_event`; `dataplane.ReleaseLoopRequestBuilder`, which renders the pinned release's prompt around `StepInput.Input` with a `Task` hook for product context, followed by the documents the release binds whole and its skill index; `dataplane.LoopBudgetEstimator`, which reserves the loop's ceilings; `ScoutConfig.ToolLoopLimits()`; `modelgateway.PinnedModelRouter`, which routes to the model the release pins through the tenant's catalog without capacity snapshots; and `modelgateway.FactoryProviderRegistry`, the `ModelProviderRegistry` that builds adapters on first use from an `AgentProviderFactory` and rebuilds them after `TTL`. `dataplane.RuntimeWorker` is the keel leased queue worker that drains `turn_queue` into the runtime.

```go
loop, err := dataplane.NewToolLoopExecutor(dataplane.ToolLoopExecutor{
    Requests: promptBuilder, Router: router, Models: gateway, Registry: registry, Tools: governed,
    Journal: &dataplane.TableLoopJournal{DB: db, Objects: objects}, Evidence: &guardrail.EvidenceValidator{Objects: objects},
    Outcomes: &dataplane.TableCallOutcomeStore{DB: db, Objects: objects}, Reconciler: governed,
    Dispatch: domain.ToolDispatchWindow{Timeout: 30 * time.Second, Attempts: 3, Grace: time.Minute},
    Limits: domain.ToolLoopLimits{MaxIterations: 12, MaxToolCalls: 24, MaxTokens: 200_000, MaxRepeatedCalls: 3, Deadline: 5 * time.Minute},
})
_ = executors.Register(domain.StepKindToolLoop, loop)
```

### Skills

A skill is an immutable, versioned procedure an agent loads on demand. `skill.TableSkillRegistry` is the `contract.SkillRegistry` over the `skill` module. `Register` stores a `domain.SkillDefinition` — a one-line summary, the procedure, the tool ids it uses, an optional input schema, example requests, and the golden set version that gates it — under the same idempotency and `ErrConflict` rules as tools. Tool ids, required skills, and file paths compare in byte order, which the reads keep with `COLLATE "C"` whatever the database collation. A tool the skill names must already have a registered profile, and so must each tenant skill version `Requires` names. The golden set reference is stored as given: Scout does not verify that the set version exists. `Register` creates the skill's profile with its first version; `EnsureProfile` creates it alone, so a product can reserve a skill id before publishing a version, and refuses an existing profile under another display name with `ErrConflict`, as `Register` does. `TableSkillCatalog.EnsureProfile` does the same for a catalog skill.

`skill.TableSkillCatalog` is the `contract.SkillCatalog` of platform skill versions no tenant owns, for curated procedures many tenants reuse. A catalog version carries no eval set or `DerivedFrom`, its tool ids are stored as given, and its `Requires` name registered catalog versions (`skill_catalog_requirement`), which cannot cycle because a required version exists first. Its optional `Origin` (`skill_catalog_origin`) pins the external source it was imported from — kind, locator, an immutable revision or a `sha256:` digest, and the stated license — and is part of the content an identical re-registration must repeat; rights decisions stay with the importer. A tenant uses one by registering a copy whose `DerivedFrom` names the catalog version, which must exist; the copy requires the tenant's copy of each catalog version its origin requires — the one its own `Requires` names, else the tenant's only copy (`ErrNotFound` without one, `ErrConflict` among several) — and declares it as its own requirement. `Derived` lists every tenant version copied from a catalog version, across tenants, `Dependents` the catalog versions requiring one, and `Imported` the catalog versions whose origin has a locator or digest, so a withdrawal or a fix finds them all. Restrict catalog writes, `Derived`, `Dependents`, and `Imported` to a platform principal.

A release binds skills the same way it binds tools: `AgentTypeDescriptor.Skills`, narrowed by the `skill` setting, are frozen into the definition and its digest, and `TableSkillRegistry` is the `ReleaseWriter` that binds them. Add it to `StudioService.ReleaseWriters` next to the tool registry. Publication fails with `ErrValidation` when the release does not also bind `use_skill`, every tool the bound skills use, and every skill they require at the required version. Releases bind tenant versions only.

At run time the model sees only the index. `ReleaseLoopRequestBuilder` appends `skill.Index` of the release's skills to the task context. The model then calls `use_skill`, and `skill.UseSkill` returns the procedure, which it serves only from the caller's pinned release. Each tenant registers `skill.UseSkillTool(skillIDs...)`. The in-process contract is read-only, so an agent that may only advise, draft, or act with approval loads a procedure without waiting for a decision, and carries a 10-second timeout and two attempts, so it registers on a `TableToolRegistry` without defaults. Given skill ids, its input schema enumerates them under a version derived from the set, so an agent type with a fixed skill set binds a `use_skill` the model cannot call with an unknown skill; publication refuses a release that binds a skill its `use_skill` does not enumerate. `BaseDataPlane` composes the registry and serves `use_skill` on an in-process transport.

`skill.TableSkillLoads` is the `contract.SkillLoads` over `skill_load`. Given `UseSkill.Loads`, which `BaseDataPlane` composes when its registry is the table registry, `use_skill` records each skill a turn loads once per request id, keyed to the release's binding of that skill, and a failed record fails the call. `Runs` counts, for one release and skill over `[from, to)`, the runs `agent_run` holds as settled in the window and those whose turn loaded the skill, so a product measures how often a skill is used without paging traces; it joins `agent_run`, so it needs the `runtime` module. `Purge` is a `contract.AgentRunPurger` deleting loads past the same retention horizon as the runs.

What stays downstream: `evaluation.SkillSelection` turns the skills' examples into golden cases, with a sandbox response for `use_skill`, scores the first skill loaded with `SkillChoiceHeuristic`, and reports `Accuracy` — but Scout does not run that eval at publish or refuse a release on its result. The product decides the threshold, runs the selection cases in its publish pipeline, and treats a skill version's `EvalSet` as the set to run. Scout's own `gate_decision` is consumed at rollout, not at publish.

#### Skill packages

`skill.TableSkillPackages` is the `contract.SkillPackages` that imports skill packages. `skill.PackageReader` reads a source. A folder holding `SKILL.md` is a package. Each markdown file in it that opens with front matter (`name`, `description`, optional `tools`) is the procedure of its own skill. Every other file is an artifact of the `SKILL.md` skill, such as a script or a JSON preset. `SKILL.md` may declare `path_keys` per artifact. A file outside exactly one package, a repeated skill id, or a missing field fails the read and names the file. A version is the first 12 hex digits of the SHA-256 over its file records, and media types come from a fixed table, so an unchanged package keeps its versions wherever it sits and whichever host reads it. The first `# ` heading of the procedure that first registers a skill is its display name; a later heading does not rename it.

`<file>.sig` holds the base64 ed25519 signature of `domain.SkillFile.SignedMessage`: the SHA-256 of the file's package path, content hash, and path keys. Signed bytes therefore cannot be moved to another path or stripped of their path checks.

`contract.SkillSource` lists a source's files. `skill.FSSkillSource` reads a file system, such as an embedded folder or a zip archive. `skill.ObjectSkillSource` reads a keel `storage.ObjectStorage` prefix, skips folder markers, and refuses an empty prefix. `skill.FileList` is files already in memory. `domain.SkillSourceLimits`, from `ScoutConfig.SkillSourceLimits()`, bounds one file, the file count, and all files together; a source stops reading at the first bound it passes.

`Import(actor, sourceID, locator, source, dryRun)` authorizes `AGENT_SKILL` `IMPORT` at the tenant-wide value. It reports the source's versions, those new to the tenant, and the files added, changed, and removed against the source's last import, which is how Studio shows a source with unregistered changes. A source whose digest matches its last import is a no-op, and a dry run writes nothing. Otherwise it stores each new artifact under `scout/skill/<tenant>/<sha256>` with `PutObjectIfAbsent`, registers the versions with their files in `skill_file`, and records the source in `skill_source` and `skill_source_version`. Versions are registered one by one before the source is recorded, so a failed import is repeated safely. Registering a version that carries artifacts also needs `IMPORT_ARTIFACT`, which the seed grants only `SUPER`, because a worker runs those files. A release reaches a worker only through Studio publication, under its two-person review where the tenant requires it. `Imported(tenantID, sourceID)` returns the versions the last import defined; a product's `AgentTypeCatalog` fills `AgentTypeDescriptor.Skills` from it instead of keeping its own register. `Versions` and `Diff` need `VIEW`.

`Readable` names the sources the server reads itself, each a `SourceBinding{Locator, Source}`. `ImportSource(actor, sourceID, dryRun)` imports one without an upload, and its dry run is the drift check; `Sources` lists the tenant's imported sources and the readable ones never imported. With `Kinds` (`contract.AgentTypeCatalog`) set, `TypeSkills` returns the versions an agent type offers; with `Loads` (`contract.SkillLoads`), `LoadCount` counts a release's settled runs in a window and those that loaded a skill; with `Catalog` (`contract.SkillCatalog`), `Versions` fills `Origin` from the catalog version a tenant version derives from. Every version carries `RegisteredAt`. All four need `VIEW`, and a missing dependency is `ErrNotReady`.

Two-person import is optional. With `Reviews` (`contract.SkillImportReviews`, implemented by `skill.TableSkillImportReviews`) set, an import that would write, for a tenant whose `Separation` (`contract.SkillImportSeparation`; nil reviews every tenant) requires it, registers nothing: it stores the files under `scout/skill/<tenant>/pending/<source hash>/<digest>`, opens a `skill_import_review` row keyed by source and digest, and reports `Pending`. The requester's `IMPORT` and `IMPORT_ARTIFACT` are checked before the hold. `Decide` needs `APPROVE_IMPORT` and a person other than the requester. Approval reads the held files back, refuses them when their digest is no longer the one under review, registers them, and only then closes the review, so a failed registration leaves it pending; either decision removes the held files. Importing the same content again reopens its review.

`Artifacts(principal)` returns every artifact of the skills the principal's pinned release binds, each with a signed URL lasting `URLSeconds` (`agent_skill_url_seconds`). A worker therefore runs exactly what the release was published with. The release, its bindings, and the immutable `skill_file` rows record which artifact hashes a run used.

On the worker, `skill.ArtifactCache.Sync` makes each `Dir/<skill>/<version>` folder the manifest names equal to it, through an `os.Root` so no path or symlink leaves `Dir`. It keeps a regular file with the recorded size and hash, fetches the rest over HTTPS, redirects included, installs only bytes of that size and hash, and removes other files in those folders. Folders of versions the manifest does not name are left alone, so releases with different artifact versions run side by side; the worker removes a version folder no live release names. With `PublicKey` set, it refuses an artifact without a valid signature by that key. `CheckPaths(link, arguments)` refuses tool arguments whose declared path keys, at any depth, leave the artifact's version folder.

### Typed turn events and evidence

`domain.TurnEvent` is the versioned event vocabulary — `text_delta`, `tool_proposal`, `tool_result`, `approval_pending`, `approval_resolved`, `held`, `operator_reply` (a reply a person sent in a turn they took over), `evidence`, `effect`, `progress`, `result`, and a typed, versioned `extension` for product payloads. A step returns events in `StepResult.Events` and the runtime publishes them on that step's `TurnReply.Events`, after the step is committed and its guardrails passed, so they inherit the frame's sequence, deduplication, and replay; `Payload` stays the opaque view. When an output guardrail rewrites the step's state, the rewritten state is what is checkpointed, returned, published, and carried as the `result` event's text. A tool result becomes an event only after the gateway validated it and applied the tool guardrails.

`domain.EvidencedAnswer` is the optional result shape for agents that make factual claims: each `Claim` cites `EvidenceRef`s. `guardrail.EvidenceValidator` accepts evidence only as an object whose digest verifies, a tool result of the same turn, a resource link such a tool returned (`ToolResult.Evidence`), or a fact the tenant verified (`EvidenceFact` with `FactKey`, among the `domain.VerifiedFact`s a product `contract.FactSource` returns as `Facts`); a URL the model supplies verifies as nothing. With `Claims` (a product `contract.ClaimDetector`), every claim detected in the answer text must appear in a supported claim, and one citing facts must be stated by one of them, so a claim the model leaves undeclared fails as `ClaimIndex` -1. A detected claim with a `Kind` is stated only by a fact of that kind, and matching folds case after the optional `Normalize`, such as dropping thousands separators. `ValidateText` checks text that declares no claims, such as generated copy: each detected claim must be stated by a verified fact, and a supported one cites those facts' keys. `ReleaseLoopRequestBuilder` states the `EvidencedAnswer` contract in the output format of a loop with `require_evidence`. A product composes both by setting `BaseDataPlane.Evidence`; work outside a turn calls `Validate` directly. The `EvidenceReport` names each unsupported claim and keeps the supported ones, so a caller can return the safe part. An `L` (tool loop) step with `require_evidence` fails with `ErrUnsupportedClaim` instead.

### Tenant memory

`contract.MemoryStore` is a tenant's living memory, which every turn reads and runs append to. `memory.TableStore` keeps one body per product-seeded `memory_section` in `agent_memory`: `Append` writes one line, dated by the store clock and stamped `stated by` a person (`MemoryStated`) or `verified by` a tool (`MemoryVerified`), and refuses any other source with `ErrUnprovenFact`. A tool may write only a section marked `agent_writable`. Past `agent_memory_section_max_chars`, the oldest whole lines give way. `BaseDataPlane.Memory` puts the sections into every turn's task context as fenced untrusted data ahead of pinned knowledge (`memory.Context`), within the knowledge byte bound; a read failure fails the turn. Section names, their captions, and the tool that appends stay with the product. Standing rules belong in the tenant restriction layer, not in memory: `tool_denylist` refuses named tools, and `exact_phrase` at `tool_input` refuses arguments that touch a subject.

### Outcome follow-ups

A product that measures what an agent's work achieved and asks the agent to read the result needs no Scout worker. Its own worker calls `ConversationIngress.OpenTurn` with a `RequestID` derived from the follow-up, so a redelivery only resubscribes, a `WorkRef` naming the measured change, and no `OnBehalfOf` when nobody asked. It then reads `StoredTurnReplyReader.StoredReply` and keeps the reply with its measurement.

## Principals and scoped configuration

Every governed operation names its acting subject. `domain.Principal` carries kind, id, tenant, scope, the release it is pinned to, its entitlements digest, and an authority chain, and it travels from `TurnRequest` through `StepInput`, `ToolCall`, and `KnowledgeQuery`. `GovernedGateway` rejects a zero principal and a principal whose tenant does not own the call, and `toolgateway.BindingAuthorizer` enforces the calling principal's `agent_tool_binding` at invoke time — tenant ownership of a tool grants nothing on its own.

Agents and humans resolve through **one** authorization model. Keel's authorization objects, actions, roles, and `low_limit`/`high_limit` bounds are subject-agnostic, so Scout adds only the subject side: `agent_permission` mirrors keel's `user_permission`, and `principal.RoleAuthorizer` runs the same grant query against whichever assignment table the principal kind selects. Agents are deliberately not rows in `user_account`, which is a store of interactive credentials no machine identity should inherit.

`service/scope` compiles configuration instead of resolving it per request. `configuration` is a per-tenant tree whose kinds Scout never interprets, `config_scope_binding` attaches one effective-dated, versioned value per resource kind, and `Compiler` folds the chain widest scope first into an `effective_agent_release` that `AgentPublisher` freezes. Two rules make the result safe: a `sealed` binding — set by its own scope, not by the child — cannot be overridden at all, and `LatticeChecker` compares each **merged** result against what it inherited, so a replace (`R`) that grants more and an append (`A`) that widens a set fail the same subset comparison. Every effective value keeps the provenance of the binding that won and of each binding it superseded. See [Authority](authority.md).

## Governed decisions, approvals, and credentials

`service/policy` is the decision point. `SetEvaluator` reads the policy statements frozen into the principal's effective release and fails closed three ways: deny beats allow regardless of order, no match is a deny, and an evaluator failure is a deny with an auditable reason. Patterns match exactly or with one trailing `*`, and the `policy` narrowing rule lets a child drop an allow or add a deny but never add an allow.

An allow may carry obligations — `require_approval`, `redact`, `cap_spend`, `record_evidence`, `notify`. `GovernedGateway` applies them before egress, and an obligation with no registered enforcer fails the call: silently skipping one would turn a conditional allow into an unconditional one. The operating modes from an agent's configuration are enforced here, never in prompt text.

`service/approval` makes human review durable. `Gate` opens a `turn_approval_request` and returns pending; `TurnRuntime` then **suspends** the turn instead of failing it, holding the budget reservation and acking the delivery. `ProposalDigest` binds a verdict to the exact call, and the resolve statement matches on it, so approving a changed action updates nothing. `Resumer` records the verdict. An approval returns the turn to `Q` (queued) and requeues its acknowledged delivery — both, because resolving without requeueing would park the turn forever; a rejection fails the turn; a turn held meanwhile keeps any verdict and stays held until released; an edit archives the revised arguments in `Resumer.Archive`, keeping only their URI and digest on `turn_approval_decision`, and requeues the turn so the revised call runs in place of the original as a new proposal linked to it. It is also the decider's inbox and redeems single-use decision links.

Three sources ask for approval, each a `domain.ApprovalAsk` with a rule id and risk tier: the operating mode (`autonomy`, high), a policy allow whose `require_approval` obligation may name a `risk_tier` (`policy`), and an `irreversible_tool_approval` guardrail rule (`guardrail`, high). `GovernedGateway` puts the mode and policy asks to the gate riskiest first, and the guardrail asks follow. `Gate` keeps a chain of at most 8 requests per call: an ask reuses its own request, a pending, rejected, expired, or edited request holds every later ask, and an approved one covers a different ask only at an equal or higher risk tier under the same route — otherwise the next request opens, so an approval is never reused for a stricter ask or another route's authority.

An agent's `approval_routing` setting declares routes: a match on tools, sources, and minimum risk tier; an approver as an opaque `role` or `position` reference; a deadline; at most 3 escalation steps that hand the work to another reference or extend the deadline; and `expire` or `hold` once the steps are spent. A child scope keeps every parent route in place and may only tighten it. `approval.ReleaseRouter` reads the routing frozen into the asking release, takes the first matching route, and asks the product's `contract.ApproverResolver` for holders: the first who is a human, not the agent or requester, and holds their own `DECIDE` grant decides, and when nobody at any step is eligible the request opens vacant. The request records its release, requester, rule source, route, approver reference, step, and the resolver's evidence, and a verdict is fenced on the step and approver it was authorized against. A release that binds no routing uses `Fallback` or is refused. `Sweeper` with that router as its `Policy` escalates overdue requests step by step, fills vacancies, then holds or expires; no outcome ever approves. An expired request's parked turn is failed and the request marked settled, retried by later sweeps until it is. `BackupEscalation`, set as `ReleaseRouter.Unrouted`, moves unrouted overdue work to a backup, who needs their own grant. `controlplane.StudioApprovalRouting` is the publish guard that refuses a release one of whose asks no route serves, whose route is unreachable, or that names a role or position the resolver does not know, and Studio's view of the effective routes and their coverage.

`ToolCredentialProvider` is keyed on the principal, not the tenant. `tool_credential_binding` maps `(tenant, principal, tool, purpose)` to a reference into keel's secret or OAuth-connection store — never secret material — and `BoundCredentialProvider` resolves it just in time, after policy, guardrails, egress, and admission. Two agents on one tool version therefore resolve different identities, and the returned `AuthorityRef` records whose authority was exercised while the secret is recorded nowhere.

`domain.DecisionRecord` carries principal, authority, client application, scope, action, resource, release, policy, outcome, obligations, reason, and a reference to redacted evidence. `observability.TableAuditSink` is both sides — `Record` writes, `Decisions` reads exactly one tenant, or with `TenantID` zero only the platform-wide records that name no tenant. Reading across tenants is not expressible. Evidence is not telemetry and never derives from it. A decision is recorded once: `domain.WithDecisionScope` marks the replay-stable position it is made at — the turn, the step, the loop iteration, the tool call — `DecisionKeyFor` derives `audit_event.decision_key` from it, and the sink keeps the first record of a key, so a redelivered turn cannot write a second row. A turn's chain opens with `turn_admitted` at ingress, carries `tool_invoke` for every governed call, and closes with one terminal state; a failed audit write fails the delivery and the terminal replay offers the record again. `observability.VerifyTurnChain` checks a request's records for exactly that, `observability.VerifyTurnControl` checks their hold, takeover, operator action, handback, lapse, release, and finish order and fences against the turn's call outcomes, and `MemoryAuditSink` is the in-process sink with the same semantics. `usage_event` carries the principal and scope that spent it, the person it acted for, the product's `work_ref`, and the model that performed it — settlement writes one row per model in `domain.Usage.Models` and one with no model for any remainder, once per turn and category — so cost is reportable per agent, organizational unit, person, model, and product work item. See [Governance](governance.md).

## Agent types, lifecycle, and delegation

`agent_type` and `agent_type_version` are first-class, publishable templates, and `agent_profile.agent_type_id` references them. `agent_capability_package` is a named bundle of resource values a type version requires, and `controlplane.AgentTypeStore.Instantiate` expands it into scope bindings — narrowing-checked, so an instance can never be born broader than its type. `Conformance` reports instances pinned to an older type version and never upgrades one: the pinned version is the contract that already-approved work was allowed under.

`agent_profile.is_active` is now `state_code` over the `agent_state` catalog with a reason, actor, and timestamp. `Transition` refuses an illegal move, compare-and-swaps on the current state so a concurrent change cannot be lost, and emits a decision record. `agent_version_quarantine` withdraws one version from all traffic while leaving the deployment pointers a team will want back after the incident untouched.

`delegation_grant` bounds who may hand work to whom: action scope, depth, budget, approval, validity. `GrantAuthorizer` verifies the grantor **still holds** what it is passing on, evaluated through the same authorization objects both principal kinds use, so a revoked role stops flowing through an older grant. `principal.Narrow` shrinks every bound at each hop — depth decrements, budget takes the tighter value, scope and currency may not change, and a required approval is sticky.

`dataplane.AgentStepExecutor` is the `agent` graph step: authorize, narrow, refuse cycles, record a `agent_work_item`, then hand off to an injected `contract.AgentInvoker`, so an in-process runtime and an A2A client compose identically while Scout keeps the authority. Scout has no fan-out step: a turn follows one `NextStepID`, and running specialists side by side means enqueuing one turn per specialist through `TurnAgentInvoker` — each under its own principal, budget, lease, and idempotency — and a merge turn once they settle, rather than holding one lease and one reservation across every branch. `knowledge.ReleaseEntitlements` derives retrieval labels from the frozen release instead of trusting the request path, and `scope.Explainer` answers "why is this the value?" and diffs two releases from the provenance kept at publication. See [Organization](organization.md).

## Release safety

Agent rollout and platform rollout solve different problems, and each keeps its own persisted identity per conversation:

- `AgentVersionTrafficManager` routes one tenant's conversations between immutable agent versions. `release.PinnedTrafficManager` is the reference implementation and resolves compliance pin → approved tenant pin → approved pin of the assignment the conversation names → pilot → experiment cohort → deployment canary or stable. A pilot (`TablePilotResolver` as `Pilots`) serves an unquarantined release to named people and to the holders of named positions, which the product's `contract.PositionResolver` reports; it sees only the trusted person a new conversation acts for, and its failure fails resolution rather than falling through. `runtime.PublishedAgentResolver` delegates to it; without one it applies the same stable/canary hash directly. An incompatible pinned request is rejected with `domain.ErrConflict` rather than drifting, and `PinAwareGarbageCollector` never drops a version that is deployed, pinned, piloted, in a cohort, or held by an open conversation.
- `PlatformReleaseRolloutController` advances a platform artifact through the stages `BD` (build), `OR` (offline replay), `SH` (shadow), `IC` (internal canary), `TC` (tenant canary), `RR` (regional ramp), `GD` (global default), and `RT` (retired), with `RB` (rolled back) and `QU` (quarantined) reachable from any live stage. `release.RolloutController` takes a per-release lease, advances only on `RolloutHealthy` past the stage's minimum samples and duration, pauses on `RolloutInconclusive` or evaluator error, rolls back and quarantines immediately on a hard guardrail breach, requires consecutive breached windows plus cooldown for a soft one, and writes every transition under a monotonic generation CAS with an audit record.

Before advancing a platform ring, run a risk-stratified corpus through `AgentContractTestRunner` and evaluate latency, errors, cost, quality, and compatibility. Roll back platform code without changing tenant agent versions.

`RolloutHealthEvaluator.Evaluate` returns a three-state `domain.RolloutHealth`: `H` (healthy) advances, `U` (unhealthy) rolls back, and `I` (inconclusive) — stale telemetry, insufficient samples — pauses promotion without declaring either. Loss of trustworthy metrics is never a promotion signal.

Each platform release also carries a signed `release_bundle`: the model, provider, tokenizer, runtime, decoding defaults, prompt, embedding and reranker with index generation, tools, safety policy, migration set, residency policy, provenance, compatibility constraints, and rollback target it certifies. Nothing routes on the bundle — it is the manifest that makes "roll back to the previous release" name what it restores. Put that identity in `domain.ComponentVersions.Release` on every observation, usage event, and audit record, beside `Agent`: a regression that cannot be attributed to a release cannot be rolled back with confidence.

Rollback changes only new assignments. Live conversations keep the release they were created on until `SessionDrainPolicy.Window` elapses; a quarantined release migrates them at the next turn and, with `CancelOnCriticalSafety`, cancels the running turn through `TurnCanceller` with an explicit partial status. Tokens are never spliced across releases mid-stream. [Rollout](rollout.md) covers the state machine, pin precedence, and drain semantics in full.

## Quality evaluation and rollout gates

`service/evaluation` produces the evidence a rollout gate needs. An `EvaluationManifest` is content-addressed over the candidate and baseline agent, model, prompt, knowledge, index, tool, guardrail, decoding settings, dataset revision, evaluator versions, and safety policy, so a decision can always be reproduced. `Runner` replays both arms on identical golden examples — preserving the baseline's retrieval when both pin the same index, and compiling each turn's working set through `WorkingSets` when composed — through `ReleaseCaseExecutor`, which runs each arm's published release with every tool call answered by a `ToolSandbox`, scores them with heuristics and a strict blinded pairwise judge charged to `Runner.Principal`, marks low-confidence, disagreeing, or high-risk pairs for human review in their results, and stops early once `PairedScorer` reports the primary effect decided. Golden sets are scoped: hidden gate examples are unreadable from the dev scope, so prompt authors cannot tune against them.

`GateIssuer` signs an expiring `GateDecision` through a pluggable `GateSigner`, and `GateHealthEvaluator` implements `RolloutHealthEvaluator` over it: a missing, expired, or tampered decision, stale telemetry, or too few online samples all return `RolloutInconclusive`, never healthy. Evaluation runs in its own keel Worker, never on the serving path; production sampling is policy-bounded per tenant and payloads are sealed with keel crypto into object storage. Retrieval is evaluated separately by `RetrievalScorer` — recall@K, MRR, nDCG, citation precision, abstention quality, ingestion and tombstone lag — and any match outside the golden principal's entitlements is a critical failure. See [Evaluation](evaluation.md).

Studio authors evaluate their own agents on the same golden sets. `evaluation.GoldenCaseStore` keeps the editable cases of the set an agent owns behind a revision and freezes them into an immutable `golden_set_version`; `evaluation.StudioEvaluation` queues a run of one frozen version against a release, or against the draft frozen exactly as a publish would (`StudioService.FreezeDraft`) and pinned by its digest without persisting it. `AgentEvaluationWorker` executes queued runs with the product's heuristic evaluators, settling cost in `agent_evaluation_currency`, and authors see only dev cases and results: gate cases and results are counted, never shown.

Every evaluation path applies the subject's frozen `limits` setting, which only narrows the evaluator's own ceilings. `ReleaseCaseExecutor` reads the release's limits through `ReleaseLimits` before it opens a sandbox: `max_tool_calls` and the step deadline reach the loop as `StepInput.Limits`, `max_steps` lowers the step ceiling, and `max_duration_seconds` bounds the whole graph walk; running out of them is a scored failure with its spent usage settled, while the caller's own cancellation is returned, never scored. A draft run pins its frozen settings beside the frozen definition, checked against its settings digest at enqueue, load, and run, and `runtime.BaseDraftTester` bounds the model call by `max_duration_seconds`, charging a stopped call for what it used (`runtime.DraftLimitError`). Studio test applies the same frozen limits, and an execution limit answers 422.

`evaluation.GatewayRubricJudge` (`NewGatewayRubricJudge`, set as `AgentEvaluationWorker.Judge`) grades each executed example that names a rubric after the heuristic evaluators. It sends the input, expected behavior, rubric, and answer as data under fixed instructions to the pinned judge model through the governed gateway, as the run's requester, and requires a strict JSON-schema verdict on the configured integer scale; malformed output is `ErrInvalidModelOutput`, never a pass. It records `rubric_score` (normalized) and `rubric_pass` under an evaluator version covering the model and the digest of its instructions and schema, and omits the model's rationale for gate examples. Judge spend is recorded apart from the subject's (`EvaluatorUsage`, `evaluator_cost`) and counts toward the run's totals and cost ceiling; spend that cannot be priced in the run's currency, or a scoring failure, fails the run.

A case may script follow-up turns and sandboxed tool responses; a freeze stores the canonical script in object storage beside the example, a release or draft (`evaluation.DraftCaseExecutor`, as `AgentEvaluationWorker.DraftReplays`) replays it turn by turn as one conversation under the subject's per-turn limits and budget, and every executed case's trajectory is stored through `Outputs`, optionally scored by `AgentEvaluationWorker.Trajectory`, and readable in Studio through `evaluation/trajectory`. See [Evaluation](evaluation.md#agent-golden-sets).

```go
runner := &evaluation.Runner{
    Executor:   caseExecutor,
    Heuristics: []contract.HeuristicEvaluator{schemaHeuristic, citationHeuristic},
    Judge:      &evaluation.GatewayJudge{Gateway: gateway, Selection: judgeRoute, PromptVersion: "judge-v3", Seed: seed, Pricer: catalog},
    Principal:  evaluationService, // the principal the judge's spend is charged to
    Scorer:     &evaluation.PairedScorer{Seed: seed, Resamples: 1000, Policy: promotionPolicy},
    Scope:      domain.GoldenScopeGate,
    Concurrency: 4, EarlyStopBatch: 25,
}
summary, err := runner.Run(ctx, manifest, examples)
```

Studio's `compare` feature runs two subjects — the draft, optionally on another text model, a release, or a recorded human baseline — on one frozen set version as a single run with two subjects; the worker's `PairJudge` decides each example, both arms' and the judge's spend count against the run's ceiling, and the comparison page shows both stored answers and what the draft changes against a compared release. The `evaluation_gate` setting holds publication to the newest completed evaluations of the candidate digest, decided and overridden through `controlplane.StudioEvaluationGate`. `evaluation.ReviewQueueStore` is the durable production review queue: `ReviewIntake` feeds it sampled completed turns and low-rated ones, and Studio's `review` feature grades them and promotes them into the golden set. See [Evaluation](evaluation.md#comparisons).

## Testing strategy

| Layer | Required coverage |
|---|---|
| Domain and services | Pure unit tests without HTTP scaffolding |
| Persistence | Named-query argument order, transaction rollback, tenant scoping, FK behavior |
| Handlers | Authentication, request decoding, one service call, sentinel error mapping |
| Workers | Claim/reclaim, lease loss, retry, idempotency, crash after each durable boundary |
| MCP | Manifest parity, schemas, annotations, caller derivation, scope and quota enforcement, envelopes, provenance, prompt purity |
| Schema | Parse and generate both PostgreSQL and MySQL DDL |
| Runtime | Duplicate delivery, stale cache, provider timeout, partial stream, reconnect |
| Scale | Queue fairness, tenant isolation, first-approved-response latency, cost ceilings |
| Lifecycle | Blocks until cancellation, early worker failure, empty input, invalid worker count, idempotent `Close`, no leaked goroutines |
| Conformance | Vendor queue, reply, and idempotency adapters pass the `dataplanetest` suites Scout's own references pass |

Use fakes for Scout contracts and keel ports. Test service logic directly; an HTTP test should not be the only proof of a business rule.

## Recommended implementation order

1. Pin Scout and keel versions and generate both schema dialects.
2. Implement Studio draft reads, prompt resolution, compilation, and publication.
3. Add Agent Studio handlers through keel `HttpBackend`.
4. Implement tenant policy, graph persistence, and deployment resolution.
5. Implement durable turn records, idempotency, and session coordination.
6. Add a queue-backed runtime worker with one deterministic step kind.
7. Add model routing with `PolicyRouter` and one provider adapter.
8. Add guarded reply streaming and reconnect behavior.
9. Add tool governance and one transport adapter.
10. Add knowledge ingestion and retrieval if the product needs it.
11. Add MCP providers backed by the same services.
12. Add compatibility runs, rollout rings, load tests, and failure injection.

This order proves durable execution before expanding provider breadth.

## Contribution checklist

- The change adds only shared agent-domain contracts, DTOs, reusable services, schema, or documentation.
- No keel infrastructure primitive is duplicated.
- Time comes from an injected `Now func() time.Time`, and anything owning goroutines or timers has an idempotent `Close` and a documented owner for calling it.
- Every new limit is a validated constructor input and appears in `doc/configuration.md`.
- Public interfaces use provider-neutral domain types.
- Comments are one concise line per exported type or method.
- Tenant identity is present at every storage and provider boundary.
- Money uses minor units and an explicit currency.
- New surrogate tables declare explicit sequences and foreign keys.
- Schema generation succeeds for PostgreSQL and MySQL.
- Handlers remain HTTP-only and workers delegate business logic to services.
- New provider implementations stay downstream and include interface assertions.
- `README.md` remains a concise entry point; detailed current-state documentation stays under `doc/`.

## License

Copyright 2026 Mustafa Karli and Scout contributors.

Licensed under the Apache License, Version 2.0. See [LICENSE](../LICENSE).
