# Robotelos-agent engineering tasks: the built-in assistant on the platform

> Status: PLAN | 2026-11-25 | Executed in part. The state of every story in the table below was checked against the code and the proof ledger on 2026-11-25 (read, not run).

These are the stories of one line of work: the built-in assistant running on the platform like a customer agent (row R7 of the [roadmap](ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md), plus the parity and declarative-file stories of row R10). The other lines of work have their own task lists, and nothing of them is repeated here:

| Line of work | Task list |
|---|---|
| `react` strategy, agent directory and visibility, the ReAct side of the strategy comparison | [REACT-STRATEGY-TASKS.md](REACT-STRATEGY-TASKS.md) |
| `goal_task` planning improvements, token and call counting, the release capability list (stage 1), Task and Effect persistence | [PLANNING-IMPROVEMENTS-TASKS.md](PLANNING-IMPROVEMENTS-TASKS.md) |
| Measurement, benchmarks, the comparison protocol | [`../measurement-design.md`](../measurement-design.md) |
| The scenario runner and the eval platform (another session) | [PROPOSAL-EVAL-PLATFORM.md](PROPOSAL-EVAL-PLATFORM.md) |

**Status when written (2026-11-21):** "proposed backlog. These stories depend on the staged planning review gate in the implementation plan. Do not treat the presence of a story as approval to start production work." The gate was never closed on paper while work went on.

**Review gate today: open: no production work from these stories** until the owner accepts the rewritten architecture, PRD and authoring contract and the acceptance date is entered in section 3 of the [roadmap](ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md).

## State of the stories on 2026-11-25

The story texts below are the ones of 2026-11-21 with their dated status notes. This table is the current state; where it and a story text differ, the table is right. Ledger ids are rows of [ROBOTELOS-AGENT-PROGRESS.md](ROBOTELOS-AGENT-PROGRESS.md).

| Story | State | Evidence (code or ledger) | What is left, and where it continues |
|---|---|---|---|
| MA-E2E-01 durable barriers in scenario specs | In part | required branches and `obligation_open` in `runtime/internal/evalkit/evals/spec.go`; ledger P07; draft read-back for name and model-version pin only | Receipt, revision and operation/effect criteria as JSON criteria of the runner. The runner is being reworked by the eval platform (ledger E11a to E19a, E19b to E19d): continue there, not here |
| MA-E2E-02 scripted model fixtures | In part | Scenario B runs with only the model scripted (ledger I14; `runtime/internal/models/modelstest`) | A fixture selectable per spec with visible failure on mismatch, exhaustion and unused entries: not verified as built. `evals/cassette.go` exists and is used by a test only; the measurement design plans a replay lane on it |
| MA-API-01 idempotent agent draft command | **Done** | ledger I01; `db/control/migrations/20261122101500_agent_create_command_receipts.sql` | The MCP tool forwards a command id the caller supplies (MA-PARITY-01); the CLI sends none, `apply` is idempotent by name |
| MA-AGENT-01 resume a billing draft goal after model input | **Done in the deterministic lane** | ledger I14 (five tests over the real stack) and E14 (the same Goal across question and answer on the open-slot path); `runtime/controlplane/internal/e2e/authoring_scenario_test.go` | A real model on Scenario B (never run); the capability offered per release instead of per deployment (MA-CAP-01) |
| MA-AGENT-02 status queries outside durable goals | Open | ledger section 3 lists the status query as open; platform reads exist as capabilities (E15) but go through planning | The story as written |
| MA-CAP-01 pin assistant capabilities to a release | Open, **retargeted** | the catalog is code (`runtime/dataplane/capabilities/registry.go`); the release holds no capability list | The "typed versioned graph in PostgreSQL" of the story text is withdrawn. Target: [ADR 0019](../../adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md), stage 1 a list of capability ids in the release (item PI-2 of the planning task list), stage 2 a `Capability` resource (tasks S2-1 to S2-7 there) |
| MA-EFFECT-01 shared effect authority from agent authoring | In part | ledger I02 (idempotent provider, `UNKNOWN` on a lost response), E16 and E17 (platform writes with a version fence and the person's approval) | Concurrent duplicate and permission-denied cases across the scenarios D, H, I, J, M. Persistence of Task and Effect: [ADR 0026](../../adr/0026-persistence-of-task-and-effect.md), tasks in the planning task list |
| MA-REACT-01 pinned Genkit Go customer reference | Not built, **moved** | `react` is refused at admission (`fleet/agent.go:371, 420`) | [REACT-STRATEGY-TASKS.md](REACT-STRATEGY-TASKS.md). The story's "capability grants" do not apply: under [ADR 0020](../../adr/0020-two-execution-strategies-goal-task-and-react.md) `react` has Skills and MCP tools only |
| MA-REACT-02 compare the ReAct reference with ADK | **Withdrawn** | owner's answer of 2026-11-25: no ADK ([ADR 0021](../../adr/0021-in-process-step-executor-and-the-harness-message-set.md)) | What is compared is `react` against `goal_task`: the measurement design, Part D, and phase I of the ReAct task list |
| MA-GOAL-01 goal revision and effect-preserving replanning | In part, at engine level | `runtime/internal/scenarios/replan_test.go`, `goals/revise_test.go`, `planning/taskplanner/revise_test.go`; ledger E20 to E24 (suspend, resume, several goals) | The assistant scenarios E and G on the real stack |
| MA-UI-01 A2UI obligations through the protocol | In part | approvals as obligation plus surface in `protocol/server/approvals.go` | The authoring form of scenarios B, D, P. The surface holds fixed English labels, which the rule "no natural-language text in code" forbids (removed by planning task 29) |
| MA-VOICE-01 local WebRTC handoff and interruption | In part | voice runs measured on real speech (ledger E02 to E06) | Scenarios L and R as specs with event barriers |
| MA-PARITY-01 strategy and command id through CLI and MCP | **Built** (2026-11-26) | `spec.strategy` in the manifest, `strategy` and `command_id` in the MCP tools, `apply` refuses another `apiVersion`; the tests of the story below | The web UI (`ui/`) has no strategy control; it only keeps the stored strategy |
| MA-DECL-01 to 36 declarative resource files | Not built (new stories, 2026-11-26) | [ROBOTELOS-AGENT-SDK-DESIGN.md](ROBOTELOS-AGENT-SDK-DESIGN.md) section 5.5 | The stories below; MA-DECL-01 first |

## Harness and first vertical slice

### MA-E2E-01 — Add durable barriers to existing scenario specs

**Status:** Partial test-harness increment implemented: optional required
branch and `obligation_open` barriers, plus account-scoped draft read-back
through the public generated REST gateway. The reader uses authenticated
`ListAgents` pagination followed by `GetAgentDraft`, and carries the exact
`model_version_id` returned by the draft. Its trusted test composition pins
the account, API URL, bearer token, and HTTP transport; mismatched scenario
account IDs are rejected before a request. Its gateway test uses a fake API
service; it proves adapter transport and mapping behavior, not PostgreSQL or a
passing Scenario B composition. The public response has no parent model ID or
deployment status: a model-ID expectation cannot pass through this reader, and
the draft marker proves only that the draft endpoint returned a resource.
Durable receipt, goal/task revision,
operation/effect barriers and the real PostgreSQL-backed Scenario B public API
read-back remain open. No production-path claim is made.
Tests cover a missing event, an event whose branch is skipped at the turn
limit, a satisfied branch, an omitted `required` field, an older JSON spec, the
open-obligation criterion through the existing network runner, and generated
gateway pagination/authentication/draft mapping with the API fake.

- **Objective / component:** Extend `runtime/internal/evalkit/evals.Spec` and
  `runtime/internal/evalkit/e2e.Run` for receipt, goal/task revision, obligation,
  operation/effect, and public API read-back barriers.
- **Current references:** `runtime/internal/evalkit/evals/spec.go`, `check.go`;
  `runtime/internal/evalkit/e2e/e2e.go`; current JSON in
  `runtime/internal/evalkit/e2e/testdata/specs/`; `runtime/cmd/robotelos-e2e`.
- **Proposed changes / files:** Add optional JSON fields and evaluators in
  `runtime/internal/evalkit/evals`; implement barrier polling/timeout reporting in
  `runtime/internal/evalkit/e2e`; add focused specs/tests. Preserve all existing keys
  and meanings.
- **Dependencies:** Planning review accepted.
- **Acceptance / tests:** Old corpus decodes unchanged; old assertions still
  pass; new spec fails if message arrives without required durable state or
  independent API evidence. No fixed message-count completion assertion.
- **Completion evidence:** Test report showing corpus compatibility plus a
  deliberately missing receipt/read-back caught by a red assertion.
- **Estimate / risk:** M. Risk: coupling evaluator to private implementation;
  use stable inspector/public API contracts.

### MA-E2E-02 — Add model-boundary scripted fixtures for authoring

- **Objective / component:** Make deterministic planner/interpreter fixtures
  selectable per spec without replacing current test seams.
- **Current references:** `runtime/internal/evalkit`; `runtime/dataplane/e2e_integration_test.go`;
  `runtime/internal/scenarios/fakes.go`; model ports in `runtime/internal`.
- **Proposed changes / files:** Add fixture manifest and model cassette support
  under `runtime/internal/evalkit/evals` or existing testdata; wire through dataplane
  integration setup.
- **Dependencies:** MA-E2E-01; review of structured output contracts.
- **Acceptance / tests:** Fixture scripts model responses only; real goal path,
  database, Control API and capability execution run. Mismatch, exhaustion and
  unused fixture entries fail visibly.
- **Completion evidence:** Repeatable B trace with recorded model call count
  and identical durable assertions.
- **Estimate / risk:** M. Risk: fixture format becomes a second planning API;
  reuse existing structured model contracts.

### MA-API-01 — Verify public idempotent agent draft command

**Status (2026-11-22): done for the Control API contract.** `CreateAgent` takes
an optional `command_id`; the receipt table is written in the same transaction
(`agent_create_command_receipts`, forced row-level security, scoped to account
and subject). PostgreSQL integration tests in `platformapi` pass for: replay,
changed payload (`Aborted`, the platform's conflict code), eight concurrent
retries, rollback leaving no agent, receipt, outbox or audit row, subject
scoping, revoked `agents.read`, and agent deletion. Not covered: a read by
command id (none exists; the provider treats the create itself as its replay).

- **Objective / component:** Verify and, only if needed, extend the existing
  public `Agents/CreateAgent` contract for a draft with an atomic idempotency
  receipt. Do not introduce a parallel agent-create API.
- **Current references:** `runtime/controlplane/agents`; generated
  Control API in `api/`; CLI/MCP adapters; agent authoring integration tests.
- **Proposed changes / files:** Inspect the existing public command first;
  extend only if it lacks stable command identity/receipt or conditional
  behavior. Keep CLI, MCP and API adapter semantics shared; no agent-private
  repository route. Use public `GetDeploymentStatus(account, agent,
  environment)` for the status query in MA-AGENT-02.
- **Dependencies:** Planning review; MA-E2E-01.
- **Acceptance / tests:** Same idempotency key and payload returns same resource
  receipt; changed payload conflicts; transaction rollback stores neither a
  partial resource nor a false receipt; tenant authorization is enforced.
- **Identity / replay:** Persist the authenticated broker subject together with
  tenant/account scope for durable waits. On resume/replay, authenticate that
  subject and check current permission again before revealing state or
  accepting input; persisted authorization is not a transferable grant.
- **Completion evidence:** PostgreSQL integration test through generated
  Control API and independent GET of the created resource.
- **Estimate / risk:** M. Risk: existing API may already meet the contract;
  inventory first and avoid duplicating it.

### MA-AGENT-01 — Resume a billing draft goal after model input

**Note (2026-11-27):** this story belongs to the `goal_task` assistant. The assistant starts as a `react` agent ([ADR 0033](../../adr/0033-robotelos-assistant-starts-as-a-react-agent.md)); this work is the base of the later `goal_task` version (MA-ASSIST-05).

**Status (2026-11-22): partial.** Done and tested: the `agent.create_draft`
provider (`runtime/dataplane/capabilities/agentauthoring`, 88.7% unit coverage)
and its integration tests against the real gRPC Control API on PostgreSQL
(`platformapi/agentauthoring_integration_test.go`): one draft, a replay by the
same key creates no second agent, a lost acknowledgement is UNKNOWN and the
retry is APPLIED with one agent, refusals are NOT_APPLIED. Open: the capability
definition and its release-scoped offer (MA-CAP-01), the engine-role wiring
(Control API address and credential, ADR-MA-009), the Scenario B spec and the
scripted planner, restart while waiting, duplicate answer, and the operation
check in the runner.

- **Objective / component:** Implement the first built-in assistant authoring
  journey using the platform Goal Manager, Task Planner and Behavior Tree.
- **Current references:** `runtime/dataplane/goalagent`; `runtime/dataplane/internal/goals`;
  `runtime/dataplane/planning/taskplanner`; `runtime/dataplane/engine`;
  `runtime/dataplane/goal_path_integration_test.go`;
  `protocol/obligation.go`.
- **Proposed changes / files:** Add the smallest orchestration composition at
  the current dataplane/goal-agent entry point. Ask for model selection, persist
  versioned input obligation, yield, resume same Goal/run, resolve capability,
  invoke MA-API-01 command and report verified draft identity/status.
- **Dependencies:** MA-E2E-02, MA-API-01, capability/release contract review.
- **Acceptance / tests:** B passes through real PostgreSQL/protocol/API; same
  accepted Goal resumes after restart; duplicate answer and lost API response
  do not create duplicate agents; response matches independent public read.
  A durable obligation is subject-bound, scoped to the tenant/account, and
  re-authorized against current permissions at replay.
- **Completion evidence:** Named B scenario report, database receipt and
  resource read-back captured in test output.
- **Estimate / risk:** L. Risks: accidentally introduce a private admin path or
  build generic planner abstractions before scenario need.

### MA-AGENT-02 — Keep simple status queries outside durable goals

- **Objective / component:** Route deployed-agent status question through
  public read capability and avoid creating durable work.
- **Current references:** `runtime/dataplane/goalagent`; capability registry;
  `runtime/controlplane/agents`; `runtime/internal/evalkit/e2e`.
- **Proposed changes / files:** Add minimal query path to the assistant
  composition using same release/authorization resolution; no Goal creation.
- **Dependencies:** MA-E2E-01, MA-AGENT-01 or shared routing contract, release
  capability design.
- **Acceptance / tests:** A returns API-observed deployed status; no Goal,
  Task, Operation or Effect is written; tenant denial and empty result behave
  accurately.
- **Completion evidence:** Scenario A durable-state inspection and public API
  response comparison.
- **Estimate / risk:** S. Risk: overusing planning for a read; keep lightweight
  only while authorization and audit remain enforced.

## Release, capability, and effects

### MA-CAP-01 — Pin assistant capabilities to an immutable release

**Note (2026-11-27):** this story belongs to the `goal_task` assistant. The assistant starts as a `react` agent ([ADR 0033](../../adr/0033-robotelos-assistant-starts-as-a-react-agent.md)); this work is the base of the later `goal_task` version (MA-ASSIST-05).

**Status (2026-11-25): open and retargeted.** The text below is the story of 2026-11-21. Its "typed versioned graph in PostgreSQL" was never specified and is withdrawn; the decision is [ADR 0019](../../adr/0019-capabilities-as-control-plane-resources-and-the-release-capability-list.md) (`goal_task` only): first a list of capability ids in the release, later a `Capability` control-plane resource. Do not implement from the text below; take stage 1 from the planning task list (item PI-2).

- **Objective / component:** Resolve the built-in assistant's semantic
  capabilities through a release-scoped catalog and typed versioned graph in
  PostgreSQL.
- **Current references:** `runtime/dataplane/capabilities/registry.go`;
  `runtime/controlplane/agents`; current SQL migrations and release
  schema; protocol/runtime capability contracts.
- **Proposed changes / files:** Add/extend migrations, repositories and release
  resolution for typed definitions and relationship versions. Separate
  match/applicability from permission and execution. No Go code generation for
  graph extension unless required by a concrete contract.
- **Dependencies:** Planning review and semantic schema/API decision.
- **Acceptance / tests:** Published release resolves stable capability/schema
  versions; changing catalog does not alter admitted work; absent release pin
  follows explicit legacy route; malformed graph references fail closed.
- **Completion evidence:** Migration/integration tests plus A/B resolution
  traces containing release and capability digests.
- **Estimate / risk:** L. Risk: premature ontology engine; store typed
  definitions and relationships only to the reviewed scope.

### MA-EFFECT-01 — Exercise shared effect authority from agent authoring

**Note (2026-11-27):** this story belongs to the `goal_task` assistant. The assistant starts as a `react` agent ([ADR 0033](../../adr/0033-robotelos-assistant-starts-as-a-react-agent.md)); this work is the base of the later `goal_task` version (MA-ASSIST-05).

- **Objective / component:** Make agent-originated external writes use the
  same public effect identity, idempotency, approval and reconciliation rules
  as every other platform agent.
- **Current references:** `runtime/dataplane/engine`; provider contracts in
  `runtime/dataplane/capabilities`; `runtime/internal/evalkit/e2e/effects_test.go`;
  Control API receipts.
- **Proposed changes / files:** Add authoring adapter binding to shared effect
  authority only if current API operation is not already authoritative. Keep
  receipt and operation identity stable across retries.
- **Dependencies:** MA-API-01, MA-CAP-01.
- **Acceptance / tests:** Concurrent duplicate, provider committed/ack lost,
  UNKNOWN/read-back and permission-denied cases never duplicate writes or
  claim unobserved success.
- **Completion evidence:** PostgreSQL/provider integration traces and
  independent resource/effect read-back.
- **Estimate / risk:** L. Risk: confusing API command receipt with proof of
  external business effect; assertions must check both layers.

### MA-REACT-01 — Publish the pinned Genkit Go customer reference

**Status (2026-11-25): not built; moved.** The work is planned in [REACT-STRATEGY-PLAN.md](REACT-STRATEGY-PLAN.md) and listed in [REACT-STRATEGY-TASKS.md](REACT-STRATEGY-TASKS.md). The text below is kept as the story of 2026-11-21. Two of its statements no longer hold: a `react` agent has no "capability grants" (Skills and MCP tools only, ADR 0020), and it does not depend on MA-CAP-01.

- **Objective / component:** Configure a separate customer ReAct example with
  pinned Genkit Go, skills, tools, model and capability grants; preserve shared
  platform APIs/effect authority.
- **Current references:** Agent release/configuration in
  `runtime/controlplane/agents`; Genkit proposal ADR 0009; capability
  registry and public tool/MCP adapter.
- **Proposed changes / files:** Add release example/config and adapter
  integration in the existing supported runtime boundary. Do not move built-in
  assistant planning into ReAct.
- **Dependencies:** MA-CAP-01, MA-EFFECT-01; dependency/license review.
- **Acceptance / tests:** Skills/tools resolve only from pinned release;
  denied/missing pins fail visibly; version upgrade affects only newly
  admitted work; operations still pass public authorization and effect checks.
- **Completion evidence:** Runnable customer fixture and X scenario report.
- **Estimate / risk:** M. Risk: Genkit and ADK version churn; pin dependencies
  and record comparison setup.

### MA-REACT-02 — Compare the ReAct reference with ADK

**Status (2026-11-25): withdrawn.** The owner decided on 2026-11-25 that the engine owns the loop and that neither ADK nor a Genkit loop is used. The comparison that is wanted now is `react` against `goal_task` on the same tasks: [`../measurement-design.md`](../measurement-design.md), Part D, and phase I of the ReAct task list. The text below is kept as a record; do not implement from it.

- **Objective / component:** Produce a bounded evidence-based comparison for
  matched diagnostics tasks, without changing platform architecture.
- **Current references:** MA-REACT-01 and scenario X; existing eval reporting
  in `runtime/internal/evalkit` and `runtime/internal/evalkit/e2e`.
- **Proposed changes / files:** Add comparison manifest/report support or
  checked-in report artifact in the agreed evaluation location.
- **Dependencies:** MA-REACT-01 and stable evaluation prompts/fixtures.
- **Acceptance / tests:** Same task set, permissions, tool data, success
  criteria and budget; report correctness, calls/tokens, latency and failure
  handling. Clearly label non-deterministic real-model results.
- **Completion evidence:** Reproducible command, versions and report.
- **Estimate / risk:** S/M. Risk: invalid conclusions from unequal harnesses;
  compare only matched conditions and claims.

### MA-PARITY-01 — Strategy and command id through the CLI manifest and the MCP tool

**Status (2026-11-26): built.** The `Agent` manifest of `robotelos apply` takes `spec.strategy: goal_task|react`; the MCP tools `create_agent` and `update_agent_draft` take `strategy`, and `create_agent` forwards a `command_id` that the caller supplies (it never makes one up); `apply` refuses every `apiVersion` other than `robotelos.io/v1`, also a missing one. The web UI (`ui/`) has no strategy control: it keeps the strategy a draft holds and cannot choose one.

- **Objective / component:** The execution strategy of an agent (`goal_task` or `react`) can be authored through every surface, as the parity rule of the authoring contract requires ([ROBOTELOS-AGENT-SDK-DESIGN.md](ROBOTELOS-AGENT-SDK-DESIGN.md)); a retried create through the MCP tool is idempotent.
- **Files:** `runtime/cmd/robotelos/platformcmds.go` (manifest key `spec.strategy`), `runtime/cmd/robotelos/resources.go` (`buildApplyAgent`; refuse an `apiVersion` other than `robotelos.io/v1`), `runtime/cmd/robotelos/agentcmds_test.go`; `runtime/internal/mcpapi/agents.go` (tool input `strategy`, `command_id`) and its tests.
- **First failing test:** `TestApplyAgentSendsTheStrategyOfTheManifest` in `runtime/cmd/robotelos` (a manifest with `spec.strategy: react` reaches `CreateAgent` with the enum value; today the strict decoder refuses the key). Then `TestApplyRefusesAnUnknownApiVersion`, `TestTheCreateAgentToolSendsStrategyAndCommandId`, `TestTheSameCommandIdThroughTheToolCreatesOneAgent` (integration, real Control API).
- **Decided by default in the consolidation (the owner may reverse):** the strategy is a scalar key, not an object; `apiVersion: robotelos.io/v1` is the only accepted value; the MCP `create_agent` tool sends a command id, the CLI does not (`apply` is idempotent by name).
- **Dependencies:** none. The visibility key of the manifest and the tool comes with ReAct task 16a, not here.
- **Owner gate:** none.
- **Acceptance / tests:** the parity tests that map every RPC to a CLI command and an MCP tool stay green; an agent authored with `react` through the CLI or the tool is stored with that strategy and is still refused at admission until the ReAct runtime exists (ADR 0020 decision 6).
- **Completion evidence:** the four tests, and a ledger row that replaces "Open: only the proto and API carry it".
- **Estimate / risk:** S. Risk: `spec.strategy` of an `Agent` and `spec.strategy` of an `AgentRollout` (the rollout strategy) are two different things under one key name; the manifest reference must say so.

## Robotelos Assistant (MA-ASSIST)

**Status (2026-11-27): MA-ASSIST-01 is built (files and import test); the others are not built. New stories** of [ADR 0033](../../adr/0033-robotelos-assistant-starts-as-a-react-agent.md) and [ADR 0034](../../adr/0034-provided-agents.md). The review gate at the top of this file applies.

### MA-ASSIST-01 — Prompt and skill files, and the tool mapping

- **Objective:** The system prompt and the five skills (`discovery`, `models-and-prompts`, `agent-builder`, `skill-studio`, `platform-ops`) as files in this repository, and a table that maps every tool a skill names to an MCP tool here, or marks it partly covered or missing (survey counts: ADR 0033).
- **Dependencies:** none.
- **Acceptance:** `discovery` leaves out test cases, automations, conversation flows, analytics and resources; every tool a skill names is in the table with its state; no credential is copied.

### MA-ASSIST-02 — The assistant as a `react` agent in one account

- **Objective:** Publish and roll out the assistant in one account and use it through the Conversation API.
- **Dependencies:** MA-ASSIST-01; the `react` runtime (roadmap row R2) with skills, approvals and all admission gates; a decision on how a tool call carries the person's authority (OPEN, ADR 0025 and ADR 0029).
- **Acceptance (proposed):** read tools run without a question, write tools wait for the person's approval; a call never has more than the person's authority.
- **Open:** the model, the step limit, the temperature and the account.

### MA-ASSIST-03 — MCP tools for environments and for deploy and rollout (proposed)

- **Objective:** MCP tools for `ListEnvironments`, `DeployAgentRelease`, `ApplyAgentRollout` and `RequestPromotion`, with parity of CLI, MCP and web UI.
- **Dependencies:** none.
- **Open:** creating and deleting environments, resources and analytics have no RPC; whether to add them is not decided.

### MA-ASSIST-04 — Flow designer, automation and testing lab skills (deferred)

- **Objective:** Migrate the three skills when their features exist. *Proposal, not an owner decision (the owner has not objected):* the persona and mock-user MCP tools wait with the testing lab; `discovery` may list personas and mock users before that.
- **Dependencies:** MA-ASSIST-02 and the missing features.

### MA-ASSIST-05 — A `goal_task` version of the assistant, and the comparison

- **Objective:** Build the `goal_task` version on the work that exists (ledger I14, E14, E15 to E17) and compare the two versions on the same tasks ([ADR 0028](../../adr/0028-measurement-and-the-small-model-benchmark-protocol.md)).
- **Dependencies:** MA-ASSIST-02; the comparison dependencies of the roadmap, section 2.

### MA-ASSIST-06 — Provided agents (deferred)

- **Objective:** Design, then build, offering one account's agent to every account ([ADR 0034](../../adr/0034-provided-agents.md)). The design comes first and is agreed with the owner.
- **Dependencies:** a later point, not scheduled.

## Declarative resource files (MA-DECL)

**Status (2026-12-06): MA-DECL-02 built for the `Prompt` kind through `apply -f` (issue #184); MA-DECL-05 built for the `Model` kind through `apply -f` (issue #188); MA-DECL-07 built for the `Skill` kind through `apply -f` (issue #189); MA-DECL-06 built for the `McpServer` kind as a safe subset (issue #190); the `McpServerBinding` kind is next and not built.** Summary: Prompt, Model, Skill built, McpServer built as the safe subset, McpServerBinding next. Status of the rest (2026-11-26): not built. New stories. TARGET of [ROBOTELOS-AGENT-SDK-DESIGN.md](ROBOTELOS-AGENT-SDK-DESIGN.md) section 5.5, agreed by the owner on 2026-11-26; points DO1 to DO24 are listed there (DO3 superseded; DO1, DO4 to DO17, DO19, DO22 and DO23 decided; DO2 and DO18 in part; DO20, DO21 and DO24 open), with the owner decisions of 2026-11-26 (ADR 0031, ADR 0032). The review gate at the top of this file applies. Ids are stable and do not give the order; the dependencies do. Rules for every story:

- A story that depends on an open point stays blocked until that point is settled; a deferral does not unblock it.
- "Re-applies as a no-op" means: no change when the newest versions equal the resolved ones. An outdated reference without a version re-applies as a change, and the diff and the output show it.

- The failing test is written and seen red before the code.
- A per-type `create` or `update` command is removed only in the story that makes its `apply` kind work.
- The API stays typed per resource; existing RPCs stay, except those renamed by MA-DECL-33, which break cleanly (DO23).
- Stories below write `AgentVersion`, the name before MA-DECL-33; read `AgentRelease`.
- Parity: a capability in the table of section 5.5 works through the `robotelos` CLI, the MCP tools and the web UI in `ui/`; a story that touches it covers all three, each with a test (UI against the real stack, no API mocks). A feature slice is not done until CLI, MCP and `ui/` have the same operations; no backend-first or CLI-first cut without saying so and getting the owner's OK. The rows `apply`, `diff`, `init`, `get -o yaml` and `delete` are CLI-first by the owner's explicit OK of 2026-11-26; their MCP and UI form is open (DO18) and follows in MA-DECL-32.
- No secret in a file, in `get` output or in `diff` output.
- Verification command: `go test ./runtime/cmd/robotelos -run <test names of the story> -count=1`, then `make check` (`./scripts/check.ps1` on Windows without make). A story that touches protos also runs `make generate`; a story that claims server behaviour proves it with an integration test (`make test-integration`).

### MA-DECL-01 — Settle the open points and API shapes with the owner

- **Objective:** Owner decisions on what is still open: the rest of DO2 and DO18, DO20, DO21 (only handed to MA-DECL-31, which settles it), DO24, and the lookup-by-id shape (left to MA-DECL-03). Decided on 2026-11-26 and only to be carried: DO1, DO3 (superseded), DO4 to DO17, DO19, DO22, DO23, ADR 0031 points 1 to 8 and the CLI-first exception. **Still open as a story.**
- **Dependencies:** none. **Owner gate:** this story is the gate; no later MA-DECL story starts before it.
- **First failing test:** none (design only).
- **Acceptance:** each point is recorded as decided or deliberately deferred, in section 5.5 or in an ADR; the later stories are corrected to match.
- **Verification:** review of the documents; no build.

### MA-DECL-02 — `Prompt` as the first new kind

- **Objective:** `apply -f` creates, updates or leaves unchanged one prompt by name; the file envelope (strict decode, scope in `metadata`) is shared by later kinds; `prompt create` and `prompt update` are removed; the parity tests accept an apply kind as the way for Create and Update.
- **Dependencies:** MA-DECL-01; MA-PARITY-01 (`apiVersion` check); MA-DECL-34 (writer, time and surface in the report; not built, so the apply line names version and `updated_at` only). MA-DECL-22 and MA-DECL-33 are not prerequisites: apply never sends a new name, and the rename of `AgentRelease` does not touch prompts. DO2 "rest" and DO20: see the status below. (DO6, DO7, DO9, DO11 decided.) Exact-name lookup was missing from the plan; it is done client-side over `ListPrompts`, which matches by substring.
- **Status (2026-12-06):** built for the `Prompt` kind only, through `apply -f` (issue #184). `prompt create` and `prompt update` are removed from the CLI (`prompt create` and `prompt update` now answer "unknown command" with a pointer to `apply -f`; `Prompts/CreatePrompt` and `Prompts/UpdatePrompt` map to `apply Prompt` in the parity test). Owner decisions of 2026-12-06: the file wins on apply; `metadata.generation` is an optional precondition equal to the prompt's version (refused, nothing written, when it differs); the CLI comes first, the MCP and UI form comes in MA-DECL-32. DO2 "rest" is decided for `Prompt` as above and stays open for the other kinds; DO20 is deferred to MA-DECL-32. Known gap: until MA-DECL-22 the CLI cannot rename a prompt. Not built: Skill, Model, McpServer, McpServerBinding. Tests run (2026-12-06): `go test ./runtime/app/cli`, with the integration tests of the prompt apply (create, personal scope, the same file twice keeps version and `updated_at`, a description-only change keeps the version and moves `updated_at`) against a real PostgreSQL; `make check` is run by CI.
- **First failing test:** `TestApplyCreatesAPromptFromAFile`; then `TestApplyingTheSamePromptAgainChangesNothing`.
- **Acceptance:** create, update and no-op are proven; a second apply creates no version; the write precondition follows DO2 (the file wins and the output reports what it overwrote); a name without scope resolves (prompt names are unique per account since issue #227); the removed commands are gone and the parity test is green.

### MA-DECL-03 — Version reads for references

- **Objective:** The additive RPCs of DO1 (version lists for models and MCP servers, and the lookup by version id, whose shape this story decides), with their CLI way, MCP tool and UI view.
- **Dependencies:** MA-DECL-01.
- **First failing test:** an integration test per new RPC against the real Control API (names follow the shapes this story decides), including refusal across accounts.
- **Acceptance:** a version id resolves to resource name and number and back; authorization and row-level security are covered; no existing message changes incompatibly.

### MA-DECL-14 — Persist the reference as written (before MA-DECL-04)

- **Objective:** The server stores the author's intent as the resource id and a "version pinned" flag (not name text) next to the resolved version id, resolves at apply, and returns both. Additive API and data; today the draft binds version ids only.
- **Dependencies:** MA-DECL-01, MA-DECL-25. (DO6, DO7, DO8, DO15, DO16 decided.)
- **First failing test:** an integration test against the real Control API: a reference without a version is stored as written and, applied again after a new version exists, resolves to that version; a reference with a version does not move.
- **Acceptance:** existing drafts are backfilled as pinned and no pin moves; for UI, API and MCP writes an unchanged id keeps the stored intent and a changed id is pinned (an empty `server_version_id` keeps the draft's pin unless the server is archived), tested on CLI, MCP and UI; the UI has no "follow newest" control; a change of intent alone (the same resolved ids) is stored but creates no new version (`sameSpec`, `runtime/controlplane/agents/agents.go`, and `CreateAgentVersion` of an unchanged draft); authorization and row-level security are covered.

### MA-DECL-04 — `get -o yaml` round-trip and `name@version` references

- **Status (2026-12-06, issue #219):** built in part. `get prompt|model|skill|mcp-server [NAME] -o yaml` writes a file that `apply -f` (also `-f -`) reads back as `unchanged`; apply ignores a top-level `status`. Tests run: the unit tests and the PostgreSQL integration tests of `runtime/app/cli` (`Get|Apply`). Not built: `name@version` references. `get agent -o yaml` is built in issue #226 (MA-DECL-12) with ids, not names; names with `name@version` in the printed Agent file wait for this story.

- **Objective:** `get prompt NAME -o yaml` re-applies as a no-op; an `Agent` references a prompt or personality by name with optional version, resolved by the server at apply time and shown in the output and in `status`.
- **Dependencies:** MA-DECL-02, MA-DECL-03, MA-DECL-14; DO1.
- **First failing test:** `TestGetPromptYAMLReappliesUnchanged`; then `TestApplyAgentPinsAPromptReferenceByName`.
- **Acceptance:** the output holds names and no ids; `spec` never gains a resolved version; `status` shows the resolved version and whether it is outdated, and `apply` ignores it; an outdated reference without a version re-applies as a change and a versioned one does not move; an unknown name or version is refused before anything is written; a reference to an archived resource is refused (MA-DECL-25).

### MA-DECL-05 — `Model`

- **Objective:** Kind `Model` with apply and `get -o yaml`; `model create` and `model update` are removed; `Agent.spec.model` accepts a reference by name.
- **Dependencies:** MA-DECL-04, MA-DECL-09, MA-DECL-11 (not needed for the `apply` slice, as for MA-DECL-02: exact-name lookup is done client-side over `ListModels`, which matches by substring).
- **Status (2026-12-06):** built through `apply -f` (issue #188); taken from the issue and from reading code, not from a test run for this document. `model create` and `model update` are removed (they answer "unknown command" with a pointer to `apply -f`; `Models/CreateModel` and `Models/UpdateModel` map to `apply Model` in the parity test). The file is the whole state (omitted optional fields are cleared), `spec.type` is required, no credential key is accepted, `set-credential` is unchanged, `metadata.generation` is an optional precondition equal to the model's version, an apply never renames, and an archived model is updated and stays archived. `Agent.spec.model` by name is built in issue #225 (see MA-DECL-19 for the rules of the name references; the CLI refuses an archived model, the server does not check `is_active`). Not built: `get -o yaml`, `diff` and `init` for the kind; the MCP and UI form (MA-DECL-32); immutable names (MA-DECL-22). Note: `spec.labels` of a model is the model's own field, not the Kubernetes `metadata.labels` of ADR 0018 decision 15. That decision is not built for any Control API resource; `runtime/internal/selector` exists and is used for canary targeting only.
- **First failing test:** `TestApplyCreatesAModelFromAFile`.
- **Acceptance:** no credential key is accepted or printed; `set-credential` is unchanged; round-trip is a no-op; `diff` and `init` cover the kind. Delete is MA-DECL-15.

### MA-DECL-06 — `McpServer` and `McpServerBinding`

- **Objective:** Both kinds, with the creation rule of DO4 (a server is created with its binding in one call; the `init` template writes `streamable_http`; the "one transport per server" of the first plan is wrong, `sse` and `streamable_http` are both valid and an empty value means `sse`) and the connection rollout of ADR 0032; the per-type create and update commands are removed.
- **Dependencies:** MA-DECL-04, MA-DECL-09, MA-DECL-11, MA-DECL-31 (accepted design, and what it says must be built first); DO21 (settled by MA-DECL-31). Blocked until then, except the safe subset below.
- **Status (2026-12-06):** `McpServer` built through `apply -f` as a SAFE SUBSET by owner decision of 2026-12-06 (issue #190); the `McpServerBinding` kind as a file is NOT built; the plan dependency MA-DECL-31 is not met, so the subset refuses connection changes. Taken from the issue and the plan checks, not from a test run for this document. `mcp-server create` is removed (it answers "unknown command" with a pointer to `apply -f`; `McpServers/CreateMcpServer` maps to `apply McpServer` in the parity test). `mcp-server binding create` STAYS: it is the dedicated way to add a binding that would shadow an `all` binding. File: `metadata.name`, optional `metadata.generation` = server version; `spec` `title`, `description`, `transport`, `authType`, `authConfig` (non-secret), `forwardUserToken`, `bindings: [{environment dev|stg|prod|all, url}]`; at least one binding in every file, on create and on every later apply (the file is the whole state); create order is specific environments first and `all` last; duplicate environments are refused. Apply never changes how an existing connection is reached: a changed binding URL, `transport`, `authType`, `authConfig` or `forwardUserToken` is refused before any write, naming the field and both values and pointing to `mcp-server update` or `mcp-server binding update`, which stay until MA-DECL-31 is built; adding `dev`, `stg` or `prod` while an `all` binding exists is refused. Bindings not in the file are left alone (no pruning). `title` and `description` are applied on the version read (the stored spec is sent with only those two replaced). An archived server that needs a new binding is refused; a title-only change applies. A partial failure on create leaves the server and the bindings written so far, and a re-apply completes the rest. A concurrent `binding create all` between apply's read and write cannot be closed client-side. Credentials never go in a file; `set-credential`, `credential-link`, `remove-credential` and `sync-tools` stay commands. Output (an archived server adds ` (archived)`): `mcp-server/NAME created version N`, `binding NAME/ENV created|unchanged`, `mcp-server/NAME unchanged version N`, `changed: was version N (updated_at T), now version M`. Not built: the `McpServerBinding` kind, `diff`, `get -o yaml`, `init`, the MCP and UI form (MA-DECL-32), immutable names (MA-DECL-22).
- **First failing test:** `TestApplyCreatesAServerAndItsBindings`; then an integration test that a changed binding reaches the environment as the connection design says.
- **Acceptance:** no `secret_ref` value or credential in files or output; `sync-tools` stays a command; round-trip is a no-op; `diff` and `init` cover both kinds. Delete is MA-DECL-15.

### MA-DECL-07 — `Skill`

- **Objective:** Kind `Skill` that names MCP tools by server and tool name, with apply and a `get skill NAME -o yaml` that re-applies as a no-op; `skill create` and `skill update` are removed.
- **Dependencies:** MA-DECL-06, MA-DECL-09, MA-DECL-11. MA-DECL-06 (the McpServer kind) was not needed for the `apply` slice: tools are read from existing servers through the existing RPCs `ListMcpServers`, `ListMcpTools` and `GetMcpTool`.
- **Status (2026-12-06):** built through `apply -f` (issue #189); taken from the issue and from reading its text, not from a test run for this document. `skill create` and `skill update` are removed (they answer "unknown command" with a pointer to `apply -f`; `Skills/CreateSkill` and `Skills/UpdateSkill` map to `apply Skill` in the parity test). The file is the whole state: omitted `tools`, `examples` and `features` are cleared, omitted `channels` become `["web"]` and an omitted `modality` becomes `text`. `tools` are `{server, tool}` names resolved by exact name; an entry the stored skill already allows is kept even when the tool was removed since; a new entry that was never synced or is no longer offered is refused naming `mcp-server sync-tools`. `metadata.generation` is an optional precondition equal to the skill's version; an apply never renames and never moves a skill between scopes. Not built: `Agent` references to skills (MA-DECL-19); `get skill NAME -o yaml`, `diff` and `init`; the MCP and UI form (MA-DECL-32); immutable names (MA-DECL-22). Apply of a skill does not sync tools. The issue's acceptance runs `TestApply.*Skill`.
- **First failing test:** `TestApplySkillResolvesToolNamesToIds`; then `TestGetSkillYAMLReappliesUnchanged`.
- **Acceptance:** a tool that was never synced, or that the server no longer has, is refused with a message naming `sync-tools`; the same tool set stores no new version; round-trip is a no-op; `diff` and `init` cover the kind. Delete is MA-DECL-15.

### MA-DECL-17 — `Agent` references to MCP server versions

- **Objective:** `Agent.spec.servers[]` names a server by name and, optionally, a version by number.
- **Status (2026-12-06):** the server by name is built before (`resolveServerPins`). An MCP server without a version keeps the version the draft holds today (`pins.go:191-194`); it does not follow the newest version until MA-DECL-14. The model by name moved to issue #225 (MA-DECL-05).
- **Dependencies:** MA-DECL-03 (DO1), MA-DECL-04, MA-DECL-14.
- **First failing test:** `TestApplyAgentResolvesAServerVersionByNumber`.
- **Acceptance:** without a version the newest server version is resolved on every apply; with a number it stays frozen; a named tool that the resolved version does not have is refused before anything is written.

### MA-DECL-18 — `Agent` references to sub-agents

- **Objective:** `Agent.spec.subAgents` names an agent by name and, optionally, a version by number.
- **Status (2026-12-06):** the name without a version is built in issue #225: it resolves to the agent's `current_release_id` (the sub-agent by name = its current published release); an agent without one is refused before any write. A version by number is not built (MA-DECL-04). Not run against a live cluster; a preview release never becomes the current release (api/proto/robotelos/controlplane/v1/platform.proto:466, runtime/internal/controlplane/deploy/preview_test.go:46,73), so resolution never returns one.
- **Dependencies:** MA-DECL-03 (DO1), MA-DECL-04, MA-DECL-14.
- **First failing test:** `TestApplyAgentResolvesASubAgentByName`.
- **Acceptance:** without a version the current published version is resolved; a draft or preview is never resolved; an agent with no published version is refused before anything is written.

### MA-DECL-19 — `Agent` references to skills

- **Objective:** `Agent.spec.skills` names a skill by name and, optionally, a version by number.
- **Status (2026-12-06):** the name without a version is built in issue #225, with the same rule for `spec.model`, `spec.prompt`, `spec.personality` and `spec.subAgents`: a string that matches the id pattern is an id and is passed unchanged; any other string is a name resolved to the current version at each apply, before any write for that document. An ambiguous prompt, personality or skill name (the name exists in two scopes) is refused and the author uses the version id for that reference; since issue #227 prompt and skill names are unique per account, team and personal alike, so this case no longer occurs; apply does not ask for a scope and the file has no scope key per reference. A personality is looked up among prompts of type `personality` (a CLI check only; the server does not check the type). Not built: a version by number (MA-DECL-04), the reference as written (MA-DECL-14).
- **Dependencies:** MA-DECL-04, MA-DECL-07, MA-DECL-14.
- **First failing test:** `TestApplyAgentResolvesASkillByName`.
- **Acceptance:** without a version the newest skill version is resolved on every apply; with a number it stays frozen; a name without scope resolves only if unique across visible scopes, else apply refuses and the author gives the version id for that reference (decision of 2026-12-06; prompt and skill names are unique per account since issue #227, migration `20261211090508`, so the case cannot occur; the migration stops and lists duplicates and renames nothing); unknown names and numbers are refused before anything is written.

### MA-DECL-08 — Apply a folder in dependency order

- **Objective:** `apply -f FOLDER` orders documents by their references.
- **Dependencies:** MA-DECL-05 to 07, MA-DECL-17 to 19.
- **First failing test:** `TestApplyOrdersAFolderByDependency`.
- **Acceptance:** file names do not matter; a sub-agent reference resolves to a published version only, so the sub-agent's `Agent` and `AgentVersion` documents are applied before the agent that names it; a cycle or missing reference is refused with the document named; partial failure keeps today's rule (nothing rolled back, applying again completes the rest).

### MA-DECL-09 — `diff`

- **Objective:** Show what an apply would change, including resolved pins, without writing.
- **Dependencies:** MA-DECL-04, MA-DECL-34; DO20. (DO19 decided: only `diff`.)
- **First failing test:** `TestDiffShowsTheResolvedPinAndWritesNothing`.
- **Acceptance:** no mutating RPC is called; resolved pins are shown; a difference from a change made in the UI is shown, and the apply output names what it overwrote, and who wrote it, when and through which surface; unchanged files report no difference; kinds added later are covered by their own stories.

### MA-DECL-10 — `delete KIND NAME`

- **Status (2026-12-10): built for the CLI** (issue #220; unit tests and the PostgreSQL integration tests in `runtime/app/cli/deletekinds*_test.go`, not a live cluster): `robotelos delete prompt NAME`; the answer is also read from piped standard input (issue #360; an empty answer deletes nothing and fails); the MCP tools and the UI form wait for MA-DECL-32.
- **Objective:** Delete a resource by kind and name; this story builds the command for `Prompt`. The other kinds are MA-DECL-15 and 16.
- **Dependencies:** MA-DECL-02. (DO9, DO13 decided.)
- **First failing test:** `TestDeletePromptByNameSendsThePreconditionOfDO13`.
- **Acceptance:** the command asks for confirmation (`--yes` for scripts) and reads the current version itself for the precondition; a refusal of the server is reported and nothing is removed; kinds without deletion say so; the replaced per-type delete commands go, without aliases; `archive` stays an action.

### MA-DECL-15 — `delete` for `Model`, `McpServer`, `McpServerBinding`, `Skill`, `Agent`

- **Status (2026-12-10): built in part for the CLI** (issue #220; same tests, not a live cluster): `delete model|skill|mcp-server NAME`; `McpServerBinding` and `Agent` are not built; the MCP tools and the UI form wait for MA-DECL-32.
- **Objective:** `delete KIND NAME` for these kinds.
- **Dependencies:** MA-DECL-10, MA-DECL-05 to 07, MA-DECL-12.
- **First failing test:** per kind, delete by name against the precondition of DO13.
- **Acceptance:** as MA-DECL-10; a resource still in use is refused as the server refuses it.

### MA-DECL-16 — `delete` for the later kinds

- **Objective:** `delete KIND NAME` for `Persona`, `MockUser` and `Channel`.
- **Dependencies:** MA-DECL-10, MA-DECL-13.
- **First failing test:** per kind, delete by name against the precondition of DO13.
- **Acceptance:** as MA-DECL-10.

### MA-DECL-11 — `robotelos init KIND`

- **Objective:** Write a template file for a kind.
- **Dependencies:** MA-DECL-02.
- **First failing test:** `TestInitTemplateOfEveryKindDecodesStrictly`.
- **Acceptance:** one template per built kind; an existing file is not overwritten; no secret field.

### MA-DECL-12 — `Agent` round-trip

- **Status (2026-12-09, issue #226):** built in part, in the CLI only. `get agent NAME -o yaml` and `get agents -o yaml` (one document per agent, separated by `---`) write the current draft as an Agent file that `apply -f` (also `-f -`) reads back as `unchanged` with the draft revision unchanged; `-o name` prints `agent/NAME`. By owner decision (2026-12-06) the file holds ids, not names: model, prompt, personality and skills as the stored version ids, sub-agents as release ids, `servers[].server` as the server id and `servers[].version` as the server version id, so a re-apply never moves the agent to a newer version; a pin to a server archived later stays valid and re-applies as `unchanged`. Unset temperature, maxSteps, maxOutputTokens, strategy, interruptOn, runtimeBehavior and voiceSettings are left out (a set 0 is written). A server pin a skill added is printed as an explicit `servers[]` entry, so after a re-apply it stays even if the skill is later removed. `get` refuses an agent with stored guardrails and names the field. A top-level `status` (draft revision, current release id, changed since release) is ignored by apply; misspelled keys stay refused. Not built: names in the printed file, `diff`, `init`, the MCP and UI forms. A stored empty `voice_settings` object (`{}`, which the API never writes) cannot round trip: the API reads it back as unset.

- **Objective:** `get agent NAME -o yaml` re-applies unchanged, with names and strategy (a manifest key). Guardrails stay out of the file.
- **Dependencies:** MA-PARITY-01, MA-DECL-05 to 07, MA-DECL-09, MA-DECL-11, MA-DECL-17 to 19. (DO10 to DO12 decided.)
- **First failing test:** `TestGetAgentYAMLReappliesUnchanged` (a `react` agent); then export of an agent with stored guardrails fails.
- **Acceptance:** export fails if guardrails are stored, and apply keeps the stored ones; `AgentVersion` and `Evaluation` are read-only; no other field of the draft is lost; the apply reports `unchanged` when the newest versions equal the resolved ones, and a change when a reference without a version is outdated; `spec` holds references as written and `status` the resolved versions; `diff` and `init` cover the kind. `agent update` is removed. Delete is MA-DECL-15.

### MA-DECL-20 — `AgentRollout` and `Environment` round-trip

- **Objective:** `get -o yaml` of a rollout and of an environment re-applies as a no-op.
- **Dependencies:** MA-DECL-02. (DO11, DO17 decided.)
- **First failing test:** `TestGetRolloutYAMLReappliesUnchanged`; then `TestGetEnvironmentYAMLReappliesUnchanged`.
- **Acceptance:** applying the output changes nothing and creates no generation; `spec.version` is required in every rollout apply and stopping is the field `spec.revoked` (issue #62, 2026-12-04), so the output of a serving or revoked rollout names the version, and a revoked one also shows `revoked: true`; a pending approval shows the requested `spec.version` plus `status`, and applying it again creates no second request; `generation` appears only in `status`; `apply` ignores `status`.

### MA-DECL-13 — `Persona`, `MockUser`, `Channel` (later)

- **Objective:** The same shape for the three kinds, one slice each.
- **Dependencies:** MA-DECL-02, 04, 08, 09, 11; not before MA-DECL-12.
- **First failing test:** per kind, create and no-op round-trip.
- **Acceptance:** as MA-DECL-02 and 04; channel secrets stay outside files; `diff` and `init` cover each kind. Delete is MA-DECL-16.

### MA-DECL-21 — Refuse renaming an agent

- **Objective:** `UpdateAgent` refuses a changed name and an applied spec cannot rename; description and category stay editable. No rename in CLI, MCP or UI. Today rename is built ([`../agents-slice.md`](../agents-slice.md)).
- **Dependencies:** MA-DECL-01.
- **First failing test:** an integration test that `UpdateAgent` with another name is refused and writes nothing.
- **Acceptance:** the same refusal on CLI (`agent update --name`), MCP and UI, each tested; saving the stored name stays a no-op.

### MA-DECL-22 — Refuse renaming every other kind

- **Objective:** Models, prompts, skills, MCP servers and every other named resource refuse a changed name, one slice per kind.
- **Dependencies:** MA-DECL-21.
- **First failing test:** per kind, an update with another name is refused.
- **Acceptance:** as MA-DECL-21, on all three surfaces; the kinds covered are listed with what was verified for each.

### MA-DECL-23 — A free `title` on every resource

- **Objective:** An editable `title` on every resource (today only the MCP server contract has one), one slice per kind; the UI shows the title, or the name if it is empty.
- **Dependencies:** MA-DECL-21 for agents, MA-DECL-22 for the other kinds.
- **First failing test:** per kind, setting a title is stored and read back and creates no version.
- **Acceptance:** CLI, MCP and UI set and show it, each tested; authorization and row-level security covered; migrations additive.

### MA-DECL-24 — Where is a resource used

- **Objective:** A read that lists what references a resource, with its CLI command, MCP tool and UI view.
- **Dependencies:** MA-DECL-01 (API shape).
- **First failing test:** an integration test: a prompt used by a draft and by a version is reported with both, and nothing of another account.
- **Acceptance:** all three surfaces, each tested; personal items of another member are not disclosed; what only the data database knows is not claimed.

### MA-DECL-25 — Refuse references to archived resources

- **Objective:** Every agent write that references an archived `Model` or `McpServer` fails, also for a reference already held (today the held pin is kept, `runtime/controlplane/agents/pins.go`).
- **Dependencies:** MA-DECL-01. Decided: publishing (an `AgentRelease`) from such a draft is refused; cloning is allowed, and the clone must name the archived references.
- **First failing test:** an integration test: saving a draft that already pins an archived server is refused.
- **Acceptance:** the error names the resource on CLI, MCP and UI, each tested; running rollouts are unaffected (tested); publishing from a draft with an archived reference is refused (tested); cloning such a draft is allowed and the clone names the archived references (tested); the sentence "A pin that already exists stays" in `agents-slice.md` is corrected.

### MA-DECL-26 — Clone `Model`, `McpServer` and `Channel`

- **Objective:** Duplicate for the three kinds that lack it, one slice each, so that "clone and re-point" replaces rename.
- **Dependencies:** MA-DECL-01; MA-DECL-24 for re-pointing.
- **First failing test:** per kind, duplicate creates a new name and copies no secret.
- **Acceptance:** CLI, MCP and UI, each tested; no credential or channel secret is copied; across accounts refused.

### MA-DECL-27 — Purge candidates, read only

- **Objective:** For `AgentRelease`, compute which could be purged and delete nothing.
- **Dependencies:** MA-DECL-01, MA-DECL-24, MA-DECL-33, MA-DECL-35.
- **First failing test:** an integration test: a release used by a rollout and one of unknown usage are not candidates.
- **Acceptance:** per account under row-level security; "used" and the keep rule as ADR 0031 points 4, 5 and 7; the age counts from last use; unknown means keep. The surfaces are MA-DECL-36.

### MA-DECL-28 — Purge one kind

- **Objective:** Delete the content of the candidate `AgentRelease`s through a narrow way past the immutability guard, in a new forward-only migration, leaving a tombstone.
- **Dependencies:** MA-DECL-27, MA-DECL-36.
- **First failing test:** a pgTAP test that every other delete of a version is still refused; then the purge test.
- **Acceptance:** version numbers are never reused; only the exception of `db/AGENTS.md` is used; the tombstone keeps number, digest, who and when created and when deleted, and is visible on CLI, MCP and UI; readers on all three surfaces cope with gaps, each tested; rollout-history revisions older than the last three rolled-out releases per environment do not protect a release, those entries show the tombstone, and a rollback or undo to a tombstoned entry is refused (tested); a tombstoned release drops its dependency references (tested).

### MA-DECL-29 — The housekeeping job

- **Objective:** Run the purge periodically with a configurable interval, validated at startup.
- **Dependencies:** MA-DECL-28.
- **First failing test:** an integration test: two replicas of the job purge each version once and nothing younger than the interval.
- **Acceptance:** cancellation and retry are safe; purge is off by default; the interval is platform-wide, set by the operator, default 90 days.

### MA-DECL-30 — Purge the remaining kinds

- **Objective:** All other versioned resources (prompts, skills and the rest), one slice each, after `AgentRelease`, which holds their versions; each slice also records last use and extends the preview. Credentials follow the stricter rule of the ADR 0032 design, not this story.
- **Dependencies:** MA-DECL-29; DO24 for kinds without a digest (blocked until settled).
- **First failing test:** per kind, a used version survives and an unused old one goes.
- **Acceptance:** as MA-DECL-28.

### MA-DECL-31 — Design the connection rollout (design only)

- **Objective:** The design of ADR 0032: gradual rollout on the connection, versioned credentials, immediate revocation of a compromised credential, OAuth token refresh (proposed, not owner-decided: no new version), `UNKNOWN` calls, the default binding "all", the early delete of old credential versions (at most one kept for rollback; the exception of `db/AGENTS.md` does not cover it yet), and parity on CLI, MCP and UI.
- **Dependencies:** MA-DECL-01.
- **First failing test:** none (design only).
- **Acceptance:** the owner accepts the design; it names its build slices and their order relative to MA-DECL-06; it settles DO21.
- **Verification:** review of the documents; no build.

### MA-DECL-32 — MCP and `ui/` form of apply, diff, get as YAML and delete

- **Objective:** The same operations as the CLI forms `apply`, `diff`, `get -o yaml` and `delete` in the MCP tools and the web UI in `ui/`. Proposed, not agreed: `ui/` needs nothing of its own for `init`; the form of `init` as an MCP tool follows DO18.
- **Dependencies:** MA-DECL-01; DO18, DO20.
- **First failing test:** one per surface, each seen red before the code: an MCP tool test and a UI test against the real stack (no API mocks), per operation.
- **Acceptance:** each operation behaves on MCP and UI as DO18 and DO20 decide, with the same refusals as on the CLI; no secret in any output; authorization and row-level security are covered; `init` as an MCP tool behaves as DO18 decides (proposed, not agreed: `ui/` needs nothing for `init`).

### MA-DECL-33 — Rename `AgentVersion` to `AgentRelease` (before the new kinds)

- **Objective:** The new name everywhere visible: CLI, API, MCP and UI. Database tables may keep their names.
- **Dependencies:** MA-DECL-01. (DO22, DO23 decided.) One message `AgentRelease` merges today's `AgentVersion` and the `AgentRelease` wrapper: number, status, digest, time and artifact (the artifact is filled only on a single get). Clean break: no aliases. To settle in this story: what happens to `id`, `agent_id`, `release_id` and `schema_version` of today's `AgentVersion`.
- **First failing test:** `TestCLIAndMCPNameAgentRelease`, plus a UI test against the real stack.
- **Acceptance:** no old name remains in the API, MCP, CLI or UI (no aliases); the glossary is updated.
- **Status 2026-11-26:** phase A done (proto, REST, CLI, MCP, platform capabilities, console, SDK, docs); phase B, the web UI in `ui/` with its test against the real stack, is open. Decided: the merged message keeps `id`, drops `release_id` and `schema_version`; `Deployment.release_id` and `Promotion.release_id` are that `id`. Stored columns, audit actions, event names and payloads (their `releaseId` is the internal row id), permission scopes, capability ids, the compiled artifact and the fleet and runtime protocols are unchanged. The capabilities `platform.agents.get`, `platform.agents.versions.list` and `platform.agents.publish` are version 2. Accepted consequence: a stored plan that produces or binds an old output name (`currentVersionId`, `versions`, `releaseId`) ends in the existing refusal ("has no field" or `binding_unresolved`). Follow-up 2026-11-27: the web UI in `ui/` is done (its live specs against the real stack have not run yet); `apps/console` still names its DTO and JSON `Versions`/`VersionDTO` (follow-up).
- **Correction 2026-12-06 (issue check, by reading code):** MA-DECL-33 is not fully done. `apps/console/control.go` still has `VersionDTO` and `Versions` (lines 141, 160, 370), and the MCP hosted names `list-agent-versions` and `create-agent-version` remain in `runtime/internal/capabilities/platform/catalog.go` (lines 75, 187), which the acceptance "no old name remains in the API, MCP, CLI or UI" does not allow. No code was changed for this note.

### MA-DECL-34 — Store who, when and through which surface a resource was written

- **Objective:** Record the writer, time and surface (UI, CLI, MCP, API) of the current state, for the apply report. The surface is not stored today (per the owner decision; not re-verified).
- **Dependencies:** MA-DECL-01.
- **First failing test:** an integration test: a write through the Control API reads back writer, time and surface.
- **Acceptance:** all four surfaces recorded, each tested; additive migration; authorization and row-level security covered; existing rows read as unknown.

### MA-DECL-35 — Record the last use of an `AgentRelease`

- **Objective:** Record when each release was last used. Usage spans the control and data databases (ADR 0013).
- **Dependencies:** MA-DECL-01, MA-DECL-33.
- **First failing test:** an integration test: a use moves the last-use time; a release whose usage cannot be established counts as used.
- **Acceptance:** "used" as ADR 0031 point 4; existing versions start at the time of introduction; unknown means used; no query or foreign key across databases; row-level security covered.

### MA-DECL-36 — Purge preview

- **Objective:** Show what the purge would delete, at least 14 days ahead, on CLI, MCP and UI. It exists before anything can be deleted.
- **Dependencies:** MA-DECL-27.
- **First failing test:** per surface, a release that becomes due within 14 days is listed and nothing is deleted.
- **Acceptance:** the same content on all three surfaces, each tested (UI against the real stack); works while the purge is off; per account under row-level security.

## Later behavior and modality slices

### MA-GOAL-01 — Pin goal revision and effect-preserving replanning

- **Objective / component:** Ensure request revision changes only outstanding
  work and preserves completed/unknown effects.
- **Current references:** `runtime/dataplane/internal/goals/revise_test.go`;
  `runtime/dataplane/planning/taskplanner/revise_test.go`;
  `runtime/internal/scenarios/replan_test.go`.
- **Proposed changes / files:** Extend existing goal/revision behavior only for
  gaps shown by E/G; retain stable operation identities and reconciliation.
- **Dependencies:** MA-EFFECT-01.
- **Acceptance / tests:** E/G prove no completed action is relabeled or sent
  again; in-flight/UNKNOWN work drains or reconciles before conflicting plan.
- **Completion evidence:** PostgreSQL scenario trace and effect inventory.
- **Estimate / risk:** M. Risk: broad goal graph work; keep Goal/Task model
  bounded to concrete case.

### MA-UI-01 — Render and submit A2UI obligations through protocol

- **Objective / component:** Use A2UI surfaces for input/approval and submit
  version-checked commands through existing public protocol boundary.
- **Current references:** `protocol/capabilities.go`; `protocol/obligation.go`;
  `protocol/server/approvals.go`; existing A2UI client/e2e tests.
- **Proposed changes / files:** Extend only the authoring form schema/action
  needed by B/D/P; plain-text fallback remains available.
- **Dependencies:** MA-AGENT-01, MA-CAP-01 and approval contract review.
- **Acceptance / tests:** Valid action updates canonical state once; stale,
  malformed and unauthorized actions are rejected; client view converges by
  replay; surface itself grants no authority.
- **Completion evidence:** Protocol tests and A2UI scenario output.
- **Estimate / risk:** M. Risk: letting UI-specific schema become platform
  domain contract.

### MA-VOICE-01 — Verify local WebRTC handoff and interruption

- **Objective / component:** Cover local real WebRTC speech, text handoff and
  interruption with durable execution independently recoverable.
- **Current references:** `runtime/internal/evalkit/e2e/voice_test.go`;
  `runtime/dataplane/live_voice_integration_test.go`;
  `runtime/internal/evalkit/e2e/httpchannel.go`.
- **Proposed changes / files:** Add L/R specs and event barriers; connect local
  speech services in the existing voice lane without making media session own
  Goal lifetime.
- **Dependencies:** MA-E2E-01, core B path and available local speech services.
- **Acceptance / tests:** Disconnect/reconnect preserves cursor and accepted
  work; barge-in stops speech but not unrelated Goal; record latency and media
  recovery separately.
- **Completion evidence:** Real local WebRTC run artifact plus deterministic
  protocol test.
- **Estimate / risk:** M. Risk: local services/Windows runner variability;
  deterministic core assertions remain separate from performance thresholds.

## Cross-cutting completion policy

Each implementation story is complete only with focused red/green tests at the
affected real boundary, visible scenario evidence, updated docs/status, and
review. Integration tests must exercise PostgreSQL when transaction, locking,
RLS, receipt or recovery behavior is claimed. Do not mark real Azure/Ollama or
WebRTC claims complete from mocks; label evidence lane and version.

## Status update 2026-11-22: MA-AGENT-01 and MA-API-01 in the deterministic lane

Scenario B runs end to end in `runtime/controlplane/internal/e2e/authoring_scenario_test.go` (proofs I14, I15 in
[ROBOTELOS-AGENT-PROGRESS.md](ROBOTELOS-AGENT-PROGRESS.md)): the data plane, the Control API, the engine's delegation and a scripted
model only. **Not met as written:** MA-AGENT-01 says the same accepted Goal/run resumes after the input. The engine ends the run
that asks a planning question and starts a new run on the answer; the goal exists once a plan is accepted. The test asserts one
goal, one create operation and one agent. Direction (2026-11-23): input belongs to a task, as a versioned obligation; the plan is
adopted with open slots and answers fill them, so the same Goal resumes. The design note
[DESIGN-TASK-CONTRACT.md](DESIGN-TASK-CONTRACT.md) awaits approval before tests and code; it supersedes
DESIGN-EARLY-GOAL.md (removed 2026-11-27). **Not run:** a real model (Azure/Ollama) and WebRTC voice.

## Status update 2026-11-25: what changed since the update above

- **The criterion "the same accepted Goal resumes" is met on the open-slot path.** The task contract was built (ledger section 4b, slice 1, steps A to E), open slots are always on (owner decision of 2026-11-24), and `TestScenarioBTheSameGoalSurvivesTheQuestionAndTheAnswerOnTheOpenSlotPath` in `runtime/controlplane/internal/e2e/authoring_scenario_test.go` asserts it (ledger row E14). The "not met as written" of the update of 2026-11-22 is history.
- **Still not run:** a real model on Scenario B, and Scenario B over WebRTC voice.
- **MA-REACT-02 is withdrawn, MA-REACT-01 moved, MA-CAP-01 retargeted, MA-PARITY-01 added** (see the table at the top and the notes on the stories).
- **Completion policy, added:** no natural-language text in code, in any language (owner decision of 2026-11-25); answers, progress and narration stay model-written.
