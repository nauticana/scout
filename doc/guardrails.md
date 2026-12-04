# Guardrails

`service/guardrail` implements Invariant 8: raw model or tool output never reaches a client, a
destination, or the graph before policy approval.

## Layers

`LayeredEnforcer` composes compiled rule sets. The **baseline** is release-independent operator
policy compiled once at construction. The **platform** and **tenant** layers are the standing
restrictions `EnforcerConfig.Restrictions` reads at each inspection and compiles once per layer
digest; see [restriction layers](governance.md#restriction-layers). The **release** layer is the
tenant's pinned `domain.GuardrailConfig`, compiled per `RulesDigest`; for a Studio release it holds
its type's rules and the agent's own (see [agent rules](#agent-rules-in-studio)). Every layer runs
at every stage, so a later layer can only add hits — it can never disable, weaken, or shadow an earlier
rule of the same id.

Rules are a typed envelope (`domain.GuardrailRuleSet{SchemaVersion, Rules}`); a rule's optional
`reason` says why it exists, and `ViolationError.Reasons` carries those of the blocking rules. `RuleSetCompiler`
validates at publication (`contract.GuardrailRuleCompiler.Validate`) and compiles once per digest at
runtime into a bounded LRU. Publication stores `Digest(rules)` in `guardrail_config.rules_digest`;
runtime recomputes it and fails closed with `domain.ErrValidation` on any mismatch, so a tampered or
truncated envelope can never execute.

Structural kinds are deterministic and implemented here: `max_input_bytes`, `max_output_bytes`,
`json_schema` (tiny subset: type, properties, required, additionalProperties, items, enum, lengths,
ranges, maxItems, maxProperties), `tool_allowlist`, `tool_denylist`, `destination_allowlist`, `exact_phrase`,
`regex` (bounded by a required `max_match_bytes`), `untrusted_content_marker`,
`irreversible_tool_approval`, and `media_allowlist`. Classifier kinds (`pii`, `toxicity`, `malware`, `prompt_injection`,
`jailbreak`) delegate to injected `contract.ClassifierProvider`s, which receive the inspection's
`GuardrailSubject` beside the kind and content; a rule whose provider is missing fails closed with
`domain.ErrDegraded` — never silently skipped.

`media_allowlist` is the only rule that inspects a request's input media (`ModelRequest.Media` and
the media of its messages), which text rules and classifiers cannot read. Its `content_types` lists
exact lowercase types or `image/*` and `video/*`; optional `max_bytes` and `max_seconds` bound each
item and `max_items` the request. It runs at the input stage and fires when any item is unlisted or
over a ceiling. Media is refused unless at least one layer holds a blocking `media_allowlist` rule,
so a release that declares none accepts no media; a replacement rule may only narrow the types and
lower or add ceilings.

`guardrail.ModelClassifier` serves all five kinds with one pinned model through the model gateway. Each
call runs as the subject's tenant and principal under its own request id derived from the subject's, so
the composed gateway admits and attributes it, and budgets it as a call of its own beside the turn's hold.
The model is told the content is data, answers against a schema of a score and verbatim excerpts, and
each excerpt becomes a redaction span at every place it occurs. A verdict off the schema, or an excerpt
not in the content, is `domain.ErrInvalidModelOutput`; a subject without tenant, principal, or request
is `domain.ErrForbidden`. The `agent_guardrail_classifier_*` flags pin its model.

Every rule hit produces a `domain.SafetyEvent` through `contract.SafetyEventSink` and, optionally,
`contract.AuditSink`: rule ids, layer, action, severity, policy and release version, acting principal,
the agent whose release was inspected, request id, and duration. No inspected content, no matched
substring, ever leaves the enforcer. `observability.TableSafetyEventSink.SafetyEvents` pages one
agent's events newest first, at most `MaxSafetyEventPage` (500) at a time.

## Agent rules in Studio

`controlplane.StudioGuardrails` edits an agent's own enforced rules behind its draft revision. The
agent inherits the baseline (as `StudioGuardrails.Baseline` gives it), the platform and tenant
restriction layers, and its type's rules (`AgentTypeDescriptor.Guardrails`). A rule with a new id only
adds hits; one that reuses an inherited id must tighten it, which `guardrail.CheckTightening` proves:
the same kind, every inherited stage, an action (`flag` < `redact` < `block`) and severity (`soft` <
`hard`) at least as strict, and parameters that fire on at least the same content — a lower size cap
or classifier threshold, a subset of allowed tools or hosts, every inherited phrase. Anything it
cannot prove stricter is `domain.ErrAuthorityExceeded`. A loosening save is refused unwritten; own
rules that a later layer change no longer fits are reported as `problem` and refused at publish.

Composed as a definition section and a release writer, it freezes the release's rule set — the type's
rules, each replaced in place by the agent's rule of the same id, then the agent's others — under
section `guardrails`, covered by the definition digest. In the publish transaction it re-checks every
current layer, stores the set as a `guardrail_config` version keyed by its rules digest, and names it
on `agent_version`; a frozen section no writer pinned refuses the publish. A Studio release with no
rules pins the empty set. A release that pins no version, such as one `AgentPublisher` writes, has no
release layer: the baseline and restriction layers alone apply. A restore keeps its source's rules but must still carry every current type
rule. Type rules are not a runtime layer, so their hits are attributed to `release`. Build Studio's
rule compiler with the enforcer's `CompilerConfig`, or Studio may accept rules the runtime refuses.

## Stages

| Stage | Entry point | Notes |
| --- | --- | --- |
| input | `BeforeModel` | instructions and prompt: size, phrases, classifiers |
| output | `AfterModelChunk`, `OpenOutputSession` | prefer the session |
| tool_input | `BeforeTool` | tool allowlist and denylist, destination allowlist, approval gate |
| tool_output | `AfterTool` | schema, classifiers, untrusted fencing |
| retrieval | `InspectRetrieved` | retrieved content is fenced as untrusted |

Tool and retrieved content are wrapped in `<untrusted_content>` … `</untrusted_content>` after all
other rules have run, with embedded closing markers stripped so injected text cannot escape the
fence. `irreversible_tool_approval` consults `contract.ToolApprovalGate` with a `guardrail` ask at high
risk, routed like any other ask (see [approval routing](governance.md#approval-routing)); `pending` and
`denied` both block, and `guardrail.IsPending(err)` distinguishes the resumable case. A rule with
`params.tools` asks only for those tools; one without asks for every tool.

A blocking rule returns `*ViolationError` wrapping `domain.ErrForbidden` and carrying the blocking
rule ids, stage, severity, and policy version. `TerminalFrame` builds the payload-free final
`domain.TurnReply` (`ErrorCode = "guardrail"`) for a stream that must end on policy.

## Matching outside a run

`LayeredEnforcer.Match`, the optional `contract.GuardrailMatcher` capability, reports which rules of a
caller's `domain.GuardrailRuleSet` match a text at one stage, as `domain.GuardrailMatch{RuleID, Action}`
in rule order. It compiles the set with the enforcer's compiler and uses its classifiers, but applies
no baseline, restriction, or release layer, transforms nothing, and records no safety event. The
`tool_input` stage judges a tool call and is refused with `domain.ErrValidation`; a classifier rule
without a provider is `domain.ErrDegraded`.

## Streaming

`AfterModelChunk` sees one frame at a time, so a phrase or bounded regex spanning a chunk boundary
would escape. `OpenOutputSession` returns a `contract.GuardrailOutputSession` that owns the
cross-chunk state: it holds back the last `lookback-1` bytes (the longest phrase or `max_match_bytes`
over both layers), rescans the held tail plus the new bytes, and releases only what can no longer
participate in a future match. On a violation the retained buffer is dropped, the session latches
failed, and every later `Inspect`/`Flush` returns the same error — no unapproved byte is ever
published. `Flush` releases the tail at end of stream; `Close` is idempotent.

### StreamPump adoption (owner: dataplane)

`service/dataplane/stream_pump.go` calls `AfterModelChunk` per frame. To adopt sessions, in `run`:

1. Before the loop, type-assert the enforcer and open a session:
   `if streaming, ok := pump.Guardrails.(contract.StreamingGuardrail); ok { session, err := streaming.OpenOutputSession(ctx, config, domain.GuardrailSubject{TenantID: turn.TenantContext.TenantID, RequestID: turn.RequestID, ConversationID: turn.ConversationID, ReleaseVersion: agentVersion}); if err != nil { return usage, pump.fail(ctx, turn, route, agentVersion, 0, domain.StageGuardrail, err) }; defer session.Close() }`.
2. Replace the `AfterModelChunk` call with `approved, _, err := session.Inspect(ctx, chunk)` and
   collect `approved.Payload` into a `payloads [][]byte`; when `done`, append every non-empty payload
   from `session.Flush(ctx)`.
3. Publish each collected payload with its own `sequence++`, marking only the last one `final` when
   `done`; when `done` and nothing was collected, publish the existing payload-free final frame.
4. Keep the existing `pump.fail(..., domain.StageGuardrail, err)` path: its terminal frame already
   carries `ErrorCode = "guardrail"`, which equals `guardrail.ErrorCodePolicyViolation`.

Held bytes delay TTFT by at most one lookback window; a policy with no phrase or regex output rule
has `lookback == 0` and streams unchanged.

## Composition

```go
compiler, _ := guardrail.NewRuleSetCompiler(guardrail.CompilerConfig{})
enforcer, _ := guardrail.NewLayeredEnforcer(guardrail.EnforcerConfig{
    Baseline:    guardrail.DefaultBaseline(128<<10, 256<<10),
    Compiler:    compiler,
    Classifiers: map[domain.GuardrailRuleKind]contract.ClassifierProvider{domain.GuardrailKindPII: pii},
    Approvals:   approvals,
    Events:      safetyEvents,
    Now:         clock,
})
```

The tool path wires the same enforcer: `GovernedGateway.Guardrails` plus a
`contract.ToolGuardrailConfigResolver`. `BeforeTool` runs after authorization and before egress,
credentials, and transport, so blocked arguments never leave the platform; `AfterTool` runs after
output validation, before `Invoke` returns.
