# Workstream B: SDK design and core robotelos-agent documents versus the Control Plane

> Status: HISTORICAL (record) | 2026-11-25 | working report of the consolidation; research numbers were transcribed from extracted page text and need spot checks

Date: 2026-11-25. Worktree: `<worktree>` (branch `feat/goal-agent-unified`). Read-only review; no repository file was changed, no test or build was run.

## 0. Method, conventions, headline

**What was read.** `AGENTS.md`, `docs/PRD.md` (section 5 in full, the rest by heading and search), every document of the brief in `docs/architecture/robotelos-agent/` (`MCP-CAPABILITY-INVENTORY.md`: intro, crosswalk and the 44 rows that name a Go API in full; the other rows only by their uniform text), `docs/architecture/sdk-strategy.md`, `agents-slice.md` in full, the other slice documents and ADRs 0011, 0013, 0014, 0016, 0018 by their decisions, and the code cited below at the cited lines.

**Conventions.**
- Paths are relative to the worktree root. `ri/` = `runtime/internal/`. `platform.proto` = `api/proto/robotelos/controlplane/v1/platform.proto`. `SDK-DESIGN` = `docs/architecture/robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md`. `ReAct plan` = `REACT-STRATEGY-PLAN.md`. `Study` = `EXECUTION-INFRASTRUCTURE-STUDY.md`.
- **VERIFIED** = I read the cited line on 2026-11-25. **INFERRED** = a conclusion from verified facts, not itself observed.
- Gap classes: **(i)** implementation gap (the target is sound, the code lags); **(ii)** architectural deficiency (the target is wrong, inconsistent or under-specified); **(iii)** stale documentation (the code is right or has moved on); **ok** = matches.
- "Accepted decisions" are the ones the brief names and the two new documents record as accepted by the owner on 2026-11-25 (ReAct plan section 1; Study status line and section 12).

**Headline.**
1. `SDK-DESIGN` does **not** align with the current Control Plane. Its operation shapes (section 3) and the receipt rules are right and are built. Its manifests (section 2), its CLI examples (section 4), its `Strategy` interface (section 5) and its release-pin list (section 7) are contradicted by the code, by the ReAct plan or by both. It describes none of the real resource model beyond the agent (no versions, releases, rollouts, promotions, bindings) and none of the 2026-11-25 decisions.
2. The document's name is misleading. It is not an SDK design. It is a partial design of the **Control API authoring contract** plus a strategy-adapter sketch. The repository has five other things called SDK (section 1.3).
3. The single largest gap is the one the Study names: **no `Capability` resource exists in the control plane** (VERIFIED, section 3.1 item G1). `capabilityRefs` in `SDK-DESIGN` therefore refers to nothing.
4. `ROBOTELOS-AGENT-CURRENT-STATE.md` contains two statements that the code contradicts (a ReAct runtime that "supports" agents; "control-plane capability APIs"). They are the most harmful stale statements in the set because the file is the entry point of the canonical list in `docs/README.md`.

---

## 1. SDK-DESIGN verdict

### 1.1 Statement table

| # | Statement in `SDK-DESIGN` (line) | Matches code? | Evidence | Class | Proposed correction |
|---|---|---|---|---|---|
| 1 | Status: "Proposal for review. Examples illustrate public contracts, not implemented commands" (3) | Partly outdated | B1 receipt and the strategy enum are built: `platform.proto:231-235, 275, 365, 375-379`; `ri/controlplane/agents/agents.go:223-333` | (iii) | State per section what is built, what is target and what is withdrawn |
| 2 | Goal: same definitions, APIs, capabilities for Robotelos Agent and customer agents (7) | Partly | The authoring capability is offered per deployment, not per release: `ROBOTELOS-AGENT-PROGRESS.md:66`; providers and catalog are compiled in: `ri/dataplane/engine_role.go:272-317`, `ri/capabilities/registry.go:24-33` | (i) | Keep the goal; reference track T2 of the ReAct plan (capabilities as resources) as the way to reach it |
| 3 | Goal: strategy is a typed, validated choice (8) | Yes | `enum AgentStrategy` `platform.proto:231-235`; validation `ri/controlplane/agents/agents.go:191-201`, `ri/controlplane/releases/compile.go:228-234`; DB check `db/control/migrations/20261121123000_agent_execution_strategy.sql:4-8` | ok | None |
| 4 | Goal: no model/provider SDK types in public schemas (9) | Yes | `AgentSpec` holds ids, scalars and `google.protobuf.Struct` only: `platform.proto:238-276` | ok | None |
| 5 | Omitted strategy resolves to Goal/Task and the release pins it (10, 64, 132) | Yes | `defaultStrategy` `agents.go:206-209`; `settings.strategy` written at `compile.go:517`; `SchemaVersion = 4` `compile.go:35` | ok | None |
| 6 | `apiVersion: robotelos.io/v1alpha1` (18, 41) | No | The CLI documents `robotelos.io/v1`: `runtime/cmd/robotelos/resources.go:70`; tests use `robotelos.io/v1` (`agentcmds_test.go:191`). The field is parsed and never checked (`platformcmds.go:379`; no other use of `APIVersion` outside YAML tags) | (iii); small (i): the version is not validated | Write `robotelos.io/v1`. Decide whether `apply` must refuse an unknown `apiVersion` (Q9) |
| 7 | `kind: Agent`, `metadata.name` (19-21) | Yes | `applyBuilders` `resources.go:48-54`; `platformcmds.go:381-387, 423-428` | ok | Add `metadata.description`, `category`, `scope`, which exist |
| 8 | `spec.displayName` (23, 46) | No | No such field on `Agent` (`platform.proto:298-315`), in the table (`db/control/migrations/20261117100001_control_plane_resources.sql:223-246`) or in the manifest (`platformcmds.go:388-404`). The manifest decoder is strict (`KnownFields(true)`, `platformcmds.go:419`), so the example is refused | (iii) | Remove; use `metadata.description` |
| 9 | `spec.strategy: {type, config}` as a tagged union; "use a closed tagged union, e.g. `oneof`" (24-28, 47-51, 66) | No | Wire: a scalar `optional AgentStrategy strategy = 17` (`platform.proto:275`). Store: one text column (`…agent_execution_strategy.sql:4`). Release: `settings.strategy` string (`compile.go:517`). There is no config object anywhere | (ii): the doc and the built contract disagree on the shape and nobody decided which one is the target | Decide (Q2). Recommendation: keep the scalar; strategy parameters stay the existing spec fields (row 10) |
| 10 | `strategy.config.planningProfile`, `maxTasks`, `maxSteps: 6`, `stopOnApprovalRequired` (26-28, 50-51) | No | None of the four names exists in any `.go`, `.proto` or `.sql` file (search, 2026-11-25). The step limit is `AgentSpec.max_steps` (`platform.proto:247-248`) and the ReAct plan reads it from `settings.maxSteps` (plan 3.8). "Stop on approval required" contradicts the accepted approval model: the run waits (`Yield`), it does not stop (plan 3.7, Q10b) | (iii) for the names; (ii) for `stopOnApprovalRequired` | Remove the config block. Document `maxSteps` and `runtimeBehavior.mcpToolExecution.callTimeoutMs` as the ReAct parameters (plan 3.8) |
| 11 | Strategy is authored in the YAML manifest (24, 47) | No | The manifest has no `strategy` key (`platformcmds.go:388-404`) and is decoded strictly, so a manifest with `strategy:` fails. The MCP tool input has none either (`ri/mcpapi/agents.go`, no match for "strategy"). `ROBOTELOS-AGENT-PROGRESS.md:25`: "Open: only the proto and API carry it" | (i) | Keep the target (parity is an owner rule, `SDK-DESIGN` line 100). Add the key to the CLI manifest and the MCP tool |
| 12 | `modelVersionId`, `promptVersionId`, `skillVersionIds` as manifest keys (29-32, 52-55) | Wire yes, manifest no | Proto: `model_version_id`, `prompt_version_id`, `skill_version_ids` (`platform.proto:239, 242, 257`). Manifest keys are `model`, `prompt`, `personality`, `skills`, `servers`, `subAgents` (`platformcmds.go:389-400`) | (iii) | Show the real manifest keys; show the proto names in the API section |
| 13 | Example ids `modelver_demo_3`, `skillver_platform-ops_4`, `mcpserver_deployments_1`, `acct_123`, `agent_456` | No | Every id is a UUID (`…control_plane_resources.sql:224, 249`); the CLI treats a non-UUID server reference as a name (`resources.go` `resolveServerPins`, `uuidPattern`) | (iii) | Use UUID placeholders. Note that versions are referenced by version **id**, not by name and number |
| 14 | `capabilityRefs: [capability.agent.draft.manage, capability.deployment.status.read]` (33-35) | No | No field in `AgentSpec` (`platform.proto:238-276`). No capability resource: the word appears in `api/proto/robotelos/controlplane/v1/` only as a model's `capabilities` (`models.proto:97, 121`); no control migration has a capability table (table list of `db/control/migrations`). The ids do not exist either: real ids are `agent.create_draft` (`ri/capabilities/registry.go:109`) and `platform.agents.list` … (`ri/capabilities/platform/catalog.go:62-122`) | (i) for the missing resource (accepted decision, Study d.1); (ii) for the reference form, which is unspecified: by name, by pinned version id as every other dependency, or by binding | Mark as target. Specify the pin form before T2 starts (Q1) |
| 15 | `mcpServers: [{serverId, serverVersionId, tools: [names]}]` (56-61) | Wire yes, manifest no | `McpServerPin {server_id, server_version_id, tools}` `platform.proto:282-296`; store `agent_version_servers`, `agent_version_tools` (`db/control/migrations/20261118370000_agents.sql:175, 203`). Manifest: `servers: [{server, version, tools}]` (`platformcmds.go:371-375`) | (iii) | Use the manifest keys. Add the rule that an empty version keeps the draft's pin (`platform.proto:284-286`) |
| 16 | "Explicit ReAct … must be refused at admission until its execution path is wired; it must never fall through to Goal/Task" (64, 135) | Yes today | Four refusals: `fleet/agent.go:372, 421`; `ri/dataplane/split/router.go:123`; `ri/dataplane/configprovider/provider.go:85, 95`; also `turn.go:42` | ok today; becomes (iii) with ReAct slice 12 | Rephrase as an invariant that survives slice 12: "a strategy a process cannot run is refused at admission with a named reason and reported `Blocked`" (plan R-DYN f) |
| 17 | "Releases of schemas 1 to 3 pinned no strategy and keep running as Goal/Task; only a schema 4 release must pin one" (64) | Yes | `fleet/types.go` `ReleaseStrategy` (the `schemaVersion < StrategySchemaVersion` branch returns `goal_task`) | ok | None |
| 18 | "Unknown discriminators are rejected before mutation" (64, 133) | Yes | protovalidate enum plus `agents.go:191-201` before the transaction | ok | None |
| 19 | "Do not accept free-form framework session state or executable planner/Behavior Tree topology from callers" (66) | Partly | `AgentSpec` carries three untyped `Struct` fields and two untyped lists: `interrupt_on`, `runtime_behavior`, `voice_settings`, `guardrails_input`, `guardrails_output` (`platform.proto:252-256`). They are not session state, but they are free-form, and the ReAct plan reads a typed value out of one (`runtimeBehavior.mcpToolExecution.callTimeoutMs`, plan 3.8) | (ii), minor: an execution parameter lives in an untyped bag | Name the keys of `runtime_behavior` that the runtime reads and validate them at publish (Q8) |
| 20 | "`Agents.CreateAgent` already creates and returns the Agent plus working Draft; extend … an atomic durable receipt. Do not create a parallel draft-create RPC" (70) | Yes, built | `CreateAgentResponse {agent, draft, receipt}` `platform.proto:367-374`; `agent_create_command_receipts` (`db/control/migrations/20261122101500_agent_create_command_receipts.sql:6-14`) | ok; (iii) for the tense | Say "built" |
| 21 | `CreateAgent(account_id, command_id, AgentInput) -> Agent + working Draft + CommandReceipt` (73-74) | Shape yes, names no | Request fields: `account_id, name, description, spec, category, scope, command_id` (`platform.proto:346-366`). No message `AgentInput`. The receipt is `CreateAgentReceipt {command_id, payload_digest, agent_id}` (`:375-379`), specific to this RPC, not a general `CommandReceipt` | (iii) | Use the real names. State that `command_id` must be a UUID (`:365`); the example `req_01` is refused |
| 22 | `GetAgentDraft(account_id, agent_id) -> AgentDraft` (76-77) | Yes | `platform.proto:32, 317-325, 407-410` | ok | Add `revision` and `changed_since_version`, which carry the lock |
| 23 | `GetDeploymentStatus(account_id, agent_id, environment) -> DeploymentStatus { desired_release, observed_status, observed_at, conditions[] }` (79-80) | Key yes, fields no | Real fields: `agent_id, environment, version, digest, desired_generation, desired_state, phase, message, observations[]` (`platform.proto:622-635`); `FleetObservation {fleet_id, generation, phase, digest, message, candidate_digest, candidate_percent}` (`:611-621`). No `observed_at`, no `conditions[]` | (iii) | Replace by the real message. Add `AgentRollouts.GetAgentRollout`, which is the resource view (`:154, 772-799`) and is what `robotelos get rollout` reads (`platformcmds.go:81, 86`) |
| 24 | Create request carries pinned version references, no credentials (83) | Yes | `AgentSpec` (above); credentials go through a credential link: `Models.CreateModelCredentialLink` (`models.proto:71`), `McpServers.CreateMcpBindingCredentialLink` (`mcp_servers.proto:146`) | ok | Name the two credential-link RPCs |
| 25 | "The proposed strategy discriminator is the only new typed field; its … references are validated against the release-scoped catalog" (83) | No | No release-scoped catalog exists (row 14) | (i) | Mark as target T2 |
| 26 | Same command id and digest returns the original receipt after authorization is rechecked; revoked read returns no data; changed payload is a conflict (83, 137) | Yes | `agents.go:240-270`: advisory lock, digest compare (`ErrConflict`), `core.Require(... PermAgentsRead)`, a deleted agent returns the receipt alone (`:256-260`) | ok | Add the key: `(account_id, subject_user_id, command_id)` (`…command_receipts.sql:13`) |
| 27 | "Missing model references fail with a stable field path and do not leave partial rows" (83) | Not verified here | `ROBOTELOS-AGENT-PROGRESS.md:30` records the atomic receipt as Done with proof I01; I did not read the field-path code | unverified | Keep, cite the proof id |
| 28 | Status API reports desired and observed separately; "does not claim that a deployment is healthy merely because it exists" (85) | Yes | Comment and fields `platform.proto:627-634`: "readiness is never inferred from delivery" | ok | None |
| 29 | `robotelos apply --account acct_123 --file agent.yaml --command-id req_01` (91) | No | The flag is `-f`; there is no `--file` and no `--command-id` (`resources.go:66-71`); `buildApplyAgent` calls `CreateAgent` without `CommandId` (`resources.go`, the `CreateAgentRequest` literal in `buildApplyAgent`) | (iii) for `--file`; (i) for the command id if CLI retries should be safe | `robotelos apply -f agent.yaml [--account ID]`. Decide whether `apply` derives a command id (Q10) |
| 30 | `robotelos request receipt get --account acct_123 req_01` (94) | No | No such command (`platformCommandForMethod`, `platformcmds.go:63-140`) and no receipt-read RPC (service list of `platform.proto:22-70`). A receipt is read by repeating `CreateAgent` with the same id | (ii), minor: the doc promises a lookup the API does not have and does not need | Remove the command. State that replay is the lookup |
| 31 | `robotelos agent status --account acct_123 agent_456 --environment dev --output yaml` (97) | No | The command is `get rollout` (`platformcmds.go:81, 86`); output formats are `text` and `json` (`resources.go:68`) | (iii) | `robotelos get rollout <agent> --env dev -o json` (verify the exact flags when rewriting) |
| 32 | "CLI maps to the same application operation and authorization as API/UI/MCP" (100) | Yes as a rule, enforced by tests | Parity maps: `platformCommandForMethod` (`platformcmds.go:60-63`), `AuthoringToolForMethod` (`ri/mcpapi/models.go:70`) | ok, with the exceptions of rows 11 and 29 | None |
| 33 | "The public SDK should expose … `AgentSpec`, `GoalRef`, typed strategy configs, capability references, command receipts, and status conditions" (104) | Mostly no | `AgentSpec` exists twice with different meanings: `controlplanev1.AgentSpec` (`platform.proto:238`) and `server.AgentSpec` (`protocol/server/server.go:39`, "registers an agent that conversations can reference by ID"). `GoalRef`: no match in any `.go` file. Typed strategy configs, capability references, status conditions: rows 9, 14, 23 | (ii): the public surface is not defined, and one name already has two meanings | Rewrite section 5 against the SDK map of section 1.3 |
| 34 | "It should not expose Genkit or ADK types" (104) | Yes | ReAct plan Q1; `ri/models/tools.go:50-62` uses its own `ToolModelRequest`/`ToolModelResponse` | ok | None |
| 35 | "A strategy adapter receives a pinned execution context and returns a normalized proposal, answer, or manual tool request; it cannot directly dispatch effects" (104) | Principle holds; shape superseded | The accepted shape is the harness message set: `react.Next(view, spec)` returns `Model`, `Invoke`, `Emit`, `Yield` (plan Q2, 3.3) | (iii) against the accepted decision | Replace by the message set (ADR 0002; `docs/architecture/engine-and-harness.md:45-46, 85`) |
| 36 | `type Strategy interface { Step(context.Context, StepInput) (StepProposal, error) }` (109-111) | No, and rejected | Plan 3.1: "No Go interface is added for 'strategy': there is one producer today (AGENTS.md: an interface only at a real seam)". None of the packages `ri/steps`, `ri/react` exists yet (directory check) | (iii): superseded before it was built | Delete the interface. Describe `steps` (values) and the executor |
| 37 | "The engine owns invocation retries, continuation, fencing, and durable state" (114) | Yes | ADR 0002; plan Q1, Q2 | ok | None |
| 38 | Genkit with `WithReturnToolRequests(true)`; Robotelos authorizes, records, dispatches; skills explicit and pinned; no ADK (118-120) | Yes for the adapter; the loop is not built | `(*Models).RequestTools` `ri/models/tools.go:65` has no production caller (search for `RequestTools(` outside tests: the definition only) | ok; (i) for the loop | Shorten to a pointer to ADR 0009 and ADR-MA-005 |
| 39 | "Version the AgentSpec schema and each strategy contract independently" (124) | No | One release `schemaVersion` (4) covers everything (`compile.go:35, 176`); there is no per-strategy contract version. The proto package is `v1` | (ii): a rule that has no mechanism and no stated need | Drop, or state the trigger (Q2) |
| 40 | "Published releases are immutable and pin resolved strategy/config, model, policy, environment, capabilities, skills, and catalog revision" (125) | Partly | Artifact keys: `schemaVersion, agent, model, prompt, personality, skills, tools, subAgents, settings` (`compile.go:176-186`). Pinned: strategy, model, prompt, skills, tools with their server contract, sub-agents. **Not** pinned and wrongly listed: policy, capabilities, catalog revision (do not exist), **environment** (deliberately excluded: "one release is the same artifact in every environment", `compile.go` `ServerRef` comment; `docs/architecture/mcp-servers-slice.md:23`) | (iii) for environment (contradicts an owner decision of 2026-11-19); (i) for capabilities/catalog | Rewrite: the release pins content; the **rollout generation** pins the environment-specific connections (`agent_rollout_connections`, `…deployment_connections.sql:12-28`; `fleet.Item.Connections`, `fleet/types.go`) |
| 41 | Stable error codes for invalid reference, unauthorized scope, unsupported strategy version, key conflict, stale draft, approval required (127) | Partly | `ABORTED` with `ErrorInfo VERSION_CONFLICT` is documented (`platform.proto:534, 555`); I did not verify a code list for the others | unverified | Replace by the real `ErrorInfo` reasons after reading `platformapi.toStatus` |
| 42 | "Do not reveal whether a cross-tenant model/capability exists" (128) | Yes for agents' pins | `agents-slice.md`: "A tool, a server or a version of another account is refused as one that does not exist" | ok (document-level evidence) | None |
| 43 | Conformance 3: "the data plane rejects schema metadata that disagrees with the artifact" (134) | Yes | `fleet/types.go` `ReleaseStrategy`: "release metadata says %d, artifact says %d" | ok | None |
| 44 | Conformance 8, 9: tool requests need policy and ledger admission; `UNKNOWN` stays uncertain (139-140) | Target; nothing built for ReAct | Plan status line: "Nothing is built" | (i) | Point to plan 3.5 and slices 5, 8, 9 |

**Count.** 44 statements: 18 match (rows 3, 4, 5, 7, 16, 17, 18, 20, 22, 24, 26, 28, 32, 34, 37, 38, 42, 43); 13 are stale documentation (1, 6, 8, 12, 13, 15, 21, 23, 29, 31, 35, 36, 40; of these 6, 29 and 40 also carry an implementation gap); 4 are implementation gaps against a sound target (2, 11, 25, 44); 5 are architectural deficiencies (9, 19, 30, 33, 39); 2 are mixed stale or gap plus deficiency (10, 14); 2 are unverified (27, 41).

### 1.2 What `SDK-DESIGN` does not say and must (missing, all VERIFIED as existing or accepted)

| Missing | Evidence it exists or is decided |
|---|---|
| Versions: `CreateAgentVersion(expected_revision, preview)`, `AgentVersion {number, status published/preview/retired, release_id, digest, schema_version}`, `GetAgentRelease` | `platform.proto:43-49, 327-344, 463-470` |
| The two locks: draft `revision`, agent `version`, `force` | `platform.proto:317-325, 411-443` |
| Scope `team`/`personal`, `owner_user_id`, what each may pin | `platform.proto:310-314`; `agents-slice.md` "What a team agent pins" |
| `sub_agent_version_ids` | `platform.proto:265-270`; `agent_version_agents` table |
| `personality_version_id`, `temperature`, `max_steps`, `max_output_tokens`, `execution_type` | `platform.proto:244-251` |
| MCP server = contract and tool catalog (versioned); binding = address and `secret_ref` per environment (versioned); the deployment pins the binding version | `mcp_servers.proto:153-239`; `db/control/migrations/20261118360000_mcp_servers.sql:141-183`; `…deployment_connections.sql` |
| Skills allow tools (`tool_ids`); a server a pinned skill uses is pinned too | `skills.proto:124-125, 140-141`; `skill_version_tools` (`…mcp_servers.sql:497-504`); `platform.proto:271` |
| Deploying: `AgentRollout` per agent and environment (`spec.version`, rollout strategy `immediate`/`canary`/`blueGreen`, `paused`), `Promotion` derived on gated environments, `Evaluation`, `Environment` policy | `platform.proto:148-186, 729-799`; `resources.go:48-54`; ADR 0018 d.1-3, 16 |
| Preview versions (dev only, never promoted) | `platform.proto:467-469`; ADR 0018 d.17 |
| Visibility `public`/`internal` | Column exists (`…control_plane_resources.sql:229, 242`); no Go, proto or fleet code reads it (search: only the migration); decided in ReAct plan D1 answer |
| Typed ports | `taskplanner.PortType`, `InputTypes`, `OutputTypes` (`ri/planning/taskplanner/plan.go:50-66`), Go literals only |
| Harness message set `Model`/`Invoke`/`Emit`/`Yield` | ADR 0002; `engine-and-harness.md:45-46, 85`; plan Q2. Not in code: `harness.proto:16-24` is unary `Start`/`Inspect`; no `Emit` or `Yield` symbol in `agent-sdk`, `harness`, `api/proto` |
| Capability = contract plus binding (`native`, `wasm`, `mcp`, `http`, `agent`), resolved into the release | Study 4.2, decision 1; plan S-b, S-c |
| R-DYN: everything per agent or release is read at run time from the release store | Plan 1a |

### 1.3 Does the document still align? What should the SDK look like?

**Plain answer.** No. The API section is right in substance and wrong in names; the manifest and CLI sections would be refused by the tools as written; the strategy interface was superseded on 2026-11-25; the persistence statement about what a release pins contradicts the owner's decision of 2026-11-19 on environments.

**"SDK" means six things in the repository today (VERIFIED).**

| Name | Where | State |
|---|---|---|
| Client SDK | `protocol/client`, `protocol/client/robotelos` | Built (`sdk-strategy.md:3`) |
| Server SDK | `protocol/server` (`Agent` port: `Reply`, `Resume`, `server.go:33-36`; `TextAgent`, `textagent.go:25`) | Built |
| Test SDK, Conformance SDK | `protocol/protocoltest`, `protocol/conformance` | The directories exist; "built" is the document's claim (`sdk-strategy.md:3, 66-68`), not checked further |
| Agent SDK (code authoring) | `agent-sdk/robotelos/agent/agent.go`: `Agent[I,O]`, `Context {Capabilities, Checkpoints}`, `CapabilityInvoker.Invoke` | No importer anywhere (search). `docs/README.md:82` lists "the `agent-sdk` checkpoint store" as legacy; ADR 0001:111 says it "is pending the agent authoring-model decision" |
| Execution SDK | `execution-sdk` (`Provider`: `Inspect`, `Invoke`, `Cancel`) | Withdrawn (ADR 0001:110-111); only its own conformance package imports it |
| "SDK design" (this document) | Control API authoring contract | Not an SDK |

**Recommended shape (proposal, not built).** Replace `SDK-DESIGN` by one document, "Agent authoring and deployment contract", with three layers and one rule each.

1. **Resource model (authoritative: the protos).** One table: resource, API service, versioned or not, what pins it, where it is stored.

| Resource | Service | Versioned | Pinned by | Store |
|---|---|---|---|---|
| Model | `Models` | yes (`ai_model_versions`) | agent version | control DB; credential `secret://models/<id>` |
| Prompt, Personality | `Prompts` | yes | agent version | control DB |
| Skill | `Skills` | yes; a version allows tools | agent version | control DB |
| MCP server | `McpServers` | yes: contract and tool catalog | agent version (one server version per server, tool names) | control DB |
| MCP binding | `McpServers` | yes: address, `secret_ref` | **rollout generation**, not the agent | control DB, then `fleet.Item.Connections` |
| Capability (target) | new | yes: contract (schema, typed ports, kind, retry safety) and binding | agent version | missing |
| Agent | `Agents` | record (lock `version`) plus draft (lock `revision`) | | `agents`, `agent_versions` |
| Agent version | `Agents` | immutable; `published`, `preview`, `retired` | rollout | `agent_versions`, link tables |
| Release | `Agents.GetAgentRelease` | immutable, content-addressed, schema 4 | rollout generation; a conversation pins it | `agent_releases` (control), `compiled_releases`, `serving_releases`, `conversation_releases` (data) |
| Environment | `Deployments` | lock `version` | | `environments` |
| AgentRollout | `AgentRollouts` | `generation` | | rollout tables, `agent_rollout_connections` |
| Promotion, Evaluation | `Promotions`, `Deployments` | derived / append-only | | `promotion_requests`, `promotion_approvals`, `evaluation_results` |

2. **Declarative surface (`robotelos apply -f`, `robotelos.io/v1`).** Kinds today: `Agent`, `AgentVersion`, `AgentRollout`, `Evaluation`, `Environment` (`resources.go:48-54`). Models, prompts, skills and MCP servers have verb commands only (`platformcmds.go:109-133`). The user path that works today is: create model, prompt, skill, MCP server with its first binding; `apply Agent` (create or update the draft); `apply AgentVersion` (freeze, optionally `preview`); `apply AgentRollout` (version, environment, rollout strategy); approve the promotion if the environment is gated; `get rollout`. The document should show exactly this path with real keys. Additions the accepted decisions require: `spec.strategy: goal_task|react` on `Agent`; `metadata.visibility: public|internal` on `Agent` (a property of the agent and of the deployment item, not of the release: plan D1 answer); kind `Capability` (Study 7, item 1); capability pins on `Agent`.

3. **Execution contract (engine side, not a customer SDK in round one).** The message set `Model`, `Invoke`, `Emit`, `Yield` as Go values in `ri/steps` (plan 3.1, 3.3); providers keyed by binding type (plan S-b; Study 4.2); no `Strategy` interface. A public code-authoring SDK (`agent-sdk`) is a later product of track T3 (remote harness): until the owner decides the authoring model, the document should say that `agent-sdk` is not a supported surface (Q4).

**Naming rules the rewrite should fix (all VERIFIED collisions).**
- "strategy" names the execution strategy of an agent (`AgentSpec.strategy`, column `execution_strategy`) and the rollout strategy (`AgentRolloutSpec.strategy`, `platform.proto:737`). Both are `spec.strategy` in a manifest of a different kind. A third, older field `execution_type` (`standard`/`state_machine`, `platform.proto:251`) overlaps the first.
- `AgentSpec` is two public types (row 33).
- "binding" means the per-environment connection of an MCP server (`McpBinding`) and, in the Study, the implementation type of a capability (`implementation.type`). The Study's sense is new and collides with the built one.
- "visibility" is two columns with two vocabularies: `agents.visibility` (`public`/`internal`, default `internal`) and `agent_versions.visibility` (default `private`, no check; `…control_plane_resources.sql:270`). Neither is read by code.

---

## 2. The other core documents

### 2.1 `ROBOTELOS-AGENT-PRD.md`

| Statement (line) | Verdict | Evidence | Class |
|---|---|---|---|
| Rule 9, FR-2: omitted strategy is Goal/Task, release pins it, ReAct refused until wired (31, 45-47) | Matches today; "refused" expires with ReAct slice 12 | Section 1.1 rows 5, 16 | ok / will be (iii) |
| FR-2: "Bind model, tools/capabilities, skills, **policy, and environment** to an immutable release" (48) | Contradicted by code and by the 2026-11-19 decision: the release holds no environment data and no policy | `compile.go:176-186`; `mcp-servers-slice.md:23` | (iii) |
| FR-2, FR-3: "Resolve runtime capabilities from the release-scoped catalog"; "typed capability graph" (48, 54) | Not built; accepted as direction (Study d.1). "Graph" is stronger than what was accepted: the Study accepts a resource with contract and binding, not a graph | `engine_role.go:272-317`; Study 4.2 | (i); (ii) for "graph" (under-specified) |
| FR-4: Genkit manual tool requests; Robotelos authorizes and records (61-63) | Matches the plan (Q1) | Plan 1 | ok |
| FR-4: "Skills are explicit, versioned, tenant-authorized instruction material" (62) | Matches code and plan. It **contradicts `docs/PRD.md` 5.3**: "A Skill is one versioned way to realize it [a Semantic Capability]" | `skills.proto:79-80`; Study 10: "Skills are not an execution model" | (ii): two product documents define Skill differently |
| FR-5: same operations through API, CLI, UI, MCP (69) | Rule holds; strategy and command id are not on CLI/MCP | Section 1.1 rows 11, 29 | (i) |
| B1 acceptance (86-92) | Built | `ROBOTELOS-AGENT-PROGRESS.md:30` | (iii): still worded as future |
| Missing | Approval as obligation plus surface with the engine's TTL (Q12, Q13); step limit and forced final answer (Q6); `forwardUserToken` fails closed (Q7); visibility `public`/`internal` and who may reach an agent (D1); R-DYN; skill scope gate (Q4); capability binding types | Plan 1, 1a, 4 | missing decisions |

### 2.2 `ROBOTELOS-AGENT-ARCHITECTURE.md`

| Statement (line) | Verdict | Evidence | Class |
|---|---|---|---|
| Section 1 diagram: "Release-scoped catalog and typed capability graph"; "Shared Broker" (16-26) | Target, not built; the engine process is the Broker | Study F1; `engine-and-harness.md` section 2 (quoted in Study 5.1) | (i); label the diagram as target |
| Section 2 table: "Agent runtime adapter: one strategy step" (41) | Superseded by the step executor and message set | Plan 3.1-3.4 | (iii) |
| Section 3: "At release publication, resolve selected capabilities and skills against the release-scoped catalog and its typed graph in PostgreSQL" (51) | Skills are resolved at publish (built); capabilities are not | `agents.go` `readSkills` (plan fact 5); row 14 | (i) |
| Section 4: "Expose a typed strategy discriminator … for example `goal_task` or `react`" (69) | Built | Row 3 | (iii): tense |
| Section 5: receipt key and replay rules (77-79) | Match | Row 26 | ok |
| Section 5: "An execution pins Agent release, strategy/config, **policy, environment**, model, and catalog revision" (81) | A conversation pins a release (`conversation_releases`, `db/data/migrations/20261118200000_conversation_releases.sql:12`); policy, environment and catalog revision are not pinned | Row 40 | (iii) / (i) |
| Section 7 CLI: `--file`, `--command-id`, `robotelos agent draft get`, `robotelos agent status` (98-100) | None exists; real: `apply -f`, `get draft`, `get rollout` | `platformcmds.go:66-86` | (iii) |
| Section 8 sequence: "Strategy adapter", "Broker" as separate participant, single request per step (105-127) | Superseded: Operation keys `m<k>`, `m<k>/t<i>`, `r/approval/…`, `r/say/…`; approval is a `Yield` with a wait row | Plan 3.3, 3.7 | (iii) |
| Section 9 increment boundary: B1 then A (131) | Both exist | Rows 20, 23 | (iii) |
| Missing | The five execution columns reduced to four providers; `engine.Provider` and `hosts.ExecutionHost` as the only two abstractions; binding lookup from the pinned release; wasm worker role; "Agent Harness" box renamed "Engine" (Study d.2, d.3, d.6, d.14); agent directory, visibility, `AllowedSubject` (plan D1); serving connections and secret resolver (plan Q5); one external call per claim (D3) | Study 4.1, 12; plan 3, 4 | missing decisions |

### 2.3 `ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md`

| Statement (line) | Verdict | Evidence | Class |
|---|---|---|---|
| "Status: proposed, 2026-11-21 … not authorization to begin production work before … staged review" (3-5); phase 0 gate (62) | The gate was never closed and work proceeded far past it | `ROBOTELOS-AGENT-PROGRESS.md:14`: "Done (written), **not review-accepted** … the review gate in the plan is still open"; ledger rows E15 and E19 of the same file (lines 238, 242) record passed work | (iii) |
| Worktree progress: strategy authoring built; releases schema 4 (24-34) | Matches | Rows 3, 5 | ok |
| "The model adapter now has a Genkit Go ReAct step that … accepts recorded request/result history" (36-38) | True for tool exchanges (`ToolModelRequest.History []ToolExchange`, `ri/models/tools.go:50-55`). The ReAct plan's fact 3 says it "has no field for earlier turns (`:50-55`)"; both are right only if "earlier turns" means conversation messages. The plan's wording is imprecise | `tools.go:44-55` | ok here; a wording defect in the ReAct plan |
| "CLI/MCP parity remain pending" (39) | Still true | Row 11 | ok |
| Phase 3: "resolve typed definitions/relationships from the versioned PostgreSQL semantic graph" (65) | Not built; superseded in form by the Study's `Capability` resource | Study 4.2, 7 | (ii): "semantic graph" was never specified; (i) for the catalog |
| Phase 5: "Run a bounded comparison against Google ADK on matched tasks" (67) | Contradicted: plan Q1 "No ADK"; `SDK-DESIGN` 120 "comparison is complete" | Plan 1 | (iii) |
| Phase 5: "**The ReAct runtime adds no data-plane table**" and the table list (`robotelos_executions`, `robotelos_dispatch_outbox`, …) (67) | Contradicted in letter by plan Q5: new data table `serving_connections` (slice 13). The list names legacy tables (`docs/README.md:82` calls the old dispatch outbox legacy) and omits the ones the plan uses: `robotelos_engine_runs`, `robotelos_engine_waits`, `robotelos_engine_commands` (all exist in `db/migrations`) | Plan Q2, Q5, 3.3, 3.7 | (iii); the rule needs restating: no new **engine** table |
| Phases 6-9 | Not checked against code in this workstream | | unverified |
| Missing | The 35 ReAct slices and phases A-H; Study roadmap phases 0-5; the order "capabilities as resources before any Wasm" | Plan 6; Study 8.1 | missing |

### 2.4 `MCP-CAPABILITY-INVENTORY.md`

| Statement (line) | Verdict | Evidence | Class |
|---|---|---|---|
| "223 tool keys" | Not rechecked (earlier repository out of scope) | | unverified |
| "Built as capabilities … 21 reads and 7 writes" (5-7) | Consistent with `ri/capabilities/platform/catalog.go:62-122` (ids `platform.*`); count not recounted | | ok (not recounted) |
| Models rows `create-ai-model`, `update-ai-model`, `delete-ai-model`: Go API "—" (file lines 61-63) | Contradicted: `Models.CreateModel`, `UpdateModel`, `DeleteModel`, `ArchiveModel` exist. The document's own crosswalk says "`Models` model list/get/create/update/archive/delete" | `models.proto:34-63`; inventory line 251 | (iii), internal contradiction |
| Persona and mock-user rows (`create-persona` … `delete-mock-user`): "—" | Contradicted: services `Personas` and `MockUsers` exist and `docs/README.md` lists their slice as a migration of the earlier version feature | `test_fixtures.proto:16-54`; `docs/architecture/personas-mock-users-slice.md` | (iii) |
| Workspace rows (`list-workspace-members`, `invite-workspace-members`, `delete-workspace-invitation`, `accept-workspace-invitation`): "—" | Go RPCs of the same purpose exist by name: `Accounts.GetAccountMembers`, `CreateAccountInvitation`, `RevokeAccountInvitation`, `AcceptInvitation`. INFERRED candidates: I did not compare semantics, and the inventory itself warns that `Accounts` is "not a general workspace/member administration substitute" (line 255) | `accounts.proto:39-58` | (iii), candidate column incomplete |
| `get-agent-version`: "No exact RPC" | A candidate exists: `Agents.GetAgentRelease(account, agent, version)` returns the version and its artifact | `platform.proto:49, 340-344, 488-492` | (iii) |
| MCP rows: "McpServers API (server/tool/binding subset)" for `list-mcp-server-targets`, `set-mcp-server-target` | The RPC is not named; the `McpBinding` RPCs are the likely counterpart (INFERRED from the name "target") | `mcp_servers.proto:110-146` | (iii), imprecise |
| Not present in the crosswalk | `Channels`, `VoiceCatalog`, `Personas`, `MockUsers`, `PlatformAdmin` services | `channels.proto:18`, `voice_catalog.proto:14`, `test_fixtures.proto`, `admin.proto:18` | (iii) |
| Missing | The inventory is the input of the accepted capability decision: each operation that becomes an agent capability is a `Capability` with binding `native` or `mcp`. The document has no column for binding type or read-only flag, which the ReAct `UNKNOWN` rule depends on (plan 3.5) | Study 4.2; plan 3.5 | missing decision |

### 2.5 `ROBOTELOS-AGENT-CURRENT-STATE.md`

| Statement (line) | Verdict | Evidence | Class |
|---|---|---|---|
| Snapshot "`c0c4b11` (worktree `codex/goal-planner-implementation`)" (3-4) | Stale: the branch is `feat/goal-agent-unified`, head `50490a6b` at the end of this review (other sessions commit on it) | `git log --oneline -1` | (iii) |
| "The runtime also supports a separately configured ReAct agent with pinned skills and tools using Genkit Go" (16-17); table row "ReAct runtime: Separate configured mode. Runtime configuration supports a ReAct-style agent" (42) | **Contradicted by code and by the ReAct plan.** `react` is refused in four files at six checks (section 1.1 row 16); the plan says "Nothing is built" | `fleet/agent.go:372, 421`; plan status line | (iii), harmful |
| "Semantic capabilities: … Postgres-backed capability records exist (`runtime/dataplane/capabilities`, …, **control-plane capability APIs**)" (41) | **Contradicted.** No control-plane capability API or table exists; the catalog is Go literals. `db/migrations` mentions capabilities only as a column of engine operations and goals tables | `ri/capabilities/registry.go:24-33`; `models.proto:97`; Study F1 | (iii), harmful |
| "Control API … expose Accounts, Agents, Deployments, Models, Prompts, Skills, MCP servers and platform lifecycle APIs" (47) | True, incomplete: also `AgentRollouts`, `Promotions`, `Fleets`, `Channels`, `Personas`, `MockUsers`, `VoiceCatalog`, `PlatformAdmin`, `Audit`, `Permissions` | service list of `api/proto/robotelos/controlplane/v1/*.proto` | (iii) |
| "The 10 Accounts MCP tools" (95) | `Accounts` has 11 RPCs today | `accounts.proto:17-73` | (iii), unverified for the tool count |
| "Agent authoring and pins: Go supports versioned agent definitions, model/prompt/skill/MCP server pins, deployment and release APIs" (51) | Matches | Section 1.3 table | ok |
| "Google ADK remains a comparison point; … no completed benchmark" (18-19, 158-159) | Superseded: plan Q1 "No ADK"; `SDK-DESIGN` 120 says the comparison is complete | Plan 1 | (iii), three documents disagree |
| "Task Planner: Implemented, evolving"; "Behavior Tree / progression: Partial" (39-40) | Not rechecked here; the Study says "Behavior tree beyond a sequence" is a gap | Study 1.3 | unverified |
| Missing | The ReAct plan, the Study and all 2026-11-25 decisions; the release store and rollouts as built (canary, blue/green, connections) | | missing |

### 2.6 Adjacent documents (brief)

| Document | Finding | Evidence | Class |
|---|---|---|---|
| `sdk-strategy.md` | The status sentence is garbled ("Steps 2 and 3 … are built … as well as step 2"). The Server SDK row lists "`agent-sdk` for agents", but the server's agent port is `server.Agent` and nothing imports `agent-sdk`. Step 5 plans to document `agent-sdk` although `docs/README.md:82` calls its checkpoint store legacy | `sdk-strategy.md:3, 11, 76`; `protocol/server/server.go:33-36` | (iii); (ii) for the undecided role of `agent-sdk` |
| `agents-slice.md` | "The release (schema 3)": code is 4. "A personal agent is not deployed … `deploy` refuses": the code deploys it for its owner. "The deployment half (6b) … is not built here": the connection pins exist | `compile.go:35`; `ri/controlplane/deploy/deploy.go:287-289, 351-352`; `…deployment_connections.sql` | (iii) |
| `platform.proto:311` | Comment: "A personal agent is seen by its owner only, and is never deployed" | `deploy.go:287-289` | (iii) in the contract itself |
| `platform.proto:247` | Comment: "1 to 50. Unset is 20". The service stores `NULL` when unset (`agents.go:785` passes `spec.MaxSteps`), the release omits the key (`compile.go:508-510`), and no reader applies 20. The ReAct plan decides default 10 (Q6) | as cited | (ii): two defaults, neither enforced |
| `models-slice.md:58`, `mcp-servers-slice.md:100` | "`releases.SchemaVersion` is 2" / "are 3" | `compile.go:35` | (iii) |
| `skills-slice.md:22` | "`metadata` stays what the compiler reads: the web UI does not write it". Plan Q3 writes `metadata.name` and `metadata.description` at compile time and lets them overwrite a tenant's keys (slice 26) | Plan Q3, slice 26 | to update when slice 26 lands |
| ADR 0013, 0014, 0018 | Status "Proposed" although their decisions are built (two databases, release store, rollouts, canary) | `db/data/migrations/*`; ADR 0018 d.16 "slices 1 to 4 built" | (iii): status |
| ADR 0016 d.12 | "A reference is a logical name; the environment binding maps it to a locator" | Matches `secret://mcp-bindings/<id>` and the plan's file resolver (3.10) | ok |
| `docs/PRD.md` 5.1 | Names `AgentDefinition`, `EnvironmentRevision`, `Deployment`, `ChannelRouting`, "capability bindings" | Built names: `Agent`, `AgentVersion`, `Environment`, `AgentRollout` (`platform.proto`); a `Channels` catalog exists (`channels.proto:18`) but no `ChannelRouting`, `AgentDefinition` or `EnvironmentRevision` message; no capability binding exists | (iii) for names; (i) for capability bindings |

---

## 3. Gap lists

### 3.1 Implementation gaps (the target is sound and decided or uncontested)

| Id | Gap | Evidence | Owner decision needed? |
|---|---|---|---|
| G1 | No `Capability` control-plane resource, store, API, CLI kind or MCP tool; the catalog and providers are compiled in | `ri/capabilities/registry.go:24-33`; `engine_role.go:272-317`; no capability table in `db/control/migrations` | Shape only (Q1) |
| G2 | The release carries no `capabilities[]`; `engine.Config.Providers` is keyed by capability id, not by binding type | `compile.go:176-186`; `ri/engine/types.go:181` | No (Study d.1, plan S-b) |
| G3 | ReAct runtime: none of `ri/steps`, `ri/react`, `ri/mcptools`, `ri/reactagent`, `ri/toolschema` exists; `RequestTools` has no production caller | directory check; search for `RequestTools(` | No; D1-D4 gate individual slices |
| G4 | Strategy cannot be authored through the CLI manifest or the MCP tool | `platformcmds.go:388-404`; `ri/mcpapi/agents.go` | No |
| G5 | `agents.visibility` is stored and unused: no proto field, no service code, no fleet item field, no release-store column | search for "visibility": the migration only | Default and migration (Q3) |
| G6 | Connections stop at the fleet: no data-plane table, no secret resolver | Plan fact 7; `db/data/migrations` has 7 files, none for connections | No (Q5 answered) |
| G7 | The gateway serves a static agent; no directory from the release store | Plan fact 8 | D1 answered in the plan |
| G8 | The harness contract is unary; the message set exists only in documents | `harness.proto:16-24` | No (later transport, S-a) |
| G9 | `CreateAgent` command id is not used by the CLI or the MCP tool, so their retries are not idempotent | `resources.go` `buildApplyAgent`; `ri/mcpapi/agents.go:241-247` | Yes, small (Q10) |
| G10 | Typed ports exist only on compiled-in capabilities; no resource or manifest carries them | `plan.go:50-66` | Part of Q1 |
| G11 | Per-account execution policy: every account may use the whole catalog (`Policy: allowAll{}`) | `engine_role.go:256` | No (Study 7) |
| G12 | `apiVersion` of a manifest is not validated | `platformcmds.go:379`; no check | Q9 |

### 3.2 Architectural deficiencies (the target is wrong, inconsistent or under-specified)

| Id | Deficiency | Evidence | Proposed owner decision |
|---|---|---|---|
| A1 | **How an agent references a capability is undefined.** `SDK-DESIGN` shows name strings; every other dependency is pinned by version id; the Study shows the resource but not the pin on the agent; MCP tools are already selected by `(server version, tool name)`. It is also undefined whether an MCP tool **is** a capability (Study: binding `mcp`) or stays a separate `tools[]` list beside `capabilities[]` (plan T2 keeps both) | `SDK-DESIGN` 33-35; Study 4.2; plan 3.3, T2 | Q1 |
| A2 | **Strategy shape: tagged union with config versus scalar enum.** Document and code disagree; "version each strategy contract independently" has no mechanism | Rows 9, 39 | Q2 |
| A3 | **Two definitions of Skill.** `docs/PRD.md` 5.3: a skill realizes a semantic capability. Built and planned: a skill is instruction text that narrows the tool set | `docs/PRD.md` 5.3; `skills.proto:79-80`; plan 3.9; Study 10 | Q5 |
| A4 | **Visibility default.** The column defaults to `internal`; the D1 answer makes `internal` unreachable for clients. Applied literally, every existing agent becomes unreachable when slice 16a lands (INFERRED from the default and the D1 rule) | `…control_plane_resources.sql:229`; plan D1 answer | Q3 |
| A5 | **`max_steps` has two defaults and none is enforced** (20 in the proto comment and column default, 10 in the ReAct plan) | Section 2.6 | Q6 |
| A6 | **The role of `agent-sdk` is undecided** and three documents treat it differently (planned, legacy, pending) | Section 1.3 | Q4 |
| A7 | **"Semantic capability graph in PostgreSQL" was never specified** and the accepted Study replaces it with a resource carrying contract and binding. ADR-MA-004 still says "typed graph"; ADR-X2 "confirms" it while describing something narrower | ADR-MA-004; Study 9 ADR-X2; `ROBOTELOS-AGENT-ARCHITECTURE.md:51` | Fold MA-004 and X2 into one ADR without the word graph, or define the graph (Q7) |
| A8 | **Three overlapping execution selectors on one agent:** `execution_type` (`standard`/`state_machine`), `strategy` (`goal_task`/`react`), and for sub-agents an `agent` binding. `state_machine` plus an explicit strategy is refused, `state_machine` alone runs as `goal_task` | `platform.proto:251, 275`; `agents.go:200-209` | Retire `execution_type` or state what `state_machine` means in the Go runtime (Q8) |
| A9 | **Untyped execution parameters.** A tool deadline the engine enforces is read from the free-form `runtime_behavior` | Row 19 | Q8 |
| A10 | **Name collisions** in public or soon-public vocabulary: strategy (2), `AgentSpec` (2), binding (2), visibility (2) | Section 1.3 | Glossary in the target set; rename the Study's "binding" to "implementation" (its own YAML key) |
| A11 | **`SDK-DESIGN` promises a receipt-lookup command and independent status conditions that the API does not have** | Rows 23, 30 | Drop both from the target |
| A12 | **Dynamic sub-agents versus visibility.** `sub_agent_version_ids` pins exist and are compiled into the release (`subAgents`), while `call_agent` is out of scope and "will use the same release store without the visibility filter". Whether a pinned sub-agent must itself be deployed in the environment is not stated; the release pins a sub-agent by release digest, not by deployment | `platform.proto:265-270`; `compile.go` `SubAgentRef`; plan D1 answer, section 10 | Decide before T3; not urgent |

---

## 4. Folding the two new documents into the target set

### 4.1 What becomes what

| Source | Becomes | Target location |
|---|---|---|
| ReAct plan section 1 (Q0-Q13, S-a to S-e, Obs) and 1a (R-DYN) | **ADRs.** One decision each, short | See 4.2 |
| ReAct plan section 3 (packages, message set, keys, step rule, `UNKNOWN`, lease, approvals, budgets, skills, MCP tools, wiring, turn path, telemetry) | **Architecture text**, rewritten in the present tense as the design of the `react` strategy | `ROBOTELOS-AGENT-ARCHITECTURE.md`: replace sections 4 and 8; new section "Step executor and message set"; new section "Agent directory, visibility and admission" |
| ReAct plan section 2 (verified facts) | Stays in the plan; facts 5-8 and 14 also feed a refreshed `ROBOTELOS-AGENT-CURRENT-STATE.md` | plan; current state |
| ReAct plan sections 4 (D1-D4), 12 (open items) | Owner decision log until answered, then ADRs | plan until answered |
| ReAct plan sections 5, 6, 8, 9, 11, 13 | **Plan and tasks.** No architecture text | `REACT-STRATEGY-PLAN.md`, `REACT-STRATEGY-TASKS.md` |
| ReAct plan section 7 (tracks T1-T4) | Roadmap rows | `ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md`, merged with Study 8.1 |
| ReAct plan section 10 (out of scope) | A "not in round one" list in the architecture document | architecture |
| Study sections 1.2 (F1-F8), 1.3 | Current state | `ROBOTELOS-AGENT-CURRENT-STATE.md` |
| Study sections 2, 3 (technology evaluation) | **Stays a study** (background, with its "unmeasured" marks). Not architecture text | keep the file; link from the ADRs as evidence |
| Study section 4 (target architecture: component view, contract and binding, wasm provider, sandbox provider, one logical execution) | **Architecture text** | `ROBOTELOS-AGENT-ARCHITECTURE.md`: replace the section 1 diagram by Study 4.1 (box named "Engine"); new section "Capabilities: contract, binding, resolution" |
| Study section 5 (security) | Architecture text, short, plus ADR-X4 | architecture; ADR |
| Study section 7 (control-plane integration) | The resource-model document of section 1.3 above (kind `Capability`, artifact by digest, release `capabilities[]`) | the rewritten `SDK-DESIGN` |
| Study sections 8.1, 8.2, 8.3 | Plan (phases 0-5), benchmark and spike backlog, scenario catalog rows | implementation plan; `ROBOTELOS-AGENT-E2E-SCENARIOS.md` |
| Study section 9 (ADR-X1 to X8) and 12 (decisions 1-14) | **ADRs** | See 4.2 |
| Study section 10 | Already absorbed by the plan (S-a to S-e); delete after the fold | |

### 4.2 ADRs and overlaps with `ROBOTELOS-AGENT-ADRS.md`

| New decision | Overlap | Proposed action |
|---|---|---|
| Study ADR-X2, decision 1; plan S-c | **ADR-MA-004** ("Recommended; owner confirmation required") | The owner accepted it on 2026-11-25: set MA-004 to Accepted and replace its text by X2 (contract plus binding, resolved at release compile, providers keyed by binding type). Resolve A7 first |
| Plan Q1 (engine owns the loop, no ADK, no Genkit loop) | **ADR-MA-005**, ADR 0009 | MA-005 stays; delete "compare ADK" from its title and from `IMPLEMENTATION-PLAN` phase 5 and `CURRENT-STATE` |
| Plan Q2 (Operation ledger, in-process step executor, message set); Study decision 12 | **ADR-MA-005 "Storage (decision of 2026-11-22)"**: "Which of them carries which step is still to be designed" | The plan is that design. Replace the storage paragraph by the mapping of plan 3.3 and correct the table list (uses `robotelos_engine_runs`, `_operations`, `_waits`, `_commands`; adds `serving_connections` to the release store) |
| Plan `react` admitted (slice 12) | **ADR-MA-003** ("Recommended; owner confirmation required"; "refused at admission until its runtime is wired") | Set to Accepted (the enum is built and the owner planned the runtime); reword the refusal as the R-DYN rule f |
| Plan Q7, track T1 (`forwardUserToken` fails closed; Broker for delegated credentials later) | **ADR-MA-009** proposal point 2 ("opens a durable obligation asking the user to continue from a live session (`PENDING`, never a silent failure)") | **Conflict.** The plan settles a `FAILED(needs_live_session)` tool result and the model continues; MA-009 wants a durable obligation. Record the plan's rule as round one inside MA-009 and keep the obligation as the T1 target |
| Plan Q12, Q13, D2 (approval as obligation plus surface; engine TTL; no queue across runs) | ADR-MA-006 (RoboCoP canonical, A2UI projection), partly | New ADR "Approvals of tool calls" or a section of the architecture document; MA-006 unchanged |
| Plan D1 and its binding answer (directory from the release store, tenant isolation by token, visibility, `AllowedSubject`) | None in `ROBOTELOS-AGENT-ADRS.md`; touches ADR 0013 d.6 (admission reads local data) | New ADR "Agent directory and visibility". It changes a public type of `protocol/server` |
| Plan R-DYN | ADR 0013 d.5, d.6; ADR 0014 d.2, d.5 | New short ADR, or an amendment of ADR 0013, because it binds every later slice |
| Plan D3 (one external call per claim), Q9 | ADR 0002 (lease, fencing) | Amendment note on ADR 0002 once D3 is confirmed |
| Plan Q5, 3.10 (serving connections, file `SecretResolver`) | ADR 0005 d.8, ADR 0016 d.12-14 | Implementation note on ADR 0016; no new ADR |
| Study ADR-X1 (two abstractions, no third; delete `execution/providers`, `execution/runs`) | ADR 0001 (already withdraws the provider layer) | Amendment note on ADR 0001; also settles `execution-sdk` (delete) |
| Study ADR-X3 to X6, X8 (wazero directly, no customer Wasm in the engine process, no runwasi, no Component Model, artifacts by digest in PostgreSQL) | None | One new project ADR "Embedded Wasm for pure-function capabilities" with five decisions; status Accepted, "not scheduled before the capability resource and benchmarks B0-B3" |
| Study ADR-X7, decisions 9-11 (Substrate snapshots are a cache; workspace checkpoint; atespace mapping) | ADR 0001, ADR 0014 d.3-4 | New ADR only when workspace agents are in scope (Study decision 10) |
| Study decision 14 ("Agent Harness" box is "Engine") | Terminology | Glossary entry; fix `ROBOTELOS-AGENT-ARCHITECTURE.md` and the picture |

**Placement.** `ROBOTELOS-AGENT-ADRS.md` is a "Draft register" in which MA-009 alone is half the file and mixes decision, evidence, proposal and five implementation notes. The accepted decisions above bind the platform, not only Robotelos Agent. Recommendation: promote MA-003, MA-004 (as X2), MA-005 and MA-009 to numbered project ADRs under `docs/adr/` (0019 onward) and keep `ROBOTELOS-AGENT-ADRS.md` as an index with status and link (Q7).

### 4.3 Target document set (proposal)

| Document | Role after the fold |
|---|---|
| `ROBOTELOS-AGENT-PRD.md` | Requirements only; add the missing rules of 2.1; fix FR-2 |
| `ROBOTELOS-AGENT-ARCHITECTURE.md` | The one architecture text: component view (Study 4.1), capabilities, step executor, approvals, directory and visibility, security placement, not-in-round-one list |
| `ROBOTELOS-AGENT-SDK-DESIGN.md` | Renamed and rewritten as the authoring and deployment contract (section 1.3) |
| `docs/adr/00xx` | The decisions of 4.2 |
| `ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md` | One roadmap: Study phases 0-5 with ReAct phases A-H as phase 0; no status prose |
| `REACT-STRATEGY-PLAN.md`, `REACT-STRATEGY-TASKS.md` | Plan and checklist, minus sections 1 and 3 once folded |
| `EXECUTION-INFRASTRUCTURE-STUDY.md` | Background study, sections 2, 3, 6, 8.2 |
| `ROBOTELOS-AGENT-CURRENT-STATE.md` | Regenerated from code at a named commit; the two contradicted statements removed |
| `MCP-CAPABILITY-INVENTORY.md` | Crosswalk refreshed from the protos; new columns binding type and read-only |

---

## 5. Clarification questions for the owner

1. **How does an agent reference a capability, and is an MCP tool a capability?** Recommendation: a `Capability` resource versioned like every other dependency; an agent version pins capability **version ids**; the release carries `capabilities[]` with contract and implementation. Pinned MCP tools stay in `tools[]` and are executed through the same provider keyed by `mcp` (plan S-b); they are not also listed as capabilities. One list per kind, no double entry.
2. **Strategy shape: keep the scalar enum, or move to a tagged union with a config object?** Recommendation: keep the enum (`goal_task`, `react`) and the existing spec fields (`max_steps`, named keys of `runtime_behavior`) as parameters. Drop "version each strategy contract independently" until a second version of a strategy exists.
3. **Visibility default and existing agents.** Recommendation: when slice 16a carries `visibility` to the data plane, set existing **team agents with an active rollout** to `public` in the migration and keep the column default `internal` for new agents; make the field explicit in the Control API and manifest. Drop the unused `agent_versions.visibility` column or document it as unused.
4. **`agent-sdk` and `execution-sdk`.** Recommendation: delete `execution-sdk` (withdrawn in ADR 0001, no consumer). Mark `agent-sdk` as "not a supported surface" in its README and in `sdk-strategy.md` until the remote harness (T3) defines code authoring against `Model`/`Invoke`/`Emit`/`Yield`; remove step 5 from `sdk-strategy.md`.
5. **Which definition of Skill is the product's?** Recommendation: the built one: a skill is versioned instruction text that may narrow the tools of a run (`ROBOTELOS-AGENT-PRD.md` FR-4, plan Q4). Correct `docs/PRD.md` 5.3 ("A Skill is one versioned way to realize [a capability]").
6. **`max_steps` default: 20 (proto comment, column default) or 10 (ReAct plan Q6)?** Recommendation: 10 as decided on 2026-11-25, applied in one place (admission, plan 3.8), and the proto comment and column default changed to match; the cap of 50 already agrees.
7. **Where do accepted decisions live?** Recommendation: numbered project ADRs under `docs/adr/` for MA-003, MA-004/X2, MA-005 and MA-009 and for the new ones of section 4.2; `ROBOTELOS-AGENT-ADRS.md` becomes an index. Write MA-004/X2 without "graph" unless the owner wants a graph and defines it.
8. **`execution_type: state_machine` and the free-form `runtime_behavior`.** Recommendation: state in the contract that `state_machine` is a carried-over TypeScript setting with no Go runtime meaning (it runs as `goal_task`), and refuse it for new agents once no draft uses it. Validate at publish the `runtime_behavior` keys the Go runtime reads (first: `mcpToolExecution.callTimeoutMs`).
9. **Manifest `apiVersion`.** Recommendation: `robotelos.io/v1` is the only accepted value and `robotelos apply` refuses any other, so a future `v2` cannot be applied silently by an old CLI.
10. **Should `robotelos apply` and the MCP `create_agent` tool send a command id?** Recommendation: yes for the MCP tool (an agent that retries is the command producer the receipt was built for); for the CLI, no: `apply` is already idempotent by name (it reads, then creates or updates), so a derived command id adds nothing. Remove `--command-id` and `request receipt get` from the documents.

---

## 6. Limits of this review

- Nothing was executed. "Built" means the code exists at the cited line, not that its tests pass.
- Not verified: the earlier version tool count (223) and every per-tool statement about earlier version; the field-path error behaviour of `CreateAgent` (row 27); the full list of `ErrorInfo` reasons (row 41); phases 6-9 of the implementation plan; Task Planner and Behavior Tree status in `CURRENT-STATE`.
- Line numbers in `fleet/types.go` are given by symbol where I read an excerpt without numbering (`ReleaseStrategy`, `Item`, `Connection`); the ReAct plan cites `fleet/types.go:57-59, 83-106` for the same symbols.
- The worktree holds uncommitted work of other sessions (`runtime/cmd/robotelos/run.go`, `testcmds.go` and others, per `git status`). None of the files cited as evidence for the Control API (`platform.proto`, `resources.go`, `platformcmds.go`, `agents.go`, `compile.go`, migrations) was listed as modified.
