# Scout database reference

Scout requires keel `tenant_management`, which declares direct dependencies on keel `core` and `geo`. Install the groups from the same pinned `github.com/nauticana/keel` module in dependency order: `core`, `geo`, `tenant_management`, then Scout. Keel supplies `business_partner`, users and sessions, authorization, consent, metadata-driven REST, and `table_sequence_usage`. `agent_tenant` is a one-to-one child of `business_partner`, and Studio actor fields reference `user_account`; Scout does not copy either YAML definition.

The diagrams below show Scout-owned tables. A keel-owned table appears only as a bare stub when a Scout relation points at it — `business_partner` and `user_account` — because it is a dependency rather than part of the agent domain. Generate both layers together as documented in the [engineering reference](engineering-reference.md#generate-dialect-specific-ddl).

The YAML files under `schema/` are authoritative. This document explains ownership and relationships; it is not another schema source.

## Module dependency graph

Scout's schema is twenty-one selectable modules declared in `schema/dependency.yml`. A downstream generates only the modules its product uses; selecting a module means selecting every module it points to, transitively.

- Every node is a schema module, labeled with the number of tables it owns.
- An arrow points from a module to a module it depends on because at least one foreign key crosses that boundary.
- Only direct dependencies are drawn. An edge already implied by a longer path is omitted — `release` also holds foreign keys into `agent`, `catalog`, and `tenancy`, but reaches all three through `runtime`, so drawing them again would say nothing new. Likewise `evaluation` keys into `model` (a comparison arm's text model) and `runtime` (a reviewed turn) but reaches both through `knowledge` and `release`. `schema/dependency.yml` keeps the complete list.
- `agent` is the waist of the platform: `catalog`, `tenancy`, `prompt`, and `model` sit under it, and every product-facing module above reaches them through it. Its only direct key into `prompt` is a draft comment anchored to a prompt section.
- `agent_authorization` and `configuration` carry the principal and configuration-inheritance primitives; both sit directly on `agent` because they key on `agent_profile` and `agent_version`.
- `skill` holds versioned procedures an agent loads on demand, and the platform catalog tenants copy them from. It sits on `tool` because a skill lists the tools its procedure uses. A skill version also names the golden set version that gates it, as plain columns: the reference is optional, so it is verified by the application, not by a foreign key.
- `approval` holds the durable human-in-the-loop record of a turn; `mcp_confirmation` holds an MCP tool call a person confirms, linked to keel's maker-checker `approval_request` when one decides it, and to the runtime tool call that waits on it, so it sits on `runtime`. `runtime` sits on `tool` because a call's outcome record names the tool version it called. `configuration` also owns `audit_event`, because every decision record is attributable to a scope and the runtime, the tool gateway, and guardrails all write one without the rollout schema.

```mermaid
%%{init: {"flowchart": {"curve": "linear", "nodeSpacing": 30, "rankSpacing": 55, "diagramPadding": 12}, "themeVariables": {"fontSize": "12px"}}}%%
flowchart BT

    agent --> prompt
    tenancy --> catalog
    tenant_management --> core

    tenancy --> tenant_management
    keel_approval --> tenant_management

    model --> tenancy
    memory --> tenancy

    agent --> model
    knowledge --> agent
    execution_graph_module --> agent
    configuration_module --> agent
    agent_authorization_module --> agent
    approval --> agent_authorization_module
    tool --> agent_authorization_module
    tool --> agent

    runtime --> tool
    runtime --> configuration_module
    runtime --> execution_graph_module
    knowledge_vector --> knowledge
    approval --> configuration_module
    skill --> tool
    release --> runtime
    mcp_confirmation --> runtime
    mcp_confirmation --> keel_approval
    evaluation --> knowledge
    evaluation --> release
    evaluation --> skill
    enterprise_configuration --> configuration_module
    enterprise_configuration --> charter_organization
    enterprise_agent --> agent
    enterprise_agent --> charter_authority
    enterprise_release --> release
    enterprise_release --> charter_organization
    charter_authority --> charter_organization

    core["keel core"]
    tenant_management["keel tenant_management"]
    keel_approval["keel approval"]
    charter_organization["charter organization"]
    charter_authority["charter authority"]
    catalog["Catalog<br/>14 tables"]
    tenancy["Tenancy<br/>4 tables"]
    prompt["Prompt<br/>2 tables"]
    model["Model<br/>6 tables"]
    agent["Agent<br/>27 tables"]
    tool["Tool<br/>5 tables"]
    execution_graph_module["Execution Graph<br/>4 tables"]
    knowledge["Knowledge<br/>9 tables"]
    knowledge_vector["Knowledge Vector<br/>1 table"]
    runtime["Runtime<br/>19 tables"]
    release["Release<br/>16 tables"]
    evaluation["Evaluation<br/>21 tables"]
    agent_authorization_module["Agent Authorization<br/>2 tables"]
    configuration_module["Configuration<br/>8 tables"]
    approval["Approval<br/>2 tables"]
    skill["Skill<br/>17 tables"]
    memory["Memory<br/>2 tables"]
    mcp_confirmation["MCP Confirmation<br/>2 tables"]
    enterprise_configuration["Enterprise Configuration<br/>1 table"]
    enterprise_agent["Enterprise Agent<br/>1 table"]
    enterprise_release["Enterprise Release<br/>1 table"]
```

Every module that ships reference data also writes seed rows into keel `core` tables — constants, REST metadata, authorization objects, and configuration flags — which is an application-level dependency rather than a foreign key, so it is not drawn.

Selecting modules is how a deployment stays small: Agent Studio authoring and publication needs `catalog`, `tenancy`, `prompt`, `model`, `agent`, and `configuration` — 61 Scout tables — while the full platform is 161, or 164 with the three `enterprise_*` modules. Those hold Scout's foreign keys into Charter's stored documents, so each needs Charter's schema modules in the same database: `enterprise_configuration` and `enterprise_release` need Charter's `charter_organization`, `enterprise_agent` its `charter_authority`, each with the Charter modules it depends on. The [engineering reference](engineering-reference.md#generate-dialect-specific-ddl) lists the common combinations and the exact generator invocation.

`knowledge_vector` is separable for a second reason: it is the only module whose table uses PostgreSQL `VECTOR` and `TSVECTOR`. A MySQL deployment, or one running retrieval on an external vector store behind `contract.KnowledgeVectorIndex`, simply omits the module; whole reads and ingestion without an embedder need only `knowledge`.

## Module contents

The same modules with their tables and the foreign keys inside each one, again with transitively implied edges omitted. Columns are left out here; the ER diagrams further down carry columns and relationship names, and are organized by concept rather than by module.

```mermaid
%%{init: {"flowchart": {"curve": "linear", "nodeSpacing": 30, "rankSpacing": 55, "diagramPadding": 12}, "themeVariables": {"fontSize": "12px"}}}%%
flowchart RL
    subgraph catalog["Catalog"]
        direction BT
        priority_class["priority_class"]
        turn_status["turn_status"]
        idempotency_status["idempotency_status"]
        reservation_status["reservation_status"]
        rollout_status["rollout_status"]
        usage_category["usage_category"]
        config_scope_kind["config_scope_kind"]
        config_resource_kind["config_resource_kind"]
        audit_decision_outcome["audit_decision_outcome"]
        approval_status["approval_status"]
        approval_risk_tier["approval_risk_tier"]
        agent_state["agent_state"]
        mcp_confirmation_status["mcp_confirmation_status"]
        release_activation_state["release_activation_state"]
    end

    subgraph tenancy["Tenancy"]
        direction BT
        agent_tenant["agent_tenant"]
        tenant_runtime_policy["tenant_runtime_policy"]
        tenant_current_policy["tenant_current_policy"]
        tenant_quota["tenant_quota"]
    end
    tenant_runtime_policy --> agent_tenant
    tenant_current_policy --> tenant_runtime_policy
    tenant_quota --> agent_tenant

    subgraph prompt["Prompt"]
        direction BT
        prompt_section["prompt_section"]
        prompt_baseline["prompt_baseline"]
    end
    prompt_baseline --> prompt_section

    subgraph model["Model"]
        direction BT
        model_provider["model_provider"]
        model_definition["model_definition"]
        model_capability["model_capability"]
        model_route["model_route"]
        model_price["model_price"]
        tenant_model_access["tenant_model_access"]
    end
    tenant_model_access --> model_definition
    model_definition --> model_provider
    model_price --> model_definition
    model_capability --> model_definition
    model_route --> model_definition

    subgraph agent["Agent"]
        direction BT
        agent_type["agent_type"]
        agent_type_version["agent_type_version"]
        agent_capability_package["agent_capability_package"]
        agent_type_capability["agent_type_capability"]
        agent_version_quarantine["agent_version_quarantine"]
        agent_profile["agent_profile"]
        guardrail_config["guardrail_config"]
        agent_draft["agent_draft"]
        agent_alias["agent_alias"]
        agent_studio_event["agent_studio_event"]
        agent_create_request["agent_create_request"]
        agent_template_catalog["agent_template_catalog"]
        agent_template_catalog_version["agent_template_catalog_version"]
        agent_template["agent_template"]
        agent_template_version["agent_template_version"]
        agent_template_publication["agent_template_publication"]
        agent_draft_origin["agent_draft_origin"]
        agent_version["agent_version"]
        agent_deployment["agent_deployment"]
        safety_event["safety_event"]
        agent_governance["agent_governance"]
        agent_draft_guardrail["agent_draft_guardrail"]
        agent_draft_comment["agent_draft_comment"]
        agent_publish_review["agent_publish_review"]
        agent_release_activation["agent_release_activation"]
        agent_alert["agent_alert"]
        agent_health_state["agent_health_state"]
    end
    agent_type_version --> agent_type
    agent_type_capability --> agent_type_version
    agent_type_capability --> agent_capability_package
    agent_profile --> agent_type
    agent_version_quarantine --> agent_version
    agent_version --> guardrail_config
    agent_studio_event --> agent_profile
    agent_create_request --> agent_profile
    agent_alias --> agent_profile
    agent_draft --> agent_profile
    agent_deployment --> agent_version
    guardrail_config --> agent_profile
    safety_event --> agent_profile
    agent_governance --> agent_draft
    agent_draft_guardrail --> agent_draft
    agent_draft_comment --> agent_draft
    agent_draft_comment --> prompt_section
    agent_publish_review --> agent_version
    agent_release_activation --> agent_version
    agent_alert --> agent_profile
    agent_health_state --> agent_profile
    agent_template --> agent_type
    agent_template_version --> agent_template
    agent_template_version --> agent_type_version
    agent_template_version --> agent_profile
    agent_template_publication --> agent_template
    agent_template_catalog_version --> agent_template_catalog
    agent_draft_origin --> agent_draft
    agent_draft_origin --> agent_template_version
    agent_draft_origin --> agent_template_catalog_version

    subgraph agent_authorization_module["Agent Authorization"]
        direction BT
        agent_permission["agent_permission"]
        delegation_grant["delegation_grant"]
    end
    agent_permission --> agent_profile
    delegation_grant --> agent_profile

    subgraph configuration_module["Configuration"]
        direction BT
        config_scope["config_scope"]
        config_scope_binding["config_scope_binding"]
        effective_agent_release["effective_agent_release"]
        audit_event["audit_event"]
        platform_restriction_layer["platform_restriction_layer"]
        platform_current_restriction["platform_current_restriction"]
        tenant_restriction_layer["tenant_restriction_layer"]
        tenant_current_restriction["tenant_current_restriction"]
    end
    config_scope_binding --> config_scope
    effective_agent_release --> config_scope
    effective_agent_release --> agent_version
    audit_event --> config_scope
    platform_current_restriction --> platform_restriction_layer
    tenant_current_restriction --> tenant_restriction_layer

    subgraph approval["Approval"]
        direction BT
        turn_approval_request["turn_approval_request"]
        turn_approval_decision["turn_approval_decision"]
    end
    turn_approval_request --> effective_agent_release
    turn_approval_decision --> turn_approval_request
    turn_approval_decision --> delegation_grant

    subgraph tool["Tool"]
        direction BT
        tool_profile["tool_profile"]
        tool_version["tool_version"]
        tool_egress_rule["tool_egress_rule"]
        agent_tool_binding["agent_tool_binding"]
        tool_credential_binding["tool_credential_binding"]
    end
    tool_credential_binding --> tool_profile
    tool_credential_binding --> delegation_grant
    tool_version --> tool_profile
    agent_tool_binding --> tool_version
    tool_egress_rule --> tool_version

    subgraph execution_graph_module["Execution Graph"]
        direction BT
        execution_graph["execution_graph"]
        execution_step["execution_step"]
        execution_graph_entry["execution_graph_entry"]
        execution_transition["execution_transition"]
    end
    execution_graph_entry --> execution_step
    execution_step --> execution_graph
    execution_transition --> execution_step

    subgraph knowledge["Knowledge"]
        direction BT
        knowledge_base["knowledge_base"]
        knowledge_base_version["knowledge_base_version"]
        knowledge_document["knowledge_document"]
        knowledge_chunk["knowledge_chunk"]
        agent_knowledge_binding["agent_knowledge_binding"]
        agent_knowledge_document["agent_knowledge_document"]
        knowledge_document_manifest["knowledge_document_manifest"]
        knowledge_base_alias["knowledge_base_alias"]
        knowledge_source_event["knowledge_source_event"]
    end
    knowledge_base_version --> knowledge_base
    knowledge_document --> knowledge_base_version
    knowledge_source_event --> knowledge_base
    knowledge_base_alias --> knowledge_base_version
    knowledge_document_manifest --> knowledge_document
    knowledge_chunk --> knowledge_document
    agent_knowledge_binding --> knowledge_base_version
    agent_knowledge_document --> agent_knowledge_binding

    subgraph knowledge_vector["Knowledge Vector"]
        direction BT
        knowledge_chunk_vector["knowledge_chunk_vector"]
    end

    subgraph runtime["Runtime"]
        direction BT
        agent_conversation["agent_conversation"]
        conversation_turn["conversation_turn"]
        conversation_turn_detail["conversation_turn_detail"]
        step_checkpoint["step_checkpoint"]
        session_snapshot["session_snapshot"]
        step_idempotency["step_idempotency"]
        step_loop_entry["step_loop_entry"]
        turn_call_outcome["turn_call_outcome"]
        turn_call_attestation["turn_call_attestation"]
        turn_operator_entry["turn_operator_entry"]
        turn_working_set_item["turn_working_set_item"]
        turn_queue["turn_queue"]
        turn_dead_letter["turn_dead_letter"]
        budget_reservation["budget_reservation"]
        usage_event["usage_event"]
        turn_feedback["turn_feedback"]
        agent_run["agent_run"]
        agent_ops_event["agent_ops_event"]
        agent_work_item["agent_work_item"]
    end
    session_snapshot --> step_checkpoint
    turn_dead_letter --> turn_queue
    turn_queue --> conversation_turn
    conversation_turn_detail --> budget_reservation
    conversation_turn --> agent_conversation
    step_checkpoint --> conversation_turn
    usage_event --> conversation_turn
    usage_event --> config_scope
    usage_event --> model_definition
    turn_feedback --> conversation_turn
    agent_work_item --> delegation_grant
    agent_work_item --> agent_work_item
    agent_work_item --> conversation_turn
    step_idempotency --> conversation_turn
    step_loop_entry --> step_idempotency
    turn_call_outcome --> conversation_turn
    turn_call_outcome --> step_idempotency
    turn_call_outcome --> tool_version
    turn_call_attestation --> turn_call_outcome
    turn_operator_entry --> conversation_turn
    turn_operator_entry --> step_idempotency
    turn_working_set_item --> conversation_turn
    budget_reservation --> conversation_turn

    subgraph release["Release"]
        direction RL
        rollout_stage["rollout_stage"]
        platform_release["platform_release"]
        release_bundle["release_bundle"]
        tenant_ring["tenant_ring"]
        tenant_ring_member["tenant_ring_member"]
        contract_test_case["contract_test_case"]
        contract_test_run["contract_test_run"]
        contract_test_result["contract_test_result"]
        platform_rollout["platform_rollout"]
        platform_rollout_state["platform_rollout_state"]
        platform_rollout_transition["platform_rollout_transition"]
        platform_rollout_bypass["platform_rollout_bypass"]
        agent_version_pin["agent_version_pin"]
        experiment_cohort["experiment_cohort"]
        agent_pilot_member["agent_pilot_member"]
        conversation_release["conversation_release"]
    end
    contract_test_run --> platform_release
    conversation_release --> platform_release
    tenant_ring_member --> tenant_ring
    platform_rollout_transition --> platform_rollout_state
    platform_rollout --> platform_release
    platform_rollout --> tenant_ring
    platform_rollout_state --> platform_release
    platform_rollout_state --> rollout_stage
    platform_rollout_state --> tenant_ring
    platform_rollout_bypass --> platform_rollout_state
    contract_test_result --> contract_test_case
    contract_test_result --> contract_test_run
    release_bundle --> platform_release

    subgraph evaluation["Evaluation"]
        direction BT
        golden_set["golden_set"]
        human_review_item["human_review_item"]
        golden_set_version["golden_set_version"]
        golden_case["golden_case"]
        agent_golden_set["agent_golden_set"]
        golden_example["golden_example"]
        golden_query["golden_query"]
        evaluation_baseline["evaluation_baseline"]
        evaluation_baseline_output["evaluation_baseline_output"]
        evaluation_manifest["evaluation_manifest"]
        evaluation_run["evaluation_run"]
        evaluation_run_subject["evaluation_run_subject"]
        evaluation_result["evaluation_result"]
        gate_decision["gate_decision"]
        evaluation_sample["evaluation_sample"]
        agent_gate_decision["agent_gate_decision"]
        agent_gate_decision_run["agent_gate_decision_run"]
        evaluation_comparison["evaluation_comparison"]
        golden_case_turn["golden_case_turn"]
        golden_case_tool["golden_case_tool"]
        golden_case_evidence["golden_case_evidence"]
    end
    human_review_item --> golden_set
    golden_set_version --> golden_set
    golden_case --> human_review_item
    agent_golden_set --> golden_set
    golden_example --> golden_set_version
    golden_query --> golden_set_version
    evaluation_baseline --> golden_set_version
    evaluation_baseline_output --> evaluation_baseline
    evaluation_baseline_output --> golden_example
    evaluation_manifest --> golden_set_version
    evaluation_run --> evaluation_manifest
    evaluation_run_subject --> evaluation_run
    evaluation_run_subject --> evaluation_baseline
    evaluation_result --> evaluation_run
    evaluation_result --> golden_example
    gate_decision --> evaluation_manifest
    agent_gate_decision --> golden_set_version
    agent_gate_decision_run --> agent_gate_decision
    agent_gate_decision_run --> evaluation_run
    evaluation_comparison --> evaluation_run
    evaluation_comparison --> golden_example
    golden_case_turn --> golden_case
    golden_case_tool --> golden_case
    golden_case_evidence --> golden_case

    subgraph skill["Skill"]
        direction BT
        skill_catalog_profile["skill_catalog_profile"]
        skill_catalog_version["skill_catalog_version"]
        skill_catalog_origin["skill_catalog_origin"]
        skill_catalog_tool["skill_catalog_tool"]
        skill_catalog_example["skill_catalog_example"]
        skill_catalog_requirement["skill_catalog_requirement"]
        skill_profile["skill_profile"]
        skill_version["skill_version"]
        skill_tool["skill_tool"]
        skill_example["skill_example"]
        skill_requirement["skill_requirement"]
        skill_file["skill_file"]
        skill_source["skill_source"]
        skill_source_version["skill_source_version"]
        skill_import_review["skill_import_review"]
        agent_skill_binding["agent_skill_binding"]
        skill_load["skill_load"]
    end
    skill_catalog_version --> skill_catalog_profile
    skill_catalog_origin --> skill_catalog_version
    skill_catalog_tool --> skill_catalog_version
    skill_catalog_example --> skill_catalog_version
    skill_catalog_requirement --> skill_catalog_version
    skill_version --> skill_profile
    skill_version --> skill_catalog_version
    skill_tool --> skill_version
    skill_tool --> tool_profile
    skill_example --> skill_version
    skill_requirement --> skill_version
    agent_skill_binding --> skill_version
    skill_load --> agent_skill_binding
    skill_file --> skill_version
    skill_source_version --> skill_source
    skill_source_version --> skill_version

    subgraph mcp_confirmation_module["MCP Confirmation"]
        direction BT
        mcp_confirmation["mcp_confirmation"]
        turn_call_confirmation["turn_call_confirmation"]
    end
    mcp_confirmation --> agent_tenant
    turn_call_confirmation --> mcp_confirmation
    turn_call_confirmation --> turn_call_outcome

    subgraph memory_module["Memory"]
        direction BT
        memory_section["memory_section"]
        agent_memory["agent_memory"]
    end
    agent_memory --> memory_section
    agent_memory --> agent_tenant

    subgraph enterprise_modules["Enterprise Configuration, Agent, and Release"]
        direction BT
        config_scope_unit["config_scope_unit"]
        agent_publish_review_exception["agent_publish_review_exception"]
        agent_version_pin_assignment["agent_version_pin_assignment"]
    end
    config_scope_unit --> config_scope
    agent_publish_review_exception --> agent_publish_review
    agent_version_pin_assignment --> agent_version_pin
```

## Storage boundaries

| State | Authoritative location |
|---|---|
| Tenants, policies, immutable definitions, graph metadata, usage, rollout, audit indexes | Relational database |
| Large definitions, turn content, checkpoints, and audit payloads | Object storage by URI and digest |
| Hot session and graph entries | Cache backed by durable relational/object state |
| Turn dispatch and reply frames | Durable queue and short-lived reply broker |
| Embedding vectors | Tenant-partitioned vector index |
| Compiled effective configuration | `effective_agent_release`, frozen at publication |
| Governed decisions and their evidence | `audit_event` typed columns; redacted payloads in object storage |
| Pending human decisions | `turn_approval_request` / `turn_approval_decision` |
| Provider credentials | keel secret provider |

All relational identifiers are lowercase. Tenant-owned relations carry `partner_id` in every foreign key toward `agent_tenant`, so keel's generic CRUD treats each as partner-specific and pins it to the caller's partner at any depth; `agent_ops_event` reaches `business_partner` directly. Go types keep the name `TenantID` for the same value. Portable structured payloads use canonical JSON stored as `TEXT`; runtime result cards deliberately use PostgreSQL `JSONB` because the durable ledger already relies on PostgreSQL transaction and locking primitives.

`execution_step.step_kind_code`, `tenant_runtime_policy.capacity_class_code`, and Studio prompt language columns use keel constant domains through `constant_lookup`; none is a foreign key or a Scout-owned table. Closed code lists that Scout's code switches on, such as `config_scope_binding.merge_mode_code`, `turn_approval_request.output_class_code`, and `mcp_confirmation.channel_code`, are keel constants too, seeded by the owning module and enforced by a check; a catalog table remains where a code carries attributes or products add codes, as `usage_category` does. A closed code list uses 1- or 2-character codes whose captions come from `constant_value`; language codes and the words inside authored JSON, such as guardrail rules and approval routing, keep their full values. Every column a `constant_lookup` row names has its own check `column IN (...)` listing exactly its domain's codes (a nullable column needs no `IS NULL` branch), which keel's seed validation enforces in `schemagen -seed` and in the repository tests. The execution kinds are `M` (model), `T` (tool), `K` (knowledge), `A` (agent), `W` (wait), and `L` (tool loop); the capacity classes are `S` (shared) and `D` (dedicated).

## REST relationship names

Keel uses each foreign-key constraint name as the generated parent-side relation field, and `rest_api_child.constraint_name` selects that exact relation. These names are therefore API contracts. An owning relationship uses the plural child collection; a second path to another parent adds a role that explains the collection from that parent's perspective.

| Parent | Foreign key / relation field | Child objects |
|---|---|---|
| `business_partner` | `agent_tenants` | `agent_tenant[]` |
| `agent_tenant` | `agent_profiles` | `agent_profile[]` |
| `agent_profile` | `agent_versions` | `agent_version[]` |
| `agent_profile` | `agent_studio_events` | `agent_studio_event[]` |
| `agent_profile` | `agent_publish_reviews` | `agent_publish_review[]` |
| `agent_draft` | `agent_draft_comments` | `agent_draft_comment[]` |
| `agent_draft` | `agent_draft_origins` | `agent_draft_origin[]` |
| `agent_version` | `stable_agent_deployments` | `agent_deployment[]` |
| `agent_version` | `canary_agent_deployments` | `agent_deployment[]` |
| `agent_version` | `agent_release_activations` | `agent_release_activation[]` |
| `agent_version` | `restore_version_publish_reviews` | `agent_publish_review[]` |
| `execution_step` | `outgoing_execution_transitions` | `execution_transition[]` |
| `execution_step` | `incoming_execution_transitions` | `execution_transition[]` |
| `config_scope` | `child_config_scopes` | `config_scope[]` |
| `config_scope` | `config_scope_bindings` | `config_scope_binding[]` |
| `config_scope` | `unit_config_scopes` | `config_scope_unit[]` |
| `organization_unit` | `organization_unit_config_scopes` | `config_scope_unit` |
| `agent_publish_review` | `publish_review_exceptions` | `agent_publish_review_exception` |
| `sod_exception` | `sod_exception_publish_reviews` | `agent_publish_review_exception[]` |
| `agent_version_pin` | `version_pin_assignments` | `agent_version_pin_assignment` |
| `organization_assignment` | `assignment_version_pins` | `agent_version_pin_assignment[]` |
| `agent_type` | `agent_type_versions` | `agent_type_version[]` |
| `agent_type` | `typed_agent_profiles` | `agent_profile[]` |
| `agent_type` | `agent_templates` | `agent_template[]` |
| `agent_template` | `agent_template_versions` | `agent_template_version[]` |
| `agent_template` | `agent_template_publications` | `agent_template_publication[]` |
| `agent_template_catalog` | `agent_template_catalog_versions` | `agent_template_catalog_version[]` |
| `agent_version` | `agent_version_quarantines` | `agent_version_quarantine[]` |
| `delegation_grant` | `grant_work_items` | `agent_work_item[]` |
| `agent_work_item` | `child_work_items` | `agent_work_item[]` |
| `conversation_turn` | `turn_delegated_work_items` | `agent_work_item[]` |
| `agent_profile` | `agent_permissions` | `agent_permission[]` |
| `authorization_role` | `permitted_agents` | `agent_permission[]` |
| `effective_agent_release` | `released_turn_approval_requests` | `turn_approval_request[]` |
| `turn_approval_request` | `turn_approval_decisions` | `turn_approval_decision[]` |
| `tool_profile` | `tool_credential_bindings` | `tool_credential_binding[]` |
| `skill_version` | `skill_version_tools` | `skill_tool[]` |
| `skill_version` | `skill_version_examples` | `skill_example[]` |
| `skill_version` | `skill_version_requirements` | `skill_requirement[]` |
| `skill_catalog_version` | `skill_catalog_derivations` | `skill_version[]` |
| `skill_catalog_version` | `skill_catalog_version_requirements` | `skill_catalog_requirement[]` |
| `skill_catalog_version` | `skill_catalog_version_origins` | `skill_catalog_origin[]` |

The YAML foreign-key definitions are the complete relationship-name registry. The `agent`, `model`, `prompt`, and `runtime` seeds register lookups for their principal relations in `foreign_key_lookup` — `agent_profiles`, `agent_drafts`, `agent_aliases`, `agent_versions`, `agent_deployments`, `agent_release_activations`, `agent_studio_events`, `agent_publish_reviews`, `agent_draft_comments`, `model_definitions`, `model_capabilities`, `model_routes`, `model_prices`, `prompt_baselines`, `agent_run_versions`, and `tenant_agent_ops_events`. The `agent`, `approval`, and `configuration` seeds also caption catalog codes as dropdowns over the catalog's `description`: `state_release_activations`, `status_turn_approval_requests`, `status_turn_approval_decisions`, and `outcome_audit_events`. Every `foreign_key_lookup` or `rest_api_child` seed references those names verbatim, which `schema_lookups_test.go` enforces with the display column. Renaming one is an API compatibility change even when its columns do not change.

Every `BIGINT` minor-units column is money: the owning module's seed names its currency in `column_display_attribute.currency_path`, which keel serves as `TableColumn.CurrencyPath` and the client formats with the `currency` catalog's exponent. Each Scout money column keeps its currency in a sibling column (`currency_code`, or `cost_currency_code` on `tenant_runtime_policy` and `staged_currency_code` on `conversation_turn_detail`), so every path is that column's name; `agent_authorization` has a seed for `delegation_grant.budget_minor_units` alone. keel's seed validation requires a role that reads a money table to read `currency` too, which is why `AGENT_ADMIN` and `AGENT_OPER` hold `TABLE SELECT` on `currency` beside `model_price`.

## Change log

keel's change log records the changes of tables whose `table_setting.log_changes` is set, through whichever `TableLogger` the repository composes; the `table_change_log` table is keel's default. The module seeds set it for the Scout tables that change in place and decide authority, egress, cost, or safety:

| Tables | Module | Governs | Written by |
|---|---|---|---|
| `agent_permission` | `agent_authorization` | Agent authority | Generic REST only |
| `delegation_grant` | `agent_authorization` | Delegation | `principal.TableGrants` put and revoke |
| `tool_credential_binding` | `tool` | Tool credentials | Generic REST only |
| `tool_egress_rule` | `tool` | Hosts a tool may reach | `toolgateway.TableEgressPolicy.Allow` |
| `model_provider`, `model_route`, `model_price` | `model` | Endpoints, routing, and pricing | Generic REST only |
| `tenant_model_access` | `model` | Models that receive tenant data | `controlplane.ModelAccess`, Studio publish, `AgentProvisioner` |
| `tenant_quota` | `tenancy` | Budgets | Generic REST only |
| `platform_current_restriction`, `tenant_current_restriction` | `configuration` | Restriction layer in force | `policy.TableRestrictionLayers` |

Scout's roles hold only `TABLE SELECT` on Scout tables, so a generic REST write exists only where a product grants one; keel records it. Scout's own services write by named SQL and hand each changed row to the repository's `ChangeLog()` before the write commits: an insert, update, or delete keyed like keel's generic writes (the key columns joined by `/`), with the tenant, the caller session's user, and the request id. A failed record undoes the write, and a logged table in a repository that composes no change log refuses the write as `ErrNotReady`. The record precedes the commit and the logger is its own mechanism, so the log can hold the record of a write whose commit then failed.

The other tables keep their history as rows: immutable versions (`agent_version`, `skill_version`, `knowledge_base_version`, `guardrail_config`, `tenant_runtime_policy`, restriction layers, releases, and the bindings keyed by agent version) and events (`audit_event`, `agent_studio_event`, rollout transitions, approval decisions). A product that grants generic writes on one of them sets its `log_changes` itself. Direct SQL bypasses both the change log and Scout's events; audit it at the database.

## Tenant and model governance

```mermaid
erDiagram
    tenant_current_policy |o--|| tenant_runtime_policy : tenant_current_policies
    priority_class ||--o{ tenant_runtime_policy : priority_runtime_policies
    model_provider ||--o{ model_definition : model_definitions
    model_definition ||--o{ tenant_model_access : model_tenant_accesses
    model_definition ||--o{ model_price : model_prices
    model_definition ||--o{ model_capability : model_capabilities
    model_definition ||--o{ model_route : model_routes
    priority_class ||--o{ tenant_model_access : priority_tenant_accesses
    tenant_runtime_policy }o--|| agent_tenant : tenant_runtime_policies
    tenant_model_access }o--|| agent_tenant : tenant_model_accesses
    agent_tenant ||--o{ tenant_quota : tenant_quotas

    agent_tenant {
        bigint partner_id PK,FK
        varchar tenant_key UK
        varchar home_region
    }
    tenant_runtime_policy {
        bigint partner_id PK,FK
        varchar policy_version PK
        char priority_class_code FK
        char capacity_class_code
        char cost_currency_code FK
    }
    tenant_current_policy {
        bigint partner_id PK,FK
        varchar policy_version FK
    }
    tenant_quota {
        bigint partner_id PK,FK
        varchar quota_name PK
        char currency_code FK
    }
    priority_class {
        char code PK
        smallint dispatch_rank UK
    }
    model_provider {
        varchar provider_id PK
        varchar display_name
        char protocol_code
        text endpoint_uri
        text credential_ref
        integer max_concurrency
        boolean is_active
    }
    model_definition {
        varchar provider_id PK,FK
        varchar model_id PK
        varchar display_name
        bigint context_token_limit
        bigint output_token_limit
    }
    model_capability {
        varchar provider_id PK,FK
        varchar model_id PK,FK
        char capability_code PK
    }
    model_route {
        varchar provider_id PK,FK
        varchar model_id PK,FK
        varchar route_id PK
        varchar model_version
        varchar region
        smallint quality_class
        boolean is_active
    }
    model_price {
        varchar provider_id PK,FK
        varchar model_id PK,FK
        char currency_code PK,FK
        timestamp effective_at PK
        bigint input_minor_units_per_million
        bigint output_minor_units_per_million
        bigint image_minor_units
        bigint video_minor_units_per_second
        bigint search_minor_units
        bigint cache_read_minor_units_per_million
        bigint cache_write_minor_units_per_million
    }
    tenant_model_access {
        bigint partner_id PK,FK
        varchar provider_id PK,FK
        varchar model_id PK,FK
        char priority_class_code FK
    }
```

`tenant_runtime_policy`, `tenant_quota`, and `model_price` reference keel's `currency`; those edges are omitted from the diagram to keep the layout readable. Policies are immutable by `(partner_id, policy_version)`, and `tenant_current_policy` changes only the active pointer.

## Agent, tool, and execution control plane

```mermaid
erDiagram
    agent_tenant ||--o{ agent_profile : agent_profiles
    agent_tenant ||--o{ tool_profile : tool_profiles

    agent_profile ||--o{ guardrail_config : guardrail_configs
    agent_profile ||--o{ safety_event : agent_safety_events
    agent_profile ||--o{ agent_alert : agent_alerts
    agent_profile ||--o| agent_health_state : agent_health_states
    agent_profile ||--o{ agent_version : agent_versions
    agent_profile ||--o| agent_deployment : agent_deployments

    guardrail_config ||--o{ agent_version : agent_versions_guardrail
    agent_version ||--o{ agent_deployment : stable_agent_deployments
    agent_version ||--o{ agent_deployment : canary_agent_deployments
    agent_version ||--o| execution_graph : execution_graphs
    agent_version ||--o{ agent_tool_binding : agent_tool_bindings
    tool_profile ||--o{ tool_version : tool_versions
    tool_version ||--o{ tool_egress_rule : tool_egress_rules
    tool_version ||--o{ agent_tool_binding : tool_agent_bindings
    execution_graph ||--|{ execution_step : execution_steps
    execution_graph ||--|| execution_graph_entry : execution_graph_entries
    execution_step ||--o| execution_graph_entry : step_graph_entries
    execution_step ||--o{ execution_transition : outgoing_execution_transitions
    execution_step ||--o{ execution_transition : incoming_execution_transitions

    agent_tenant {
        bigint partner_id PK,FK
    }
    agent_profile {
        bigint partner_id PK,FK
        varchar agent_id PK
        varchar agent_type_id FK
        varchar display_name
        char state_code FK
    }
    guardrail_config {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar guardrail_version PK
        text rules
        char rules_digest
    }
    safety_event {
        bigint id PK
        bigint partner_id FK
        varchar agent_id FK
        varchar request_id
        varchar stage_code
        char layer_code
        varchar action_code
        text rule_ids
        varchar release_version
        timestamp occurred_at
    }
    agent_alert {
        bigint id PK
        bigint partner_id FK
        varchar agent_id FK
        char kind_code
        char status_code
        timestamp opened_at
        timestamp resolved_at
        bigint observed_value
        bigint threshold_value
        int window_minutes
    }
    agent_health_state {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        timestamp evaluated_at
        int window_minutes
        bigint turns
        bigint judged_turns
        int failure_rate_bp
        bigint p95_latency_ms
        bigint hard_safety_events
    }
    agent_version {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar agent_version PK
        varchar guardrail_version FK
        text definition
        bigint draft_revision
        bigint prompt_profile_revision
        bigint published_by FK
    }
    agent_deployment {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar stable_version FK
        varchar canary_version FK
        smallint canary_percentage
    }
    tool_profile {
        bigint partner_id PK,FK
        varchar tool_id PK
        varchar display_name
    }
    tool_version {
        bigint partner_id PK,FK
        varchar tool_id PK,FK
        varchar tool_version PK
        boolean read_only
        text endpoint_uri
    }
    tool_egress_rule {
        bigint partner_id PK,FK
        varchar tool_id PK,FK
        varchar tool_version PK,FK
        varchar protocol PK
        varchar host PK
        int port PK
    }
    agent_tool_binding {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar agent_version PK,FK
        varchar tool_id PK,FK
        varchar tool_version FK
    }
    execution_graph {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar agent_version PK,FK
        char graph_digest
    }
    execution_step {
        bigint id PK
        bigint partner_id FK
        varchar agent_id FK
        varchar agent_version FK
        varchar step_id
        char step_kind_code
    }
    execution_graph_entry {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar agent_version PK,FK
        bigint execution_step_id FK,UK
    }
    execution_transition {
        bigint partner_id PK,FK
        bigint source_step_id PK,FK
        varchar transition_key PK
        bigint target_step_id FK
    }
```

Agent, guardrail, and tool versions are immutable. A release's `guardrail_config` version is the digest of the rule set it froze, so releases with identical rules share one row. `safety_event` records one guardrail intervention — stage, layer, action, rule ids, and the release and policy versions — never the inspected content; `agent_id` is set when the inspected principal is an agent, which is how events are paged per agent (`safety_event_agent_ix`) and counted over an agent's health window (`safety_event_agent_time_ix`); `safety_event_request_ix` reads one request's events for a run trace. `agent_alert` is one health alert of an agent, `kind_code` `F` (failure rate), `L` (latency), `H` (hard safety events), `S` (silence), or `U` (a turn held too long with an unresolved call outcome) and `status_code` `O` (open) or `R` (resolved), with the measurement that opened it and the threshold it exceeded; the partial unique index `agent_alert_open_uq` holds at most one open alert per agent and kind. The `agent` seed registers both code lists as keel constants. `agent_health_state` is the health evaluator's last measurement of an agent, replaced at every evaluation; its `evaluated_at` is how Studio tells fresh telemetry from stale. The evaluator reaches an agent's turns through `agent_conversation_agent_ix`. `agent_deployment` holds stable and canary pointers. The compiled graph is normalized into steps, one entry, and directed transitions so publication can validate references before runtime traffic arrives.

### Skills

```mermaid
erDiagram
    agent_tenant ||--o{ skill_profile : skill_profiles
    skill_profile ||--o{ skill_version : skill_versions
    tool_profile ||--o{ skill_tool : tool_skill_uses
    skill_version ||--o{ skill_tool : skill_version_tools
    skill_version ||--o{ skill_example : skill_version_examples
    skill_version ||--o{ agent_skill_binding : skill_agent_bindings
    agent_skill_binding }o--|| agent_version : agent_skill_bindings
    agent_skill_binding ||--o{ skill_load : binding_skill_loads
    skill_version ||--o{ skill_requirement : skill_version_requirements
    skill_version ||--o{ skill_requirement : required_skill_dependents
    skill_catalog_profile ||--o{ skill_catalog_version : skill_catalog_versions
    skill_catalog_version ||--o{ skill_catalog_tool : skill_catalog_version_tools
    skill_catalog_version ||--o{ skill_catalog_example : skill_catalog_version_examples
    skill_catalog_version ||--o{ skill_catalog_requirement : skill_catalog_version_requirements
    skill_catalog_version ||--o{ skill_catalog_requirement : required_catalog_skill_dependents
    skill_catalog_version ||--o{ skill_version : skill_catalog_derivations
    skill_catalog_version ||--o| skill_catalog_origin : skill_catalog_version_origins
    skill_version ||--o{ skill_file : skill_version_files
    agent_tenant ||--o{ skill_source : skill_sources
    skill_source ||--o{ skill_source_version : skill_source_versions
    skill_version ||--o{ skill_source_version : skill_version_sources
    agent_tenant ||--o{ skill_import_review : skill_import_reviews

    skill_profile {
        bigint partner_id PK,FK
        varchar skill_id PK
        varchar display_name
    }
    skill_version {
        bigint partner_id PK,FK
        varchar skill_id PK,FK
        varchar skill_version PK
        varchar summary
        text instructions
        text input_schema
        varchar golden_set_id
        bigint golden_set_version
        varchar origin_skill_id FK
        varchar origin_skill_version FK
    }
    skill_requirement {
        bigint partner_id PK,FK
        varchar skill_id PK,FK
        varchar skill_version PK,FK
        varchar required_skill_id PK,FK
        varchar required_skill_version FK
    }
    skill_catalog_profile {
        varchar skill_id PK
        varchar display_name
    }
    skill_catalog_version {
        varchar skill_id PK,FK
        varchar skill_version PK
        varchar summary
        text instructions
        text input_schema
    }
    skill_catalog_origin {
        varchar skill_id PK,FK
        varchar skill_version PK,FK
        char kind_code
        text locator
        varchar revision
        varchar digest
        text license
    }
    skill_catalog_tool {
        varchar skill_id PK,FK
        varchar skill_version PK,FK
        varchar tool_id PK
    }
    skill_catalog_example {
        varchar skill_id PK,FK
        varchar skill_version PK,FK
        int example_no PK
        text request
    }
    skill_catalog_requirement {
        varchar skill_id PK,FK
        varchar skill_version PK,FK
        varchar required_skill_id PK,FK
        varchar required_skill_version FK
    }
    skill_tool {
        bigint partner_id PK,FK
        varchar skill_id PK,FK
        varchar skill_version PK,FK
        varchar tool_id PK,FK
    }
    skill_example {
        bigint partner_id PK,FK
        varchar skill_id PK,FK
        varchar skill_version PK,FK
        int example_no PK
        text request
    }
    agent_skill_binding {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar agent_version PK,FK
        varchar skill_id PK,FK
        varchar skill_version FK
    }
    skill_file {
        bigint partner_id PK,FK
        varchar skill_id PK,FK
        varchar skill_version PK,FK
        varchar file_path PK
        char kind_code
        char sha256
        bigint size_bytes
        varchar media_type
        varchar signature
        varchar path_keys
    }
    skill_source {
        bigint partner_id PK,FK
        varchar source_id PK
        text locator
        char digest
        timestamp imported_at
    }
    skill_source_version {
        bigint partner_id PK,FK
        varchar source_id PK,FK
        varchar skill_id PK,FK
        varchar skill_version FK
    }
    skill_import_review {
        bigint partner_id PK,FK
        varchar source_id PK
        char digest PK
        text locator
        char status_code
        varchar requested_kind
        varchar requested_id
        timestamp requested_at
        varchar decided_kind
        varchar decided_id
        timestamp decided_at
    }
    skill_load {
        bigint partner_id PK,FK
        varchar request_id PK
        varchar skill_id PK,FK
        varchar agent_id FK
        varchar agent_version FK
        timestamp loaded_at
    }
```

A skill version is immutable like a tool version. `skill_tool` names tools by id, not version: the agent release pins the versions, and publication refuses a release that binds a skill without binding every tool it lists and `use_skill`. `summary` is the one line the agent sees in the skill index; `instructions` reach the model only when it calls `use_skill`. `skill_example` rows seed the selection cases of the golden set the version names; Scout stores that reference and builds the cases, and leaves running the selection eval and gating the publish on it to the application.

`skill_requirement` names another tenant skill version the procedure relies on; both ends are real versions, and a release binding the skill must bind the required one at that version. Because a requirement must exist before the version naming it, the graph cannot cycle. The `skill_catalog_*` tables hold platform versions no tenant owns; a tenant copy names its origin through `origin_skill_id`/`origin_skill_version`, indexed so a withdrawal finds every copy. `skill_catalog_requirement` names another catalog version a platform procedure relies on, under the same existence rule, and is indexed on the required side so a withdrawal finds the versions requiring one; a tenant copy of a catalog version requires the tenant's copy of each. `skill_catalog_origin` pins the external source a catalog version was imported from: a `skill_origin_kind` code (repository, directory, registry, file), the locator URI, an immutable revision or a `sha256:` digest or both, and the license as the source states it; the digest is indexed so a withdrawn or compromised upstream skill finds the catalog versions built from it, and through them every tenant copy. Catalog tool ids are plain values: tools are tenant-owned, and each copy names tools its tenant registered.

`skill_file` holds the SHA-256, size, and media type of every member of a tenant version imported from a package: one `P` (procedure) row for the markdown file the procedure was read from and an `A` (artifact) row for each other file a worker runs or reads, such as a script or a JSON preset, with its optional ed25519 signature over path, hash, and path keys, and the argument keys it opens as paths. The rows are immutable with the version and part of its identity; artifact bytes live in object storage under a key named by their hash, never in the database. `skill_source` is a source a tenant imports from, with the digest of its last import, and `skill_source_version` the versions that import defined, which is how drift is reported and how a product binds the versions last imported. `skill_import_review` holds an import where the tenant has a second person approve imports: one row per source and content digest, `P` (pending), `A` (approved), or `R` (rejected), with who requested and who decided it. It names the source by id without a foreign key, because a source's first import is held before `skill_source` has its row; the held files wait in object storage.

`skill_load` records each skill a turn loaded through `use_skill`, once per request id, with a foreign key to the release's binding of that skill. Its `request_id` matches `agent_run.request_id` once the turn settles, so the settled runs of a release that loaded a skill are counted without reading traces; `loaded_at` drives retention.

## Agent Studio authoring

```mermaid
erDiagram
    prompt_baseline }o--|| prompt_section : prompt_baselines
    prompt_section ||--o{ agent_draft_comment : prompt_section_draft_comments
    agent_profile ||--o| agent_draft : agent_drafts
    agent_draft ||--o| agent_governance : agent_governances
    agent_draft ||--o| agent_draft_guardrail : agent_draft_guardrails
    agent_draft ||--o{ agent_draft_comment : agent_draft_comments
    agent_profile ||--o{ agent_alias : agent_aliases
    agent_profile ||--o{ agent_studio_event : agent_studio_events
    agent_profile ||--o{ agent_create_request : agent_create_requests

    agent_studio_event {
        bigint id PK
        bigint partner_id FK
        varchar agent_id FK
        varchar event
        text detail
        varchar principal_kind
        varchar principal_id
        timestamp occurred_at
    }
    agent_create_request {
        bigint partner_id PK,FK
        varchar principal_kind PK
        varchar principal_id PK
        varchar idempotency_key PK
        char request_digest
        varchar agent_id FK
    }
    agent_profile {
        bigint partner_id PK,FK
        varchar agent_id PK
        varchar agent_type_id FK
    }
    agent_draft {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        bigint draft_revision
        boolean enabled
        text extension
    }
    agent_alias {
        bigint partner_id PK,FK
        varchar alias_id PK
        varchar agent_type_id FK
        varchar agent_id FK
        bigint revision
    }
    prompt_section {
        bigint id PK
        varchar caption UK
        bigint display_order
        varchar description
    }
    prompt_baseline {
        varchar baseline_key PK
        varchar agent_type_id PK
        bigint prompt_section_id PK,FK
        varchar language_code PK
    }
    agent_governance {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        text governance
        bigint modified_by FK
    }
    agent_draft_guardrail {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        text rules
        char rules_digest
        bigint modified_by FK
    }
    agent_draft_comment {
        bigint id PK
        bigint partner_id FK
        varchar agent_id FK
        bigint draft_revision
        char anchor_code
        bigint prompt_section_id FK
        varchar language_code
        varchar resource_kind_code FK
        varchar resource_id
        varchar body
        char status_code
        varchar author_id
        varchar resolved_by_id
    }
```

`agent_alias.revision` guards both alias changes and tenant defaults for that logical kind, preserving one shared optimistic token. Agent overrides are guarded by `agent_draft.draft_revision`. Platform baseline selection is supplied by `PromptBaselineSelector`; baseline data remains product-owned.

`agent_governance` and `agent_draft_guardrail` are optional draft sections behind the same `draft_revision`, and publication freezes both into the release. `agent_governance.governance` is one canonical Charter `AgentDefinition` fragment with the declared trigger channels, validated and frozen whole; fields an enterprise source owns are never stored. `agent_draft_guardrail.rules` are the agent's own guardrail rules; the release also pins them, merged with its type's, as its `guardrail_config` version. `agent_draft_comment` is a remark on one draft revision, anchored by `anchor_code` to the whole draft, a prompt section (optionally one language), or a setting (`resource_kind_code` and `resource_id`); it stays `O` (open) until someone resolves it. Its author and resolver, like the governance and guardrail editors in `modified_by`, are recorded for audit.

Publication freezes compiled languages and source provenance into `agent_version.definition`. Release metadata records the source revisions, change summary, publisher, publication time, and optional restored version without duplicating live draft rows. `agent_studio_event` keeps queryable lifecycle actions with the acting principal — a person's `user_account.id` or a service's id, so it has no foreign key — and their time. `agent_create_request` is a Studio create's idempotency record: the request digest and the agent it created, keyed by tenant, principal, and key. An archived agent has `agent_profile.state_code` `X` (archived): it admits no work, keeps its releases, and can return to `S` (suspended).

```mermaid
erDiagram
    agent_profile ||--o{ agent_publish_review : agent_publish_reviews
    agent_version ||--o{ agent_publish_review : base_version_publish_reviews
    agent_version ||--o{ agent_publish_review : published_version_publish_reviews
    agent_version ||--o{ agent_publish_review : restore_version_publish_reviews
    agent_publish_review }o--|| user_account : requested_publish_reviews
    agent_publish_review }o--|| user_account : decided_publish_reviews
    agent_publish_review ||--o| agent_publish_review_exception : publish_review_exceptions
    sod_exception ||--o{ agent_publish_review_exception : sod_exception_publish_reviews
    agent_version ||--o{ agent_release_activation : agent_release_activations
    agent_version ||--o{ agent_release_activation : base_stable_release_activations
    agent_version ||--o{ agent_release_activation : base_canary_release_activations
    agent_release_activation }o--|| release_activation_state : state_release_activations

    agent_profile {
        bigint partner_id PK,FK
        varchar agent_id PK
    }
    agent_version {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar agent_version PK
    }
    user_account {
        bigint id PK
    }
    agent_publish_review {
        bigint id PK
        bigint partner_id FK
        varchar agent_id FK
        char definition_digest
        bigint draft_revision
        bigint prompt_profile_revision
        varchar base_version FK
        text diff
        text evaluations
        char status_code
        bigint requested_by FK
        bigint decided_by FK
        varchar published_version FK
        varchar restore_version FK
    }
    sod_exception {
        bigint partner_id PK
        bigint id PK
    }
    agent_publish_review_exception {
        bigint review_id PK,FK
        bigint partner_id FK
        bigint sod_exception_id FK
    }
    agent_release_activation {
        bigint id PK
        bigint partner_id FK
        varchar agent_id FK
        varchar agent_version FK
        char definition_digest
        smallint canary_percentage
        varchar base_stable_version FK
        varchar base_canary_version FK
        timestamp effective_at
        char state_code FK
        varchar scheduled_by_id
        int attempts
        timestamp next_attempt_at
        char reason_code
    }
    release_activation_state {
        char code PK
        boolean is_terminal
    }
```

`agent_publish_review` asks a second person to approve publishing one exact draft, identified by `definition_digest`. It keeps the draft and prompt-profile revisions, the stable release the diff is taken against (`base_version`), the diff, and optional evaluation results. A new request supersedes one still `R` (requested), and the approver must not be the requester. When the agent's separation policy requires a review, publication needs the latest review approved for the same digest, refuses while any `agent_draft_comment` is open, and consumes the review by setting `published_version`; `agent_publish_review_exception`, in the `enterprise_agent` module, references the stored Charter `sod_exception` under which a requester may publish their own approved review.

A restore review is the same row with `restore_version` set: it approves restoring that published version over the release active when it was requested (`base_version`), recording the version's digest, its frozen revisions, and the diff from the active release. Publish and restore reviews are separate tracks, so a new request supersedes only an open review of its own kind. When the separation policy requires restore review, a restore needs the agent's latest restore review approved for exactly that version, digest, and base; open draft comments do not block it, and the restore consumes the review by setting `published_version`.

`agent_release_activation` is a published release scheduled to take the agent's traffic at `effective_at`. Publication writes the immutable release as usual and records the activation instead of moving `agent_deployment`; a partial unique index allows one `P` (pending) activation per agent. `ReleaseActivationWorker` claims due rows by the database clock and, in one transaction, rechecks the scheduler's publish authority, the definition digest, and the publish guards, then compare-and-swaps the deployment against `base_stable_version` and `base_canary_version`. `release_activation_state` (`P` pending, `A` activated, `R` refused, `X` cancelled) classifies the outcome and the keel constant `release_activation_reason` names why a refusal happened; a transient failure retries at `next_attempt_at` until its attempts run out.

### Templates and provenance

```mermaid
erDiagram
    agent_tenant |o--o{ agent_template_publication : audience_agent_template_publications
    agent_type ||--o{ agent_template : agent_templates
    agent_template ||--o{ agent_template_version : agent_template_versions
    agent_type_version |o--o{ agent_template_version : typed_agent_template_versions
    agent_profile |o--o{ agent_template_version : sourced_agent_template_versions
    agent_template ||--o{ agent_template_publication : agent_template_publications
    agent_template_catalog ||--o{ agent_template_catalog_version : agent_template_catalog_versions
    agent_draft ||--o| agent_draft_origin : agent_draft_origins
    agent_template_version |o--o{ agent_draft_origin : template_agent_draft_origins
    agent_template_catalog_version |o--o{ agent_draft_origin : catalog_template_agent_draft_origins

    agent_type {
        bigint partner_id PK,FK
        varchar agent_type_id PK
    }
    agent_template {
        bigint partner_id PK,FK
        varchar template_id PK,UK
        varchar agent_type_id FK
        varchar create_key
        varchar created_by_kind
        varchar created_by_id
    }
    agent_template_version {
        bigint partner_id PK,FK
        varchar template_id PK,FK
        int template_version PK
        varchar agent_type_id FK
        varchar display_name
        varchar type_version FK
        text payload
        char payload_digest
        varchar source_agent_id FK
        bigint source_draft_revision
        varchar created_by_id
    }
    agent_template_publication {
        bigint id PK
        bigint partner_id FK
        varchar template_id FK
        bigint audience_partner_id FK
        timestamp begda
        timestamp endda
        varchar published_by_id
        varchar withdrawn_by_id
    }
    agent_template_catalog {
        varchar template_id PK
        varchar agent_type_id
    }
    agent_template_catalog_version {
        varchar template_id PK,FK
        int template_version PK
        varchar display_name
        varchar type_version
        char type_digest
        text payload
        char payload_digest
    }
    agent_draft_origin {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar source_kind
        varchar source_id
        varchar source_namespace
        boolean source_external
        varchar source_version
        varchar source_digest
        bigint template_partner_id FK
        varchar template_id FK
        int template_version FK
        varchar catalog_template_id FK
        int catalog_template_version FK
        varchar recorded_by_id
    }
```

A template seeds new agents of one type. `agent_template` is a tenant's own template, private until published; its id is `tpl-` plus hex, unique across tenants, and `create_key` makes a save idempotent per actor. `agent_template_catalog` holds platform templates no tenant owns, whose ids never start with `tpl-`; because every tenant holds its own `agent_type` row, a catalog template names its type by value and each version carries the type version's digest. Versions of both are immutable and numbered from 1. `payload` is canonical JSON of agent-scope bindings and slot names: knowledge and entitlement values and approval route approvers are replaced by slots that a create maps to the new tenant's own, and a template carries no guardrails, models, or extension. `source_agent_id` and `source_draft_revision` name the agent a tenant version was saved from. `agent_template_publication` shares a tenant template, effective-dated by `begda` and `endda`, with one other tenant or, with a null `audience_partner_id`, with every tenant; partial unique indexes keep one open row per audience, and a withdrawal records who ended it.

`agent_draft_origin` records what an agent's draft derives from: an imported Charter `AgentDefinition` or a template version, named by source kind, id, namespace, version, and `sha256:` digest. A template origin also holds a real foreign key to exactly one of the tenant version or the catalog version; `template_partner_id` is the template's owner, which may be another tenant that shared it. Every freeze — publication and a draft evaluation subject — copies the origin into the release definition as `derived_from`, so provenance travels with `agent_version.definition` and with an exported definition.

## Principals, scopes, and effective configuration

### Permission

```mermaid
erDiagram
    agent_profile ||--o{ agent_permission : agent_permissions
    authorization_role ||--o{ agent_permission : permitted_agents

    agent_permission {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar role_id PK,FK
        timestamp begda PK
        timestamp endda
    }
    authorization_role {
        varchar id PK
    }
```

### Scope

```mermaid
erDiagram
    agent_tenant ||--o{ config_scope : config_scopes
    config_scope_kind ||--o{ config_scope : kind_config_scopes
    config_resource_kind ||--o{ config_scope_binding : kind_scoped_bindings
    config_scope ||--o{ config_scope_binding : config_scope_bindings
    config_scope ||--o{ config_scope_unit : unit_config_scopes
    config_scope_unit |o--}| organization_unit : organization_unit_config_scopes
    config_scope ||--o{ effective_agent_release : scope_effective_agent_releases
    agent_version ||--o| effective_agent_release : effective_agent_releases
    config_scope ||--o{ config_scope : child_config_scopes

    config_scope {
        bigint partner_id PK,FK
        varchar scope_id PK
        varchar parent_scope_id FK
        varchar scope_kind_code FK
    }
    organization_unit {
        bigint partner_id PK
        bigint id PK
    }
    config_scope_unit {
        bigint partner_id PK,FK
        bigint unit_id PK,FK
        varchar scope_id FK
    }
    config_scope_binding {
        bigint partner_id PK,FK
        varchar scope_id PK,FK
        varchar resource_kind_code PK,FK
        varchar resource_id PK
        timestamp begda PK
        timestamp endda
        varchar resource_version
        char merge_mode_code
        boolean sealed
        text resource_value
        char resource_value_digest
    }
    effective_agent_release {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar agent_version PK,FK
        varchar scope_id FK
        text payload
        char payload_digest
    }
```

`configuration` is a per-tenant tree whose `scope_kind_code` Scout never interprets — the product names its
own levels and Scout seeds only the `tenant` root kind. One `config_scope_binding` table serves every
resource kind, so adding a level or a kind adds rows, not tables. `sealed` is set by the binding's
own scope, which is what makes a company clause genuinely non-overridable; a narrower scope that
tries fails with `domain.ErrSealed`. `config_scope_unit`, in the `enterprise_configuration` module, attaches a scope to
a stored Charter `organization_unit`, one scope per unit; `charter.UnitScopes` keeps a child unit's scope under
its nearest attached ancestor's, so inheritance follows the organization tree, and resolves a
position or assignment to its unit's scope.

`effective_agent_release` is the frozen result: `payload` carries every effective value with the
provenance of the binding that won and of each binding it superseded, so the runtime pins one row
instead of walking the chain per request, and an explain view never recompiles.

```mermaid
erDiagram
    platform_restriction_layer ||--o{ platform_current_restriction : platform_current_restrictions
    agent_tenant ||--o{ tenant_restriction_layer : tenant_restriction_layers
    tenant_restriction_layer ||--o| tenant_current_restriction : tenant_current_restrictions

    platform_restriction_layer {
        char layer_digest PK
        text denials
        text guardrail_rules
    }
    platform_current_restriction {
        boolean singleton PK
        char layer_digest FK
        timestamp updated_at
    }
    tenant_restriction_layer {
        bigint partner_id PK,FK
        char layer_digest PK
        text denials
        text guardrail_rules
    }
    tenant_current_restriction {
        bigint partner_id PK,FK
        char layer_digest FK
        timestamp updated_at
    }
```

Restriction layers are the deliberate exception to freezing: standing denials and block or redact
guardrail rules that the platform or a tenant applies to every release at decision time. Versions
are immutable and keyed by digest; the current pointer moves by compare-and-swap, and
`platform_current_restriction` has exactly one row, keyed by a `singleton` that can only be true. See
[restriction layers](governance.md#restriction-layers).

`agent_permission` mirrors keel's `user_permission`, including `begda`/`endda`, so agents and humans
resolve through the same `authorization_role_permission` grants and the same `low_limit`/`high_limit`
bounds. Agents are deliberately not rows in `user_account`: that table carries interactive
credentials — password, lockout, 2FA, device session — that no machine identity should inherit.
[doc/authority.md](authority.md) records the full rationale and the compilation rules.

## Governed decisions, approvals, and credentials

```mermaid
erDiagram
    audit_decision_outcome ||--o{ audit_event : outcome_audit_events
    agent_tenant ||--o{ audit_event : audit_events
    agent_tenant ||--o{ turn_approval_request : turn_approval_requests
    approval_status ||--o{ turn_approval_request : status_turn_approval_requests
    approval_risk_tier ||--o{ turn_approval_request : risk_turn_approval_requests
    config_scope ||--o{ turn_approval_request : scope_turn_approval_requests
    effective_agent_release |o--o{ turn_approval_request : released_turn_approval_requests
    outbox_event |o--o{ turn_approval_request : notified_turn_approval_requests
    turn_approval_request |o--o{ turn_approval_request : revised_turn_approval_requests
    turn_approval_request ||--o| turn_approval_decision : turn_approval_decisions
    delegation_grant ||--o{ tool_credential_binding : grant_credential_bindings
    tool_profile ||--o{ tool_credential_binding : tool_credential_bindings
    turn_approval_decision }o--|| user_account : decided_turn_approval_decisions
    tool_credential_binding }o--|| user_account : delegated_credential_bindings

    turn_approval_request {
        bigint id PK
        bigint partner_id FK
        varchar request_id FK,UK
        bigint execution_step_id UK
        varchar principal_kind
        varchar principal_id FK
        varchar scope_id FK
        varchar approver_kind
        varchar approver_id
        char output_class_code
        varchar risk_tier_code FK
        char proposed_digest
        char status_code FK
        timestamp deadline_at
        bigint notification_event_id FK
        bigint revises_step_id FK
        varchar release_version FK
        varchar requester_kind
        varchar requester_id
        varchar rule_source_code
        varchar approval_route_id
        varchar approver_reference_kind
        varchar approver_reference
        smallint route_step
        varchar route_resolution
        boolean authenticated_only
        timestamp turn_settled_at
    }
    turn_approval_decision {
        bigint turn_approval_request_id PK,FK
        bigint partner_id FK
        char status_code FK
        bigint decider_user_id FK
        varchar decider_agent_id FK
        varchar decider_service_id
        varchar grant_id FK
        char proposed_digest
        text revised_arguments_uri
        char revised_arguments_digest
    }
    tool_credential_binding {
        bigint partner_id PK,FK
        varchar principal_kind PK
        varchar principal_id PK
        varchar tool_id PK,FK
        varchar purpose PK
        timestamp begda PK
        timestamp endda
        text credential_ref
        bigint delegated_from_user_id FK
        varchar grant_id FK
        text config_scopes
        timestamp revoked_at
    }
    audit_event {
        bigint id PK
        bigint partner_id FK
        varchar category
        varchar principal_kind
        varchar principal_id
        varchar grant_id
        varchar grantor_id
        varchar client_ref
        varchar work_ref
        varchar scope_id FK
        varchar performed_action
        varchar resource_ref
        varchar policy_id
        char outcome_code FK
        varchar obligations
        text payload_uri
    }
```

`turn_approval_request` is unique on `(partner_id, request_id, execution_step_id)`, so opening a request is
idempotent and a replayed turn re-attaches instead of asking a person the same question twice.
`proposed_digest` binds a verdict to the exact action: resolving matches on it, so approving a
changed action updates nothing. An `E` (edited) verdict stores only the archive reference and digest
of the revised tool-call arguments (`revised_arguments_uri`, `revised_arguments_digest`), never the
arguments; the turn resumes with the revised call, which is governed as a new proposal of the same
turn whose `revises_step_id` names the edited one. `turn_approval_decision` records the decider through three nullable
identity columns with an exactly-one check; human and agent identities keep real declared foreign
keys, while platform service decisions retain their stable service id.

A request records how it was routed. `rule_source_code` says why the call needs a person (`autonomy`,
`policy`, or `guardrail`), and `requester_kind`/`requester_id` name the person the turn acts for, who may
never approve it. An agent's request names in `release_version` the release whose frozen
`approval_routing` setting routed it, a real key to `effective_agent_release`. A routed request also
carries the route (`approval_route_id`), the role or position deciding at the current step
(`approver_reference_kind`, `approver_reference`), the escalation `route_step` (0 to 3) that verdicts and
reassignments are fenced on, `route_resolution`, the product resolver's evidence reference, and
`authenticated_only`, copied from the route so no decision link decides it; a check keeps the route
columns all null at step 0 and the flag false, or all set with a release version. Rule sources, approver
kinds, and output classes are keel constants seeded by the `approval` module and enforced by checks. `turn_settled_at` is set
on an expired request once its parked turn has been failed or found no longer parked, so a sweep retries
until it is.

`tool_credential_binding` maps one principal to a scoped identity for one tool and purpose. It holds a
`credential_ref` into keel's secret or OAuth-connection store — never secret material — so two agents
sharing a tool version never share an identity, and `revoked_at` stops work whose delegation ended.
Delegated bindings name the `delegation_grant` they exercise, so revoking or expiring that grant also
invalidates the credential binding.

`audit_event` is the governed decision itself: who acted, under whose authority, on what, under which
policy, with what outcome and obligations. The payload columns hold only a reference to redacted
evidence in object storage. `audit_decision_outcome` classifies every row, and the query side is
`contract.AuditQuery`, always bound to one tenant. [doc/governance.md](governance.md) has the rules.

```mermaid
erDiagram
    agent_tenant ||--o{ mcp_confirmation : mcp_confirmations
    mcp_confirmation_status ||--o{ mcp_confirmation : status_mcp_confirmations
    approval_request |o--o{ mcp_confirmation : approval_mcp_confirmations
    outbox_event |o--o{ mcp_confirmation : notified_mcp_confirmations
    mcp_confirmation ||--o{ turn_call_confirmation : confirmation_call_links
    turn_call_outcome ||--o| turn_call_confirmation : call_outcome_confirmations

    turn_call_confirmation {
        bigint partner_id PK,FK
        varchar request_id PK,FK
        bigint execution_step_id PK,FK
        varchar call_id PK,FK
        bigint mcp_confirmation_id FK
        timestamp linked_at
    }
    turn_call_outcome {
        bigint partner_id PK
        varchar request_id PK
        bigint execution_step_id PK
        varchar call_id PK
    }
    mcp_confirmation {
        bigint id PK
        bigint partner_id FK
        varchar maker_kind
        varchar maker_id
        varchar tool
        char payload_digest
        char channel_code
        char status_code FK
        boolean approval_required
        bigint approval_id FK
        bigint notification_event_id FK
        bigint fence
        timestamp lease_until
        timestamp expires_at
    }
    mcp_confirmation_status {
        char code PK
        boolean is_open
    }
```

`mcp_confirmation` holds one MCP tool call until a person confirms it. A partial unique index on
`(partner_id, tool, payload_digest)` over the open statuses (`mcp_confirmation_status.is_open`) keeps
one open confirmation per action. Every transition is a conditional update on `status_code`, and a
run also on `fence`, so a stale executor changes nothing; `lease_until` is set exactly while
`R` (executing), from the store clock. `approval_id` names the keel `approval_request` that alone may
decide it; `approval_required` closes the setup window before that link exists. `notification_event_id`
names the keel outbox notice of an inbox confirmation. `client_ref`
has no foreign key because the authorization server that issued it may be external. Purging after
retention clears `payload`, `preview`, and `result` and keeps the digest and decision columns.

`turn_call_confirmation` links a runtime tool call, accepted asynchronously with a `ToolAcceptance` naming a
confirmation, to the `mcp_confirmation` it waits on. The unique `mcp_confirmation_partner_uq (partner_id, id)` is
the target of its composite foreign key, so a call cannot link a confirmation of another tenant. When a person
reconciles the confirmation, the same transaction settles the linked open calls (resolution `M`). The link lives
in this module, so `mcp_confirmation` depends on `runtime`.

## Agent types, delegation, and work items

```mermaid
erDiagram
    agent_version ||--o| agent_version_quarantine : agent_version_quarantines
    agent_state ||--o{ agent_profile : state_agent_profiles
    agent_type ||--o{ agent_profile : typed_agent_profiles
    agent_type ||--o{ agent_type_version : agent_type_versions
    agent_type_version ||--o{ agent_type_capability : agent_type_capabilities
    agent_capability_package ||--o{ agent_type_capability : package_agent_type_capabilities
    agent_profile ||--o{ delegation_grant : grantee_delegation_grants
    delegation_grant ||--o{ agent_work_item : grant_work_items
    agent_work_item ||--o{ agent_work_item : child_work_items
    conversation_turn ||--o{ agent_work_item : turn_delegated_work_items

    agent_type_version {
        bigint partner_id PK,FK
        varchar agent_type_id PK,FK
        varchar type_version PK
        text definition
        char definition_digest
        bigint published_by FK
    }
    agent_capability_package {
        bigint partner_id PK,FK
        varchar package_id PK
        varchar package_version PK
        text payload
        char payload_digest
    }
    agent_type_capability {
        bigint partner_id PK,FK
        varchar agent_type_id PK,FK
        varchar type_version PK,FK
        varchar package_id PK,FK
        varchar package_version FK
        boolean is_required
    }
    agent_profile {
        bigint partner_id PK,FK
        varchar agent_id PK
        varchar agent_type_id FK
        varchar agent_type_version FK
        char state_code FK
        varchar state_reason
        varchar state_changed_by
        timestamp state_changed_at
    }
    agent_version_quarantine {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar agent_version PK,FK
        varchar reason
        varchar actor_id
        timestamp lifted_at
    }
    delegation_grant {
        bigint partner_id PK,FK
        varchar grant_id PK
        varchar grantor_kind
        bigint grantor_user_id FK
        varchar grantor_agent_id FK
        varchar grantee_agent_id FK
        varchar action_scope
        smallint max_depth
        bigint budget_minor_units
        timestamp begda
        timestamp endda
        timestamp revoked_at
    }
    agent_work_item {
        bigint id PK
        bigint partner_id FK
        varchar assignee_id
        varchar requester_id
        varchar grant_id FK
        bigint parent_work_item_id FK
        varchar parent_request_id FK
        smallint delegation_depth
        varchar request_id UK
        char status_code FK
    }
    conversation_turn {
        bigint partner_id PK
        varchar conversation_id PK
        bigint turn_no PK
        varchar request_id UK
    }
```

`agent_profile.agent_type_id` is a foreign key to `agent_type`; Go and the Studio wire format use
the matching `agent_type` name.

`state_code` carries the reason, actor, and time of the last change. `agent_version_quarantine`
withdraws one version from all traffic without editing the
deployment pointers that would otherwise select it.

`delegation_grant` records who may assign or approve what, for how deep, under what budget, and until
when. `agent_work_item` is unique on `(partner_id, request_id)` so a redelivered delegation re-attaches
rather than fanning out, and `parent_work_item_id` gives the chain that cycle detection walks.
`parent_request_id` names the turn the item was delegated from, so a product can attribute delegated work to
the route of that turn.
[doc/organization.md](organization.md) has the rules.

## Knowledge

```mermaid
erDiagram
    agent_tenant ||--o{ knowledge_base : knowledge_bases
    knowledge_base ||--o{ knowledge_base_version : knowledge_base_versions
    knowledge_base_version ||--o{ knowledge_document : knowledge_documents
    knowledge_document ||--o{ knowledge_chunk : knowledge_chunks
    knowledge_chunk ||--o| knowledge_chunk_vector : knowledge_chunk_vectors
    agent_version ||--o{ agent_knowledge_binding : agent_knowledge_bindings
    knowledge_base_version ||--o{ agent_knowledge_binding : knowledge_base_agent_bindings
    agent_knowledge_binding ||--o{ agent_knowledge_document : agent_knowledge_binding_documents

    agent_tenant {
        bigint partner_id PK,FK
    }
    agent_version {
        bigint partner_id PK
        varchar agent_id PK
        varchar agent_version PK
    }
    knowledge_base {
        bigint partner_id PK,FK
        varchar knowledge_base_id PK
        varchar display_name
    }
    knowledge_base_version {
        bigint partner_id PK,FK
        varchar knowledge_base_id PK,FK
        varchar knowledge_version PK
        varchar embedding_provider
        varchar embedding_model
    }
    knowledge_document {
        bigint partner_id PK,FK
        varchar knowledge_base_id PK,FK
        varchar knowledge_version PK,FK
        varchar document_id PK
        text source_uri
        char content_digest
    }
    knowledge_chunk {
        bigint partner_id PK,FK
        varchar knowledge_base_id PK,FK
        varchar knowledge_version PK,FK
        varchar document_id PK,FK
        int chunk_no PK
        text content_uri
        text vector_ref
        text entitlements
    }
    knowledge_chunk_vector {
        bigint partner_id PK,FK
        varchar knowledge_base_id PK,FK
        varchar knowledge_version PK,FK
        varchar document_id PK,FK
        int chunk_no PK,FK
        char chunk_id
        vector embedding
        int dimensions
        tsvector content_tsv
        jsonb entitlements
        bool tombstoned
    }
    agent_knowledge_binding {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar agent_version PK,FK
        varchar knowledge_base_id PK,FK
        varchar knowledge_version FK
        char mode_code
        bigint max_whole_tokens
    }
    agent_knowledge_document {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar agent_version PK,FK
        varchar knowledge_base_id PK,FK
        varchar document_id PK
        int ordinal
    }
```

Relational rows prove tenant and version ownership. Document and chunk content remain external by URI and digest, while `vector_ref` points to the tenant-partitioned vector index. `agent_knowledge_binding.mode_code` selects how a bound version reaches a run: `R` (retrieval) searches it by similarity, `W` (whole) reads the documents `agent_knowledge_document` names — every document of the version when it names none — in full on every run, bounded by `max_whole_tokens`. The `knowledge` seed registers the code lists `knowledge_binding_mode` and `knowledge_source_op` as keel constants.

`knowledge_chunk` carries each chunk's source version, offsets, and entitlement labels, which is all a whole read needs. `knowledge_chunk_vector` is the optional PostgreSQL-resident index behind `knowledge.PgVectorIndex`: one row per chunk carrying its embedding, `tsvector`, and a copy of the chunk's entitlement labels — a deliberate denormalization, so entitlement predicates and nearest-neighbor ranking run inside one index scan instead of post-filtering a candidate set. Search joins `knowledge_document_manifest` and keeps only chunks whose knowledge version is still that document's active, untombstoned version, so a superseded generation stops being retrievable the moment the manifest pointer moves — before its rows are collected. It is the only Scout table using `VECTOR` and `TSVECTOR`; deployments on MySQL leave it out and inject a different `contract.KnowledgeVectorIndex`.

### Knowledge versioning and ingestion state

The `knowledge` group holds the state that keeps retrieval consistent while ingestion runs.

```mermaid
erDiagram
    knowledge_base ||--o{ knowledge_document_manifest : knowledge_document_manifests
    knowledge_document ||--o{ knowledge_document_manifest : active_knowledge_document_manifests
    knowledge_base ||--o{ knowledge_source_event : knowledge_source_events
    knowledge_base ||--o| knowledge_base_alias : knowledge_base_aliases
    knowledge_base_version ||--o{ knowledge_base_alias : active_knowledge_base_aliases

    knowledge_base {
        bigint partner_id PK,FK
        varchar knowledge_base_id PK
    }
    knowledge_base_version {
        bigint partner_id PK,FK
        varchar knowledge_base_id PK,FK
        varchar knowledge_version PK
    }
    knowledge_document {
        bigint partner_id PK,FK
        varchar knowledge_base_id PK,FK
        varchar knowledge_version PK,FK
        varchar document_id PK
    }
    knowledge_document_manifest {
        bigint partner_id PK,FK
        varchar knowledge_base_id PK,FK
        varchar document_id PK
        varchar active_version FK
        varchar source_version
        char content_digest
        varchar chunker_version
        bool tombstoned
        timestamp tombstoned_at
        varchar superseded_version
        bool gc_pending
    }
    knowledge_base_alias {
        bigint partner_id PK,FK
        varchar knowledge_base_id PK,FK
        varchar active_version FK
        varchar previous_version
        timestamp swapped_at
    }
    knowledge_source_event {
        bigint id PK
        bigint partner_id FK
        varchar knowledge_base_id FK
        varchar object_id
        varchar source_version
        char op_code
        text entitlements
        timestamp occurred_at
        timestamp acked_at
    }
```

`knowledge_document_manifest` names the active version of each document plus its tombstone and garbage-collection flags. Retrieval reads it on every query, so a deleted document disappears at the tombstone and a rebuilt one stops serving its old generation at the pointer swap, both long before any chunk is reclaimed. `knowledge_base_alias` is the compare-and-set pointer that makes a rebuilt knowledge version visible atomically. `knowledge_source_event` is the CDC/outbox row a producer writes inside its own transaction, carrying tenant, object, source version, operation (`op_code` `U` upsert or `D` delete), and authorization attributes so ingestion can poll upstream changes and reconciliation can measure freshness lag from the oldest unacknowledged row.

## Tenant memory

```mermaid
erDiagram
    agent_tenant ||--o{ agent_memory : agent_memories
    memory_section ||--o{ agent_memory : memory_section_contents

    memory_section {
        varchar id PK
        varchar caption
        smallint display_order
        boolean agent_writable
    }
    agent_memory {
        bigint partner_id PK,FK
        varchar section_id PK,FK
        text body
        timestamp updated_at
        varchar updated_by
    }
```

`memory_section` is the product's catalog of sections, seeded by the product, not Scout; `agent_writable`
is false for a section only a person may append to. `agent_memory` holds one body per tenant and section,
each line dated by the store clock and stamped with who vouched for it; an append past
`agent_memory_section_max_chars` drops the oldest whole lines.

## Conversation runtime and metering

```mermaid
erDiagram
    business_partner ||--o{ agent_ops_event : tenant_agent_ops_events

    agent_ops_event {
        bigint id PK
        bigint partner_id FK
        varchar event
        text detail
        timestamp occurred_at
    }
    business_partner {
        bigint id PK
    }
```

### Agent Ops Events per partner

```mermaid
erDiagram
    agent_tenant ||--o{ agent_conversation : conversations
    agent_version ||--o{ agent_conversation : agent_version_conversations
    agent_conversation ||--o| session_snapshot : session_snapshots
    agent_conversation ||--o{ turn_queue : turn_queue_entries
    turn_queue ||--o| turn_dead_letter : dead_letter_queue_entries
    turn_queue |o--|| conversation_turn : turn_queue_turns
    turn_dead_letter }o--|| conversation_turn : dead_letter_turns
    usage_category ||--o{ usage_event : category_usage_events
    model_definition |o--o{ usage_event : model_usage_events
    usage_event }o--|| conversation_turn : usage_events
    agent_conversation ||--|{ conversation_turn : conversation_turns
    session_snapshot |o--|| step_checkpoint : checkpoint_session_snapshots
    agent_version ||--o{ agent_run : agent_run_versions
    agent_run }o--|| turn_status : status_agent_runs
    turn_status ||--o{ conversation_turn : status_conversation_turns
    turn_working_set_item }o--|| conversation_turn : conversation_turn_working_set_items
    turn_feedback }o--|| conversation_turn : turn_feedbacks

    conversation_turn ||--o{ step_checkpoint : step_checkpoints
    conversation_turn ||--o{ step_idempotency : step_idempotencies
    step_checkpoint }o--|| execution_step : execution_step_checkpoints
    execution_step ||--o{ step_idempotency : execution_step_idempotencies
    idempotency_status ||--o{ step_idempotency : status_step_idempotencies
    step_idempotency ||--o{ step_loop_entry : step_loop_entries
    conversation_turn ||--o{ turn_operator_entry : turn_operator_entries
    turn_operator_entry }o--o| step_idempotency : step_operator_entries
    step_idempotency ||--o{ turn_call_outcome : step_call_outcomes
    conversation_turn ||--o{ turn_call_outcome : turn_call_outcomes
    tool_version ||--o{ turn_call_outcome : tool_call_outcomes
    turn_call_outcome ||--o{ turn_call_attestation : call_outcome_attestations

    conversation_turn ||--o| conversation_turn_detail : conversation_turn_details
    conversation_turn ||--o{ budget_reservation : budget_reservations
    budget_reservation ||--o{ conversation_turn_detail : reservation_conversation_turn_details
    reservation_status ||--o{ budget_reservation : status_budget_reservations

    agent_tenant {
        bigint partner_id PK,FK
    }
    agent_version {
        bigint partner_id PK
        varchar agent_id PK
        varchar agent_version PK
    }
    execution_step {
        bigint id PK
    }
    tool_version {
        bigint partner_id PK
        varchar tool_id PK
        varchar tool_version PK
    }
    agent_conversation {
        bigint partner_id PK,FK
        varchar conversation_id PK
        varchar agent_id FK
        varchar agent_version FK
        varchar version_source
        varchar end_user_ref
        varchar alias_id FK
        varchar pin_reason
    }
    conversation_turn {
        bigint partner_id PK,FK
        varchar conversation_id PK,FK
        bigint turn_no PK
        varchar request_id UK
        char status_code FK
        text input_uri
        text response_uri
        timestamp cancel_requested_at
        bigint fence
        timestamp hold_requested_at
        varchar hold_reason
        char hold_code
        timestamp held_at
        varchar holder_kind
        varchar holder_id
        timestamp hold_until
        varchar work_ref
        char working_set_code
    }
    turn_working_set_item {
        bigint partner_id PK,FK
        varchar conversation_id PK,FK
        bigint turn_no PK,FK
        varchar candidate_id PK
        boolean selected
    }
    turn_status {
        char code PK
        boolean is_terminal
    }
    conversation_turn_detail {
        bigint partner_id PK,FK
        varchar conversation_id PK,FK
        bigint turn_no PK,FK
        varchar task_kind
        varchar input_summary
        jsonb result_payload
        bigint job_ref
        bigint artifact_ref
        varchar active_reservation_id FK
        bigint staged_cost_minor_units
        int staged_tool_calls
        bigint staged_search_queries
        jsonb staged_model_usage
    }
    step_checkpoint {
        bigint partner_id PK,FK
        varchar conversation_id PK,FK
        bigint turn_no PK,FK
        int step_no PK
        bigint execution_step_id FK
        varchar idempotency_key UK
        text state_uri
    }
    session_snapshot {
        bigint partner_id PK,FK
        varchar conversation_id PK,FK
        bigint latest_turn_no FK
        int latest_step_no FK
        bigint revision
    }
    step_idempotency {
        bigint partner_id PK,FK
        varchar request_id PK,FK
        bigint execution_step_id PK,FK
        char status_code FK
        text result_uri
    }
    step_loop_entry {
        bigint partner_id PK,FK
        varchar request_id PK,FK
        bigint execution_step_id PK,FK
        integer entry_no PK
        text entry_uri
        char entry_digest
    }
    turn_call_outcome {
        bigint partner_id PK,FK
        varchar request_id PK,FK
        bigint execution_step_id PK,FK
        varchar call_id PK
        varchar idempotency_key UK
        varchar tool_id FK
        varchar tool_version FK
        char origin_code
        char status_code
        bigint dispatch_fence
        timestamp dispatched_at
        timestamp deadline_at
        text result_uri
        char resolution_code
        bigint resolved_fence
        varchar resolver_kind
        varchar resolver_id
        timestamp resolved_at
        varchar note
        text evidence_uri
    }
    turn_call_attestation {
        bigint partner_id PK,FK
        varchar request_id PK,FK
        bigint execution_step_id PK,FK
        varchar call_id PK,FK
        varchar attester_kind PK
        varchar attester_id PK
        char outcome_code
        varchar note
        text evidence_uri
        timestamp attested_at
    }
    turn_operator_entry {
        bigint partner_id PK,FK
        varchar request_id PK,FK
        bigint fence PK
        integer entry_no PK
        char kind_code
        varchar actor_kind
        varchar actor_id
        integer step_no
        bigint execution_step_id FK
        integer after_entry_no
        text entry_uri
        char entry_digest
        bigint input_tokens
        bigint output_tokens
        integer tool_calls
        bigint search_queries
        bigint cost_minor_units
        char currency_code FK
        timestamp created_at
    }
    idempotency_status {
        char code PK
        boolean is_terminal
    }
    budget_reservation {
        bigint partner_id PK,FK
        varchar reservation_id PK
        varchar request_id FK
        varchar principal_kind
        varchar principal_id
        bigint attempt_no
        char status_code FK
        bigint granted_tokens
        bigint granted_cost_minor_units
        char currency_code FK
        bigint settled_tokens
        bigint settled_cost_minor_units
        timestamp expires_at
        timestamp settled_at
    }
    reservation_status {
        char code PK
        boolean is_terminal
    }
    usage_event {
        bigint id PK
        bigint partner_id FK
        varchar conversation_id FK
        bigint turn_no FK
        varchar category_code FK
        varchar principal_id
        varchar on_behalf_id
        varchar work_ref
        varchar provider_id FK
        varchar model_id FK
        char currency_code FK
    }
    usage_category {
        varchar code PK
    }
    model_definition {
        varchar provider_id PK
        varchar model_id PK
    }
    agent_run {
        bigint id PK
        bigint partner_id FK
        varchar agent_id FK
        varchar agent_version FK
        varchar task_kind
        varchar request_id UK
        char status_code FK
        timestamp completed_at
    }
    turn_queue {
        bigint id PK
        bigint partner_id FK
        varchar request_id FK
        varchar conversation_id FK
        varchar agent_id
        smallint partition_no
        smallint priority_rank
        text reply_route
        text input_uri
        char input_digest
        text acting_context
        int attempt
        char status_code
        varchar lease_token
        timestamp lease_until
        timestamp available_at
        varchar worker_id
        text last_error
    }
    turn_dead_letter {
        bigint id PK
        bigint partner_id FK
        varchar request_id FK
        bigint queue_id FK
        text reason
        int attempts
        text input_uri
        char input_digest
        timestamp created_at
    }
    turn_feedback {
        bigint partner_id PK,FK
        varchar conversation_id PK,FK
        bigint turn_no PK,FK
        varchar principal_kind PK
        varchar principal_id PK
        smallint rating
        timestamp recorded_at
    }
```

`agent_conversation` pins the release a conversation runs on and records why: `version_source` names the rule (`stable`, `canary`, `experiment_cohort`, `pilot`, a pin, or `request_pin` with its `pin_reason`), null when the product supplied the version, and `alias_id` is the agent type it was requested through. `usage_event` attributes settled usage to the spending principal, the person it acted for (`on_behalf_kind`, `on_behalf_id`), and the product's opaque `work_ref`; `audit_event.work_ref` carries the same reference.

Settlement writes one `usage_event` per model that performed part of the turn, plus one unattributed row for usage no model performed. Partial unique indexes keep those rows distinct. Until settlement, `conversation_turn_detail` stages the total tool calls and search queries and keeps the per-model breakdown as transient JSON. The `(partner_id, queued_at)` index on `conversation_turn` serves the trailing-minute turn count of the `limits` setting. `conversation_turn.work_ref` keeps the product work item a runtime turn served, as `usage_event` does, and the partial `conversation_turn_work_ix (partner_id, work_ref, queued_at)` serves a person's history of one work item.

`turn_feedback` holds one person's rating, 1 to 5, of one completed turn; the person is kept for audit, and reports count ratings per release, never per person.

`step_checkpoint`, `budget_reservation`, `usage_event`, and `turn_operator_entry` reference keel's `currency`; those edges are omitted from the diagram to keep the layout readable. `agent_ops_event` deliberately references the Keel business partner directly because provisioning failures can occur before `agent_tenant` exists. The durable checkpoint precedes cache refresh and queue acknowledgement, and `step_idempotency` makes at-least-once delivery replay-safe. `step_loop_entry` is the append-only journal of an `L` (tool loop) step: each model decision and tool observation is one numbered entry whose body lives in object storage, so a redelivered or resumed loop replays it instead of repeating a decision or an effect. `agent_run_partner_uq` and `agent_alert_partner_uq (partner_id, id)` are unique, like `work_item_id_tenant_uq`, so a child table of a run, an alert, or a work item pins its tenant in a composite foreign key.

Create `conversation_turn` before calling `BudgetLedger.Reserve`; the ledger enforces this order and the foreign key preserves it. `budget_reservation` is an attempt lease. A nonterminal turn may replace an expired attempt after fencing it; live attempts replay idempotently. Settlement records actual usage even above the grant, so overruns remain in the tenant window. `BudgetLedger` owns reserve, settle, release, and bounded expiry. Each turn hold is charged to the turn's agent in `principal_kind` and `principal_id`, and a person's hold for a tool call in a turn they operate to that person; the unique `budget_reservation_request_attempt_uq (partner_id, request_id, principal_kind, attempt_no)` numbers each kind's attempts apart, and the ledger's turn lookup reads only the agent's. A release budget — per turn, rolling window, or calendar day or month, with a frozen currency exponent — is enforced against the agent's settled and live holds in the current period, measured by the database clock, which the `budget_reservation_principal_ix` index on principal, status, and `settled_at` serves.

`turn_queue` is the durable, shuffle-sharded turn queue: the partition is derived from tenant and conversation so a conversation's turns stay ordered, `request_id` is unique per tenant so redelivery deduplicates, and `lease_token` with `lease_until` fences a worker's claim against a reclaimer. A claim also waits while any earlier turn of the conversation, by `turn_no`, is queued, running, streaming, suspended, held, or operated, so the durable turn number, not queue time, orders a conversation. `acting_context` carries who the turn acts as — principal, authority chain, delegation bounds, work item — as references and bounds, never a credential. A delivery is requeued only when its turn is queued again — resumed after approval, released from a hold, handed back by a person, or woken by a cancellation — whether it was acknowledged or is still leased by a worker that found the turn parked; that is how such a turn returns to a worker. `conversation_turn.cancel_requested_at` is the durable cancellation request a worker polls.

`conversation_turn.fence` is the epoch of the turn's owner: every acquisition and ownership transition increments it, and every runtime write checks it ([persistence](persistence.md#turn-fence)); the check `conversation_turn_fence_ck` keeps it non-negative. `turn_status` `H` (held) is a non-terminal status no worker runs, and `O` (operated) one a person holds under a lease. `hold_requested_at` and `hold_reason` are a pending request that a running turn hold at its next durable checkpoint, both set or both null (`conversation_turn_hold_request_ck`); `hold_code` and `held_at` are set exactly while the turn is `H` or `O` (`conversation_turn_held_code_ck`, `conversation_turn_held_at_ck`). `holder_kind` and `holder_id` name the person who operates the turn: both set or both null (`conversation_turn_holder_ck`), set in `O`, and allowed only in `O` or `C`, where they name the person who finished it (`conversation_turn_operated_ck`). `hold_until`, from the store clock, ends the operator's lease and is set exactly in `O` (`conversation_turn_hold_until_ck`); `conversation_turn_hold_ix (status_code, hold_until)` serves the lapse sweeper. `hold_code` is `C` (held at a checkpoint on request), `A` (held because its agent was suspended), `P` (preempted by an operator), `U` (held on a call whose outcome is unknown), or `E` (held on a working set that is conflicted or lacks required evidence), checked by `conversation_turn_hold_code_ck`; the `runtime` seed registers the code list `turn_hold_code` beside `turn_queue_status` and `agent_run_status` as keel constants.

`turn_call_outcome` records every non-read-only call of a tool-loop step before it leaves, keyed by the turn, the execution step, and the model's call id, with real foreign keys to the turn-scoped `step_idempotency` row and the `tool_version` it called ([persistence](persistence.md#call-outcomes)). `status_code` is `I` (in flight), `A` (accepted asynchronously), `C` (completed), `F` (failed), or `U` (unknown), keel constant list `turn_call_outcome_status`; `resolution_code` is `G` (gateway), `W` (late worker report), `E` (effect observation), `L` (outcome lookup), `T` (attestation), or `M` (MCP confirmation), list `turn_call_resolution`; and `origin_code` is `A` (the agent's loop) or `O` (a person operating the turn), list `turn_call_origin`. Checks keep a resolution, `resolved_at`, and `resolved_fence` set exactly on `C` and `F`, a resolver and note on `T`, `deadline_at >= dispatched_at`, positive fences, the uri and digest pairs, and a result object on `A`. `dispatch_fence` is the turn fence the call was last sent under, and only that worker may report it late; `deadline_at`, from the store clock, is when the call can no longer be in flight. The unique `turn_call_outcome_key_uq (partner_id, idempotency_key)` keeps one key from naming two effects, `turn_call_outcome_turn_ix (partner_id, request_id, status_code)` serves the release gate and turn reads, and `turn_call_outcome_due_ix (status_code, deadline_at)` is there for reconciliation by deadline. `turn_call_attestation` holds one row per person attesting an open call, `outcome_code` `C` or `F` (list `turn_call_attested`) with a non-empty note and optional evidence; the call settles `T` once the required number of distinct people agree.

`turn_operator_entry` is the append-only record of what a person did in a turn they operated ([persistence](persistence.md#turn-fence)), keyed by the turn, the fence it was made under, and `entry_no`, which also numbers the turn's entries uniquely (`turn_operator_entry_turn_uq`). `kind_code` is `N` (note), `T` (tool call), `Y` (reply), `W` (withdrawal), or `H` (handback instruction), list `turn_operator_entry_kind`. `step_no` is the step that takes the entry, `execution_step_id` that step once it had started (a nullable foreign key `step_operator_entries` to `step_idempotency`), and `after_entry_no` its journal length at the hold, 0 without a step. The body lives in object storage (`entry_uri`, `entry_digest`). Only a tool call carries usage — tokens, tool calls, searches, and `cost_minor_units` in `currency_code`, whose exponent is read from `currency` — and it always names its currency (`turn_operator_entry_spend_ck`).

`conversation_turn.working_set_code` is the assurance of the turn's latest compiled working set ([engineering reference](engineering-reference.md#working-set)), null when the runtime composes no working set compiler: `V` (verified), `B` (bounded by its token budget), `C` (conflicted), `I` (insufficient evidence), or `U` (unverified), list `working_set_assurance`, checked by `conversation_turn_working_set_code_ck`. `turn_working_set_item` keeps every candidate id that compilation considered, `selected` into the model's context or excluded from it, so context the turn left out stays in the evidence plane; the foreign key `conversation_turn_working_set_items` ties the rows to the turn. Each compilation replaces the turn's rows and code in one transaction opened by the owner's fenced write of the code, so a resumed turn records what it compiled last and a fenced-out worker records nothing.

`turn_dead_letter` retains terminally failed turns with their reason and attempt count for investigation or replay.

## Platform release safety and audit

```mermaid
erDiagram
    platform_rollout }o--|| tenant_ring : ring_platform_rollouts
    rollout_status ||--o{ platform_rollout : status_platform_rollouts

    platform_rollout }o--|| platform_release : platform_rollouts
    contract_test_run }o--|| platform_release : contract_test_runs
    release_bundle |o--|| platform_release : release_bundles
    release_bundle }o--|| platform_release : rollback_target_release_bundles

    contract_test_result }|--|| contract_test_run : contract_test_results
    contract_test_case ||--o{ contract_test_result : case_test_results
    agent_version ||--o{ contract_test_case : contract_test_cases

    tenant_ring ||--o{ tenant_ring_member : ring_members
    tenant_ring_member |o--|| agent_tenant : tenant_ring_members
    agent_tenant ||--o{ audit_event : audit_events
    platform_release ||--o| platform_rollout_state : platform_rollout_states
    rollout_stage ||--o{ platform_rollout_state : stage_platform_rollout_states
    tenant_ring ||--o{ platform_rollout_state : ring_platform_rollout_states
    platform_rollout_state ||--o{ platform_rollout_transition : platform_rollout_transitions
    platform_rollout_state ||--o{ platform_rollout_bypass : platform_rollout_bypasses

    agent_tenant {
        bigint partner_id PK,FK
    }
    agent_version {
        bigint partner_id PK
        varchar agent_id PK
        varchar agent_version PK
    }
    tenant_ring {
        varchar ring_code PK
        smallint rollout_order UK
    }
    tenant_ring_member {
        bigint partner_id PK,FK
        varchar ring_code FK
    }
    platform_release {
        varchar platform_version PK
        char artifact_digest
    }
    platform_rollout {
        varchar platform_version PK,FK
        varchar ring_code PK,FK
        smallint traffic_percentage
        char status_code FK
    }
    rollout_status {
        char code PK
        boolean is_terminal
    }
    contract_test_case {
        bigint partner_id PK,FK
        varchar test_case_id PK
        varchar agent_id FK
        varchar agent_version FK
        text input_uri
    }
    contract_test_run {
        bigint id PK
        varchar platform_version FK
    }
    contract_test_result {
        bigint run_id PK,FK
        bigint partner_id PK,FK
        varchar test_case_id PK,FK
        boolean passed
    }
    audit_event {
        bigint id PK
        bigint partner_id FK
        varchar category
        text payload_uri
    }
    rollout_stage {
        char code PK
        smallint stage_order UK
        boolean is_live
        boolean is_terminal
    }
    platform_rollout_state {
        varchar platform_version PK,FK
        char stage_code FK
        varchar ring_code FK
        smallint traffic_percentage
        bigint generation
        boolean paused
        text pause_reason
        timestamp stage_started_at
        bigint min_samples
        int min_duration_ms
        int consecutive_breaches
        int consecutive_healthy
        varchar lease_owner
        timestamp lease_until
    }
    platform_rollout_transition {
        bigint id PK
        varchar platform_version FK
        char from_stage_code FK
        char to_stage_code FK
        bigint from_generation
        varchar actor
        text reason
        timestamp occurred_at
    }
    platform_rollout_bypass {
        bigint id PK
        varchar platform_version FK
        char stage_code FK
        varchar bypass_scope
        text reason
        varchar requested_by
        varchar approved_by
        timestamp expires_at
    }
    release_bundle {
        varchar platform_version PK,FK
        char bundle_digest
        text signature
        varchar signer_key_id
        varchar rollback_target FK
        text content
    }
```

Agent canaries in `agent_deployment` remain independent from platform rings in `platform_rollout`. Compatibility results, rollout health, and redacted audit events provide the evidence required to advance or restore a release.

### Version pins and per-conversation release identity

```mermaid
erDiagram
    agent_version ||--o{ agent_version_pin : agent_version_pins
    agent_version_pin ||--o| agent_version_pin_assignment : version_pin_assignments
    organization_assignment ||--o{ agent_version_pin_assignment : assignment_version_pins
    agent_version ||--o{ experiment_cohort : experiment_cohorts
    agent_version ||--o{ agent_pilot_member : agent_version_pilot_members
    agent_conversation ||--o| conversation_release : conversation_releases
    platform_release ||--o{ conversation_release : platform_conversation_releases

    agent_version {
        bigint partner_id PK
        varchar agent_id PK
        varchar agent_version PK
    }
    agent_conversation {
        bigint partner_id PK
        varchar conversation_id PK
        varchar agent_version FK
    }
    platform_release {
        varchar platform_version PK
    }
    agent_version_pin {
        bigint id PK
        bigint partner_id FK
        varchar agent_id FK
        varchar agent_version FK
        char scope_code
        varchar region
        text reason
        varchar owner
        varchar approved_by
        text signature
        text compatible_policy_versions
        text compatible_index_versions
        timestamp effective_at
        timestamp expires_at
    }
    organization_assignment {
        bigint partner_id PK
        bigint id PK
    }
    agent_version_pin_assignment {
        bigint pin_id PK,FK
        bigint partner_id FK
        bigint assignment_id FK
    }
    experiment_cohort {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar experiment_id PK
        varchar agent_version FK
        smallint percentage
        varchar salt
    }
    agent_pilot_member {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        char subject_kind PK
        varchar subject_id PK
        timestamp begda PK
        timestamp endda
        varchar agent_version FK
        varchar reason
        varchar added_by_id
    }
    conversation_release {
        bigint partner_id PK,FK
        varchar conversation_id PK,FK
        varchar platform_version FK
        timestamp resolved_at
    }
```

A conversation carries two independent identities: `agent_conversation.agent_version` for the tenant's agent and `conversation_release.platform_version` for the platform release it was created on. Both are resolved once at session creation and read, never re-resolved, on later turns, so a rollback of either control changes new assignments only.

### Rollout state, pins, and release identity

`platform_release` remains the deployable artifact identity and `platform_rollout` the per-ring traffic row. `platform_rollout_state` adds the controller's own state: current stage, traffic share, stage minimums, pause reason, a monotonic `generation` every transition compare-and-swaps against, and the row lease (`lease_owner`, `lease_until`) that stops two controllers from advancing the same release. `platform_rollout_transition` is the audited history of those moves and `platform_rollout_bypass` records scoped, approved, expiring exceptions.

`release_bundle` records what a platform release certifies — model and provider version, tokenizer, runtime, decoding defaults, prompt, embedding and reranker with index generation, tools, safety policy, migration set, residency policy, provenance, compatibility constraints, and rollback target — under a digest and signature. Nothing routes on the bundle; it exists so "roll back to the previous release" names exactly what it restores.

Agent-version and platform-release identity stay separate. `agent_version_pin` holds compliance (`C`), tenant (`T`), and assignment (`A`) pins with effective and expiry dates, owner, approval, and the policy and index versions each pin is compatible with; an assignment pin, and only one, has an `agent_version_pin_assignment` row, in the `enterprise_release` module, referencing the stored Charter `organization_assignment` whose conversations it serves; `experiment_cohort` holds the stable-hash cohort assignment. `agent_pilot_member` serves one release to a listed person (`subject_kind` `P`, a `user_account` id) or a product position (`O`, an opaque reference), apart from hash cohorts; it is effective-dated with who added it and why, and a partial unique index keeps one open membership per subject and agent. Resolution precedence is compliance pin, tenant pin, the pin of the assignment the conversation names, pilot, experiment cohort, then the canary/stable split; a person's own membership wins over a position's, and a release still named by a membership in force is retained by garbage collection. A conversation persists both identities: `agent_conversation.agent_version` for the agent and `conversation_release.platform_version` for the release it was created on, so a rollback changes new assignments only and live conversations drain on what they started with.

### Quality evaluation

The `evaluation` group holds the evidence a rollout gate consumes.

#### Golden datasets and review

```mermaid
erDiagram
    knowledge_base ||--o{ golden_query : knowledge_base_golden_queries
    agent_profile ||--o| agent_golden_set : agent_golden_sets
    agent_profile |o--o{ golden_set : agent_owned_golden_sets
    agent_tenant ||--o{ golden_set : golden_sets
    agent_golden_set }o--|| golden_set : golden_set_agents
    golden_set ||--o{ golden_set_version : golden_set_versions
    golden_set ||--o{ golden_case : golden_cases
    approval_risk_tier ||--o{ golden_case : risk_tier_golden_cases
    golden_case ||--o{ golden_case_turn : golden_case_turns
    golden_case ||--o{ golden_case_tool : golden_case_tools
    golden_case ||--o{ golden_case_evidence : golden_case_evidence_ids
    golden_set_version ||--o{ golden_query : golden_queries
    golden_set_version ||--o{ golden_example : golden_examples
    agent_tenant ||--o{ evaluation_sample : evaluation_samples
    evaluation_sample }o--|| agent_version : agent_evaluation_samples
    agent_version ||--o{ human_review_item : agent_version_human_review_items
    conversation_turn ||--o| human_review_item : turn_human_review_items
    golden_set |o--o{ human_review_item : promoted_set_human_review_items
    human_review_item |o--o{ golden_case : review_item_golden_cases

    agent_tenant {
        bigint partner_id PK,FK
    }
    agent_profile {
        bigint partner_id PK
        varchar agent_id PK
    }
    agent_version {
        bigint partner_id PK
        varchar agent_id PK
        varchar agent_version PK
    }
    knowledge_base {
        bigint partner_id PK,FK
        varchar knowledge_base_id PK
    }
    conversation_turn {
        bigint partner_id PK
        varchar conversation_id PK
        bigint turn_no PK
    }
    golden_set {
        bigint partner_id PK,FK
        varchar golden_set_id PK
        varchar name
        bigint working_revision
        varchar owner_agent_id FK
    }
    golden_case {
        bigint partner_id PK,FK
        varchar golden_set_id PK,FK
        varchar case_id PK
        varchar scope_code
        text input_text
        text expected_behavior
        varchar rubric_ref
        varchar risk_tier_code FK
        bigint review_item_id FK
        boolean execution_expected
    }
    golden_case_turn {
        bigint partner_id PK,FK
        varchar golden_set_id PK,FK
        varchar case_id PK,FK
        int turn_no PK
        text input_text
    }
    golden_case_tool {
        bigint partner_id PK,FK
        varchar golden_set_id PK,FK
        varchar case_id PK,FK
        varchar tool_id PK
        text output_json
        boolean is_error
    }
    golden_case_evidence {
        bigint partner_id PK,FK
        varchar golden_set_id PK,FK
        varchar case_id PK,FK
        char role_code PK
        varchar evidence_id PK
    }
    agent_golden_set {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        varchar golden_set_id FK
    }
    golden_set_version {
        bigint partner_id PK,FK
        varchar golden_set_id PK,FK
        bigint set_version PK
        char dataset_revision
        int example_count
        timestamp frozen_at
    }
    golden_example {
        bigint partner_id PK,FK
        varchar golden_set_id PK,FK
        bigint set_version PK,FK
        varchar example_id PK
        varchar scope_code
        varchar provenance
        varchar consent_class
        varchar retention_class
        varchar approval_risk_tier
        varchar domain_code
        varchar language_code
        text payload_uri
        char payload_digest
        varchar script_uri
        char script_digest
        text required_evidence_ids
        text controlling_authority_ids
        boolean execution_expected
    }
    golden_query {
        bigint partner_id PK,FK
        varchar golden_set_id PK,FK
        bigint set_version PK,FK
        varchar query_id PK
        varchar scope_code
        varchar knowledge_base_id FK
        text query_text
        varchar principal
        text entitlements
        text expected_document_ids
        boolean expect_abstention
    }
    human_review_item {
        bigint id PK
        bigint partner_id FK
        varchar agent_id FK
        varchar agent_version FK
        char source_code
        varchar risk_tier
        varchar conversation_id FK
        bigint turn_no FK
        char status_code
        smallint score
        char verdict_code
        text expected_behavior
        varchar reviewer_kind
        varchar reviewer_id
        varchar promoted_set_id FK
        varchar promoted_case_id
    }
    evaluation_sample {
        bigint partner_id PK,FK
        varchar sample_id PK
        varchar request_id
        varchar agent_id FK
        varchar agent_version FK
        int risk_bp
        int uncertainty_bp
        boolean redacted
        text payload_uri
        char payload_digest
        varchar retention_class
        timestamp expires_at
    }
```

#### Evaluation runs and comparisons

```mermaid
erDiagram
    agent_version |o--o{ evaluation_run_subject : release_evaluation_run_subjects
    agent_skill_binding |o--o{ evaluation_run_subject : skill_binding_evaluation_run_subjects
    agent_version ||--o{ evaluation_manifest : candidate_evaluation_manifests
    agent_version ||--o{ evaluation_manifest : baseline_evaluation_manifests
    evaluation_manifest |o--o{ evaluation_run : evaluation_runs
    golden_set_version |o--o{ evaluation_run : golden_set_version_evaluation_runs
    golden_set_version ||--o{ evaluation_manifest : evaluation_manifests
    evaluation_run_subject }o--|| model_definition : model_evaluation_run_subjects
    evaluation_run ||--o{ evaluation_comparison : evaluation_comparisons
    evaluation_run ||--o{ evaluation_result : evaluation_results
    evaluation_run ||--o{ evaluation_run_subject : evaluation_run_subjects
    golden_set_version ||--o{ evaluation_baseline : golden_set_version_baselines
    evaluation_baseline ||--o{ evaluation_baseline_output : evaluation_baseline_outputs
    evaluation_baseline |o--o{ evaluation_run_subject : baseline_evaluation_run_subjects
    evaluation_comparison }o--|| golden_example : example_evaluation_comparisons
    evaluation_result }o--|| golden_example : example_evaluation_results
    evaluation_baseline_output }o--|| golden_example : example_baseline_outputs

    golden_set_version {
        bigint partner_id PK
        varchar golden_set_id PK
        bigint set_version PK
    }
    golden_example {
        bigint partner_id PK
        varchar golden_set_id PK
        bigint set_version PK
        varchar example_id PK
    }
    agent_version {
        bigint partner_id PK
        varchar agent_id PK
        varchar agent_version PK
    }
    agent_skill_binding {
        bigint partner_id PK
        varchar agent_id PK
        varchar agent_version PK
        varchar skill_id PK
    }
    model_definition {
        varchar provider_id PK
        varchar model_id PK
    }
    evaluation_manifest {
        char manifest_id PK
        bigint partner_id FK
        varchar agent_id FK
        varchar candidate_agent_version FK
        varchar baseline_agent_version FK
        varchar golden_set_id FK
        bigint golden_set_version FK
        char dataset_revision
        varchar safety_policy_version
        text manifest_json
    }
    evaluation_run {
        bigint id PK
        bigint partner_id FK
        char manifest_id FK
        varchar agent_id FK
        varchar golden_set_id FK
        bigint set_version FK
        varchar scope_code
        char status_code
        bigint lease_token
        timestamp lease_until
        int attempt
        bigint sample_count
        bigint cost_minor_units
        char currency_code FK
    }
    evaluation_run_subject {
        bigint run_id PK,FK
        char role_code PK
        bigint partner_id FK
        char subject_code
        varchar agent_id FK
        varchar agent_version FK
        char definition_digest
        text definition_json
        text settings_json
        bigint baseline_id FK
        varchar provider_id FK
        varchar model_id FK
        varchar omitted_skill_id FK
    }
    evaluation_result {
        bigint run_id PK,FK
        varchar example_id PK,FK
        char role_code PK
        text scores
        int latency_ms
        bigint cost_minor_units
        bigint evaluator_input_tokens
        bigint evaluator_output_tokens
        bigint evaluator_cost_minor_units
        char currency_code FK
        boolean needs_human_review
        varchar output_uri
        char output_digest
        varchar trajectory_uri
        char trajectory_digest
    }
    evaluation_baseline {
        bigint id PK
        bigint partner_id FK
        varchar golden_set_id FK
        bigint set_version FK
        varchar name
        varchar scope_code
        int example_count
        char content_digest
        varchar recorded_by_kind
        varchar recorded_by_id
    }
    evaluation_baseline_output {
        bigint baseline_id PK,FK
        varchar example_id PK,FK
        bigint partner_id FK
        varchar golden_set_id FK
        bigint set_version FK
        varchar output_uri
        char output_digest
    }
    evaluation_comparison {
        bigint run_id PK,FK
        varchar example_id PK,FK
        bigint partner_id FK
        varchar golden_set_id FK
        bigint set_version FK
        char verdict_code
        numeric confidence
        varchar evaluator_kind
        varchar evaluator_version
        char input_digest
        bigint evaluator_cost_minor_units
        char currency_code FK
        varchar reason
    }
```

#### Gate decisions

```mermaid
erDiagram
    evaluation_manifest ||--o{ gate_decision : gate_decisions
    gate_decision }o--|| platform_release : platform_gate_decisions
    agent_profile ||--o{ agent_gate_decision : agent_gate_decisions
    agent_version |o--o{ agent_gate_decision : base_version_gate_decisions
    golden_set_version |o--o{ agent_gate_decision : golden_set_version_gate_decisions
    agent_gate_decision ||--o{ agent_gate_decision_run : agent_gate_decision_runs
    evaluation_run ||--o{ agent_gate_decision_run : evaluation_run_gate_decisions

    evaluation_manifest {
        char manifest_id PK
    }
    platform_release {
        varchar platform_version PK
    }
    agent_profile {
        bigint partner_id PK
        varchar agent_id PK
    }
    agent_version {
        bigint partner_id PK
        varchar agent_id PK
        varchar agent_version PK
    }
    golden_set_version {
        bigint partner_id PK
        varchar golden_set_id PK
        bigint set_version PK
    }
    evaluation_run {
        bigint id PK
    }
    gate_decision {
        char decision_id PK
        bigint partner_id FK
        char manifest_id FK
        varchar platform_version FK
        char verdict_code
        int confidence_bp
        text decision_json
        text signature_hex
        varchar signer_key_id
        timestamp expires_at
        timestamp telemetry_fresh_at
    }
    agent_gate_decision {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        char definition_digest PK
        char verdict_code
        varchar reason
        char policy_digest
        text policy_json
        char inputs_digest
        varchar base_version FK
        varchar golden_set_id FK
        bigint set_version FK
        varchar decided_by_kind
        varchar decided_by_id
    }
    agent_gate_decision_run {
        bigint partner_id PK,FK
        varchar agent_id PK,FK
        char definition_digest PK,FK
        bigint run_id PK,FK
        char role_code PK
        int score_bp
        int sample_count
        int skipped_count
        int critical_count
    }
```
 `evaluation_manifest` is content-addressed over the candidate and baseline component versions, dataset revision, evaluator versions, and safety policy. `golden_set`, `golden_set_version`, `golden_example`, and `golden_query` carry versioned truth with provenance, consent and retention class, risk tier, and slices, and a scope column that keeps hidden gate examples out of the dev scope. `evaluation_run` and `evaluation_result` store per-example outcomes with minor-unit cost, `gate_decision` stores the signed, expiring platform verdict, and `evaluation_sample` the policy-bounded production samples whose payloads are sealed in object storage.

Studio authors an agent's cases in `golden_case`, the editable working copy of a golden set; `golden_set.working_revision` guards every edit and freeze, and a freeze snapshots the cases into the next immutable `golden_set_version` and its `golden_example` rows. A scripted case keeps its follow-up turns in `golden_case_turn` (`turn_no` from 2; turn 1 is the case input) and the sandboxed response every call of one tool gets in `golden_case_tool`: JSON `output_json`, or `is_error` with no output. `tool_id` is the id calls name, with no foreign key, since a script may answer a tool the registry does not hold. A freeze stores each scripted case's canonical script in object storage and names it from the example (`golden_example.script_uri`, `script_digest`); an unscripted example has neither. `golden_case_evidence` labels the evidence (`role_code` `E`) and controlling-authority (`A`) ids a case's decision needs to reach the model, with no foreign key, since an id may name a document, chunk, or resource another system holds, and `golden_case.execution_expected` whether a mutating tool call is expected (null is unlabeled); a freeze copies them into the immutable `golden_example.required_evidence_ids` and `controlling_authority_ids` (JSON arrays, like `reviews`) and `execution_expected`. `agent_golden_set` names the one set an agent uses, and `golden_set.owner_agent_id` the agent whose editors may share a Studio-made set; a null owner marks a set the product owns. An `evaluation_run` either executes an `evaluation_manifest` or is a queued agent evaluation of one golden set version (`agent_id`, `golden_set_id`, `set_version`), claimed and leased by the evaluation worker through `lease_token`, `lease_until`, and `attempt`. `evaluation_run_subject` pins what each arm of an agent evaluation executes: a draft frozen as publication would freeze it (`definition_json`, with its frozen settings in `settings_json`, so the draft runs under its own `limits`) or a release (`agent_version`, whose settings its `effective_agent_release` row holds), both by `definition_digest`. Every executed case's trajectory is stored in object storage and named from its result (`evaluation_result.trajectory_uri`, `trajectory_digest`), null when the case produced none. `evaluation_result` keeps a model judge's spend (`evaluator_input_tokens`, `evaluator_output_tokens`, `evaluator_cost_minor_units`, in the row's `currency_code`) apart from the subject's own; the run's totals and cost ceiling include both.

A comparison is an `evaluation_run` with two `evaluation_run_subject` rows: role `B` (baseline) is arm a and `C` (candidate) arm b. Either arm may be a draft (`subject_code` `D`), which `provider_id` and `model_id` may pin to another text model, or a release (`R`), which `omitted_skill_id` may replay without one skill it binds, a foreign key to that `agent_skill_binding`; arm a may instead be an `evaluation_baseline` (`B`), which then carries no `definition_digest`, and arm b the control (`W`) of arm a's release, pinned like a release. Each arm's answer to an example is an `evaluation_result` whose stored output `output_uri` and `output_digest` name, and `evaluation_comparison` holds the pairwise verdict per example (`verdict_code` `A` for arm a, `B` for arm b, or `T` for a tie, or a `reason` when judging failed) with the judge's spend. `evaluation_baseline` is an immutable, named set of human reference outputs for every example of one golden set version visible in its scope, each an `evaluation_baseline_output` in object storage; `content_digest` covers the example ids and output digests.

`agent_gate_decision` is the Studio evaluation gate's verdict on one definition digest of an agent: `P` (pass), `F` (fail), or `O` (override), the canonical gate applied (`policy_json`, `policy_digest`), the active release regression is measured against (`base_version`), and the golden set version decided on. `inputs_digest` lets an evaluation of unchanged inputs replay the decision, and a later decision for the digest replaces it. `agent_gate_decision_run` lists the completed runs it read, role `C` (candidate) for the decided digest and `B` (baseline) for the active release, with each run's score in basis points, sample count, and critical failures.

`human_review_item` is the production review queue: one row per completed turn (`conversation_id`, `turn_no`), sampled (`S`) or rated low (`F`, feedback), keyed to the release that answered. Rows hold references only; turn content stays in object storage, and who rated a turn stays in `turn_feedback`. A reviewer grades (`score` 1 to 5, `verdict_code` `P` (pass) or `F` (fail), `notes`, `expected_behavior`) or dismisses a pending item; `status_code` moves from `P` (pending) to `G` (graded) or `D` (dismissed), and a graded item may be promoted (`M`) into a dev `golden_case`, which names it through `review_item_id`. The `evaluation` seed registers the code lists `gate_decision_verdict`, `gate_decision_run_role`, `review_source`, `review_status`, `review_verdict`, `evaluation_comparison_verdict`, `evaluation_run_status`, `evaluation_role`, `evaluation_subject`, `golden_scope`, and `rollout_health_verdict` as keel constants.

## Scout table inventory

Tables are grouped by the schema module that owns them. A downstream generates only the modules its product uses; see the profile table in the [engineering reference](engineering-reference.md#generate-dialect-specific-ddl).

| Module | Tables |
|---|---|
| `catalog` | `priority_class`, `turn_status`, `idempotency_status`, `reservation_status`, `rollout_status`, `usage_category`, `config_scope_kind`, `config_resource_kind`, `audit_decision_outcome`, `approval_status`, `approval_risk_tier`, `agent_state`, `mcp_confirmation_status`, `release_activation_state` |
| `tenancy` | `agent_tenant`, `tenant_runtime_policy`, `tenant_current_policy`, `tenant_quota` |
| `prompt` | `prompt_section`, `prompt_baseline` |
| `model` | `model_provider`, `model_definition`, `model_capability`, `model_route`, `model_price`, `tenant_model_access` |
| `agent` | `agent_type`, `agent_type_version`, `agent_capability_package`, `agent_type_capability`, `agent_profile`, `guardrail_config`, `safety_event`, `agent_draft`, `agent_governance`, `agent_draft_guardrail`, `agent_alias`, `agent_studio_event`, `agent_create_request`, `agent_template_catalog`, `agent_template_catalog_version`, `agent_template`, `agent_template_version`, `agent_template_publication`, `agent_draft_origin`, `agent_version`, `agent_deployment`, `agent_release_activation`, `agent_version_quarantine`, `agent_publish_review`, `agent_draft_comment`, `agent_alert`, `agent_health_state` |
| `tool` | `tool_profile`, `tool_version`, `tool_egress_rule`, `agent_tool_binding`, `tool_credential_binding` |
| `execution_graph` | `execution_graph`, `execution_step`, `execution_graph_entry`, `execution_transition` |
| `knowledge` | `knowledge_base`, `knowledge_base_version`, `knowledge_document`, `knowledge_chunk`, `agent_knowledge_binding`, `agent_knowledge_document`, `knowledge_document_manifest`, `knowledge_base_alias`, `knowledge_source_event` |
| `knowledge_vector` | `knowledge_chunk_vector` |
| `runtime` | `agent_conversation`, `conversation_turn`, `conversation_turn_detail`, `step_checkpoint`, `session_snapshot`, `step_idempotency`, `step_loop_entry`, `turn_call_outcome`, `turn_call_attestation`, `turn_operator_entry`, `turn_working_set_item`, `turn_queue`, `turn_dead_letter`, `budget_reservation`, `usage_event`, `turn_feedback`, `agent_run`, `agent_ops_event`, `agent_work_item` |
| `release` | `rollout_stage`, `platform_release`, `release_bundle`, `tenant_ring`, `tenant_ring_member`, `contract_test_case`, `contract_test_run`, `contract_test_result`, `platform_rollout`, `platform_rollout_state`, `platform_rollout_transition`, `platform_rollout_bypass`, `agent_version_pin`, `experiment_cohort`, `agent_pilot_member`, `conversation_release` |
| `evaluation` | `golden_set`, `human_review_item`, `golden_set_version`, `golden_case`, `agent_golden_set`, `golden_example`, `golden_query`, `evaluation_baseline`, `evaluation_baseline_output`, `evaluation_manifest`, `evaluation_run`, `evaluation_run_subject`, `evaluation_result`, `gate_decision`, `evaluation_sample`, `agent_gate_decision`, `agent_gate_decision_run`, `evaluation_comparison`, `golden_case_turn`, `golden_case_tool`, `golden_case_evidence` |
| `agent_authorization` | `agent_permission`, `delegation_grant` |
| `configuration` | `config_scope`, `config_scope_binding`, `effective_agent_release`, `audit_event`, `platform_restriction_layer`, `platform_current_restriction`, `tenant_restriction_layer`, `tenant_current_restriction` |
| `approval` | `turn_approval_request`, `turn_approval_decision` |
| `mcp_confirmation` | `mcp_confirmation`, `turn_call_confirmation` |
| `memory` | `memory_section`, `agent_memory` |
| `enterprise_configuration` | `config_scope_unit` |
| `enterprise_agent` | `agent_publish_review_exception` |
| `enterprise_release` | `agent_version_pin_assignment` |
| `skill` | `skill_catalog_profile`, `skill_catalog_version`, `skill_catalog_origin`, `skill_catalog_tool`, `skill_catalog_example`, `skill_catalog_requirement`, `skill_profile`, `skill_version`, `skill_tool`, `skill_example`, `skill_requirement`, `skill_file`, `skill_source`, `skill_source_version`, `skill_import_review`, `agent_skill_binding`, `skill_load` |

Every catalog table above is a foreign-key target, so the tables referencing them
cannot accept a row until they hold values — Scout seeds them all. `prompt_section`
is seeded the same way: ids 1-9 are the platform sections (`task`, `tone_of_voice`,
`brand_guidelines`, `target_audience`, `language_style`, `location`,
`sensitive_topics`, `prohibited_content`, `escalation_policy`) and ids up to 100
are reserved, so `prompt_section_seq` starts at 101. Those ids are referenced by
`prompt_baseline` data and by the resource ids of `prompt_section` bindings
(`<section id>/<language>`) — never renumber them.
