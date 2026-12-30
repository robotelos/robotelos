# Agent authoring and deployment contract (Control Plane)

> Status: TARGET | 2026-11-25 | Built: the resource model, the manifests, the CLI commands, the receipt and the rollout path (every statement tagged VERIFIED was read in the code at commit `e286e104`; nothing was executed). Not built: everything tagged TARGET, PROPOSED or OPEN, listed in section 10.

Code read for the VERIFIED statements: `api/proto/robotelos/controlplane/v1/*.proto`, `db/control/migrations`, `runtime/cmd/robotelos`, `runtime/controlplane/agents`, `runtime/controlplane/releases`, `mcpserver/mcpapi`, `runtime/dataplane/capabilities`, `fleet`.

Note (2026-12-18): the paths of the MCP server code were updated to `mcpserver/mcpapi` after robotelos/robotelos#690 step 5 moved it; the VERIFIED statements and their line numbers are as of 2026-11-26 and were not re-read.

The file keeps its old name (`ROBOTELOS-AGENT-SDK-DESIGN.md`) because other documents link to it. It is not the design of a code library. It describes how a developer defines an agent, publishes it and rolls it out through the Control Plane, and what the two execution strategies need from that definition. The Go packages that are called SDK are listed in [`../sdk-strategy.md`](../sdk-strategy.md).

Tags used in this document:

- **VERIFIED**: read in the code on the date above; the path is given.
- **TARGET**: a decided direction that is not built. The decision is in the named ADR.
- **PROPOSED**: a proposal of this document that nobody has decided.
- **OPEN**: a question without an answer.

Decisions are not restated here. They are in the ADRs under `docs/adr/` (new numbers of the consolidation: 0019 capabilities and the release capability list, 0020 the two strategies, 0021 step executor and harness message set, 0023 visibility and addressing, 0024 ReAct on the Operation ledger, 0025 delegated credentials for MCP servers).

## 1. Rules of the contract

1. The protobuf files under `api/proto/robotelos/controlplane/v1` are the contract. This document explains them and never overrides them. VERIFIED: the services are `Agents`, `Deployments`, `AgentRollouts`, `Promotions`, `Permissions`, `Audit`, `FleetEvents`, `AccountFleets`, `Fleets` (`platform.proto`), `Models` (`models.proto`), `Prompts` (`prompts.proto`), `Skills` (`skills.proto`), `McpServers` (`mcp_servers.proto`), `Accounts`, `Channels`, `Personas`, `MockUsers`, `VoiceCatalog`, `PlatformAdmin`.
2. Every dependency of an agent is a versioned resource of the account and is pinned by the **id of a version**, not by a name and a number. All ids are UUIDs. VERIFIED: `AgentSpec` (`platform.proto:238-276`), tables in `db/control/migrations/20261117100001_control_plane_resources.sql`.
3. A published version is immutable and compiles to one content-addressed release. The release is the same artifact in every environment. What differs per environment (the address and the credential reference of an MCP server) is pinned by the rollout generation, not by the release. VERIFIED: `releases.Compile` and the `ServerRef` comment (`runtime/controlplane/releases/compile.go:136-146, 165-193`), `agent_rollout_connections` (`db/control/migrations/20261118380000_deployment_connections.sql`).
4. No request and no release carries a credential value. A model and an MCP binding carry a reference (`secret://models/<id>`, `secret://mcp-bindings/<id>`); the value is written at the credential intake. VERIFIED: `runtime/controlplane/models/spec.go:57-65`, `runtime/controlplane/internal/mcpservers/spec.go:45`, `ErrSecretInRelease` in `compile.go:29-31`.
5. The same operation is reachable through the API, the CLI and the MCP tools with the same authorization. Two tests keep the maps complete: `platformCommandForMethod` (`cli/platformcmds.go`, line numbers not re-read) and `AuthoringToolForMethod` (`mcpserver/mcpapi/models.go`, 68 tools). The exceptions are listed in section 9. TARGET (2026-11-26, section 5.5): for the CLI an apply kind counts as the way for Create and Update.
6. The execution strategy is one scalar value per agent version: `goal_task` or `react` (ADR 0020). The two strategies are separate and are kept comparable on the same tasks. `react` uses Skills and MCP tools only. `goal_task` uses the Goal Manager, the Task Planner and the Behavior Tree with semantic capabilities.

## 2. Resource model

VERIFIED against the protos and the control migrations, except the last row. Which of these become `apply` kinds is TARGET in section 5.5.

| Resource | Service | Versioned | Pinned by | Tables (control database) |
|---|---|---|---|---|
| Model | `Models` | yes; lock `version`, pin `version_id` | agent version (`model_version_id`, required) | `ai_models`, `ai_model_versions` |
| Prompt, Personality (a prompt of type `personality`) | `Prompts` | yes | agent version (`prompt_version_id`, `personality_version_id`) | `prompts`, `prompt_versions` |
| Skill | `Skills` | yes; a version holds instructions and the MCP tools it allows (`tool_ids`) | agent version (`skill_version_ids`) | `skills`, `skill_versions`, `skill_version_tools` |
| MCP server | `McpServers` | yes: contract (transport, kind of authentication, `forward_user_token`) and tool catalog | agent version: one server version per server plus tool names (`mcp_servers[]`) | `mcp_servers`, `mcp_server_versions`, `mcp_server_version_tools`, `mcp_tools` |
| MCP binding | `McpServers` | yes: address and `secret_ref`, per environment or for all environments | **rollout generation**, never the agent | `mcp_server_bindings`, `mcp_server_binding_versions`, `agent_rollout_connections` |
| Agent | `Agents` | record with lock `version`; working draft with lock `revision` | | `agents`, `agent_versions` (the draft is the row with `is_working_draft`) |
| Agent version | `Agents` | immutable; status `published`, `preview` or `retired` | rollout (`spec.version`, a number) | `agent_versions`, `agent_version_skills`, `agent_version_servers`, `agent_version_tools`, `agent_version_agents` |
| Release | `Agents.GetAgentRelease` | immutable, content-addressed (`sha256:` digest), schema 4 | rollout generation; a conversation pins the release it started on | `agent_releases` (control); `compiled_releases`, `serving_releases`, `conversation_releases` (data database, `db/data/migrations`) *(2026-12-29, [ADR 0063](../../adr/0063-one-assistant-address-and-the-release-it-follows.md), [ADR 0065](../../adr/0065-goals-belong-to-an-owner-conversations-are-streams.md): for goals the pin is the record of the start; their work moves to the eligible release at the next safe point. Not built yet for goals. Today only the chat of a personal assistant's direct conversation moves, at the next turn.)* |
| Environment | `Deployments` | lock `version`; names `dev`, `stg`, `prod` | | `environments` |
| AgentRollout | `AgentRollouts` | `generation` counts every change of the spec | | `agent_rollouts`, `agent_rollout_revisions`, `agent_rollout_observations`, `agent_rollout_connections` |
| Promotion | `Promotions` | derived from applying a rollout to a gated environment; not authored | | `promotion_requests`, `promotion_approvals` |
| Evaluation | `Deployments.RecordEvaluation` | append-only evidence | | `evaluation_results` |
| Capability | none | | | **TARGET (ADR 0019).** No table, service, CLI kind or MCP tool exists. See section 7 |

## 3. The agent: record, draft, version, release

### 3.1 Record

VERIFIED (`platform.proto:298-315`, `346-366`; `agents` table).

- `name`: lower case letters, digits and single hyphens, 1 to 64 characters, not shaped like an id (8-4-4-4-12 hex digits, any case; issue #230), unique in the account. There is no display name; `description` (up to 2000 characters) and `category` (up to 64) are the descriptive fields.
- `scope`: `team` (default) or `personal`, fixed at creation (`robotelos_agent_scope_guard`, `db/control/migrations/20261118370000_agents.sql`). A personal agent has an `owner_user_id`. A team agent pins team prompts; a personal agent pins team prompts or its owner's own (`platform.proto:240-241`).
- A personal agent can be rolled out; the rollout then admits only the owner's subject (`runtime/controlplane/deploy/deploy.go:287-291`, column `agent_rollouts.allowed_subject`, `fleet.Item.AllowedPrincipal`). The comment at `platform.proto:311` ("is never deployed") is stale.
- `version`: the lock of the record for `UpdateAgent` and `DeleteAgent`. It is not a release number.

### 3.2 Visibility

- VERIFIED: the column `agents.visibility` exists with the values `public` and `internal` and the default `internal` (`20261117100001_control_plane_resources.sql:229, 242`). No proto field, no service code, no fleet item field and no data-plane column carries it. A second column `agent_versions.visibility` (default `private`, no check, line 270) is unused.
- TARGET (ADR 0023, owner decision O3): `visibility` becomes an explicit field of the agent in the Control API and a key of the `Agent` manifest, and it is carried to the data plane. `public` agents can be addressed by clients; `internal` agents cannot. New agents default to `internal`. The migration that carries the field sets existing team agents with an active rollout to `public`. `agent_versions.visibility` is dropped or documented as unused.

### 3.3 Spec (what a draft holds and a version freezes)

VERIFIED (`AgentSpec`, `platform.proto:238-276`).

| Proto field | Meaning | Manifest key (section 5) |
|---|---|---|
| `model_version_id` | required | `spec.model` |
| `prompt_version_id`, `personality_version_id` | optional | `spec.prompt`, `spec.personality` |
| `temperature` | 0 to 2 | `spec.temperature` |
| `max_steps` | 1 to 50, optional | `spec.maxSteps` |
| `max_output_tokens` | at least 1 | `spec.maxOutputTokens` |
| `execution_type` | `standard` (default) or `state_machine` | `spec.executionType` |
| `interrupt_on`, `runtime_behavior`, `voice_settings` | free-form objects | `spec.interruptOn`, `spec.runtimeBehavior`, `spec.voiceSettings` |
| `guardrails_input`, `guardrails_output` | free-form lists | none (API and MCP only) |
| `skill_version_ids` | up to 100 | `spec.skills` |
| `mcp_servers[]` (`server_id`, `server_version_id`, `tools`) | up to 50 servers, up to 200 tool names each | `spec.servers[]` (`server`, `version`, `tools`) |
| `sub_agent_release_ids` | published releases of other agents | `spec.subAgents` |
| `strategy` | `AGENT_STRATEGY_GOAL_TASK` or `AGENT_STRATEGY_REACT` | manifest key `spec.strategy`; MCP input `strategy` |

**Strategy.** VERIFIED: a scalar enum (`platform.proto:231-235, 275`), stored as `goal_task` or `react` in `agent_versions.execution_strategy` (`20261121123000_agent_execution_strategy.sql`), written to the release as `settings.strategy` (`compile.go:517`). An omitted strategy is stored as `goal_task` (`agents.go:206-210`). An unknown value is refused before anything is written (`agents.go:195-199`, `compile.go:227-231`). There is no configuration object next to the strategy and none is planned (ADR 0020): the parameters of a strategy are the existing spec fields.

**`max_steps`.** VERIFIED: validated 1 to 50; when unset the release omits `settings.maxSteps` (`compile.go:508-510`), and no reader in `runtime/dataplane`, `runtime/dataplane/engine` or `fleet` applies a default. The proto comment and the column default say 20. TARGET (DECIDED-BY-DEFAULT, ADR 0020 decision 7): the default is 10 and the cap is 50, applied in one place at admission; the limit counts model steps. The proto comment and the column default are to be changed with that slice.

**`execution_type`.** VERIFIED: `state_machine` is accepted, cannot be combined with an explicit strategy (`agents.go:200-202`) and runs as `goal_task` (`compile.go:169-172`, `fleet.ReleaseStrategy`). It is a setting carried over from the TypeScript product and has no meaning of its own in the Go runtime (DECIDED-BY-DEFAULT). PROPOSED: refuse it for new agents once no draft uses it.

**`runtime_behavior`.** VERIFIED: free-form; nothing validates its keys. TARGET (ADR 0024): the ReAct runtime reads `runtimeBehavior.mcpToolExecution.callTimeoutMs` as the deadline of one tool call. PROPOSED: validate at publish the keys the Go runtime reads.

### 3.4 Draft and versions

VERIFIED (`platform.proto:317-344, 411-470`).

- `AgentDraft {agent_id, revision, changed_since_version, spec}`. `UpdateAgentDraft` names `expected_revision`; a draft that has moved on is refused with `ABORTED` and `ErrorInfo` reason `VERSION_CONFLICT` unless `force` is set. Sending the content the draft already has changes nothing.
- `CreateAgentRelease(expected_revision, preview)` freezes the draft into the next numbered release and compiles it. While the draft is unchanged it returns the latest release. `preview` builds a test release: it runs in `dev` only, is never promoted and never becomes the current release.
- `AgentRelease {id, agent_id, number, status, digest, publish_time, artifact}` (the artifact is filled only by `GetAgentRelease`; `Deployment.release_id` and `Promotion.release_id` are its `id`).
- `GetAgentRelease(account, agent, version)` returns the version and the exact canonical JSON the digest covers.

### 3.5 Release artifact

VERIFIED (`compile.go:173-187, 494-519`). Top-level keys of schema 4:

`apiVersion` (`robotelos.io/v1`), `kind` (`AgentRelease`), `schemaVersion`, `agent {id, name}`, `model`, `instructions {prompt, personality}`, `skills[]`, `tools[]` (each with its definition and its server contract: id, version id, name, transport, kind of authentication, `forwardUserToken`), `subAgents[]` (pinned by release digest), `settings {executionType, interruptOn, guardrails, runtimeBehavior, temperature, maxSteps, maxOutputTokens, voiceSettings, strategy}`.

The release does **not** hold an environment, an address, a credential, a policy or a list of capabilities. Releases of schema 1 to 3 pinned no strategy and run as `goal_task`; a schema 4 release must agree with its artifact (`fleet/types.go`, `ReleaseStrategy`).

## 4. API operations for authoring

VERIFIED (`platform.proto`, `runtime/controlplane/agents/agents.go:223-333`).

```text
Agents.CreateAgent(account_id, name, description, spec, category, scope, command_id)
  -> CreateAgentResponse { agent, draft, receipt { command_id, payload_digest, agent_id } }
Agents.GetAgentDraft(account_id, agent_id)                 -> AgentDraft
Agents.UpdateAgentDraft(account_id, agent_id, expected_revision, spec, force) -> AgentDraft
Agents.CreateAgentRelease(account_id, agent_id, expected_revision, preview)   -> AgentRelease
Agents.GetAgentRelease(account_id, agent_id, version)      -> AgentRelease
Agents.UpdateAgent / DuplicateAgent / DeleteAgent
```

**Command id and receipt.** `command_id` is optional and must be a UUID. It is for command producers that retry. The receipt is stored in `agent_create_command_receipts` under the key `(account_id, subject_user_id, command_id)` in the same transaction as the agent. A repeat with the same id and the same payload digest returns the original receipt after the caller's read permission is checked again; if the agent was deleted meanwhile, the receipt is returned without agent and draft. A repeat with a changed payload is a conflict. There is no RPC that looks a receipt up: repeating the call is the lookup.

- VERIFIED: the engine's `agent.create_draft` capability sends a command id (`runtime/dataplane/capabilities/agentauthoring/provider.go:107`).
- VERIFIED (2026-11-26): the MCP tool `create_agent` takes an optional `command_id` and forwards it as given; it never makes one up, so only a caller that sends the same one again gets an idempotent retry (`mcpserver/mcpapi/agents.go`; MA-PARITY-01).
- The CLI sends none and will not: `robotelos apply` is idempotent by name (it reads the agent, then creates or updates).

**Errors.** VERIFIED: a stale lock is `ABORTED` with `ErrorInfo {reason: VERSION_CONFLICT, domain: robotelos.controlplane.v1}` (`runtime/controlplane/platformapi/platformapi.go:287-296`). OPEN: a complete list of stable error reasons (invalid reference, missing permission, payload conflict) is not written down anywhere; this document does not claim one.

**Scope of references.** A version, a server or a tool of another account is refused as one that does not exist (`docs/architecture/agents-slice.md`; not rechecked in code for this document).

## 5. Manifests accepted by `robotelos apply`

VERIFIED (`runtime/cmd/robotelos/resources.go:48-71`, `platformcmds.go:370-458`).

```text
robotelos apply -f FILE [--account ID] [-o text|json]
```

- One file holds one or more YAML documents separated by `---`. They are applied in file order; nothing is rolled back; applying the same file again completes the rest.
- Kinds: `Agent`, `AgentRelease`, `AgentRollout`, `Evaluation`, `Environment`. Models, prompts, skills and MCP servers have no kind; they are managed with verb commands (section 6). TARGET: they get kinds (section 5.5).
- Every document is decoded strictly: an unknown key is an error.
- `apiVersion` is `robotelos.io/v1`. VERIFIED (2026-11-26): it is the only accepted value; a file in which any document has another or none is refused before anything is written (`splitDocuments` in `resources.go`).
- `--account` defaults to the active account (`robotelos account use <account-id>`).

### 5.1 `Agent`

```yaml
apiVersion: robotelos.io/v1
kind: Agent
metadata:
  name: deployment-diagnostics        # required
  description: Answers questions about deployments
  category: operations
  scope: team                         # team (default) or personal; read at creation only
spec:
  model: 3f6d0c5e-6f0a-4c59-9d51-0c1c0b7f2a11      # model version id (required by the API)
  prompt: 9a1b7e44-2c0d-4a0e-8a53-5d1f1f0f6b02     # prompt version id
  skills:
    - 5c2e8f10-7b7a-4f38-b2a4-3c6f4e1d9a03         # skill version ids
  maxSteps: 10
  servers:
    - server: deployments             # MCP server name or id
      tools: [get_deployment_status, list_recent_rollouts]
```

Other keys of `spec`: `personality`, `temperature`, `maxOutputTokens`, `executionType`, `subAgents`, `interruptOn`, `runtimeBehavior`, `voiceSettings`. In `servers[]`, `version` is the id of a server version; when it is left out the draft keeps the version it already pins for that server, else the current one (`platform.proto:284-286`).

`apply` creates the agent with its draft when the name does not exist. Otherwise it replaces the draft at the revision it just read and updates `description` and `category` when the file states them differently. It reports `created`, `updated` or `unchanged`.

`spec.strategy` is optional: `goal_task` or `react`, any other value is refused locally. Without it a new agent is `goal_task` and an update keeps the stored one (none with `executionType: state_machine`; the server refuses that type together with a strategy).

Not accepted today: `visibility` (section 3.2), guardrails, any list of capabilities (section 7).

### 5.2 `AgentRelease`

```yaml
apiVersion: robotelos.io/v1
kind: AgentRelease
metadata:
  agent: deployment-diagnostics       # name or id
spec:
  preview: false                      # true: a test version for dev only
```

### 5.3 `AgentRollout`

```yaml
apiVersion: robotelos.io/v1
kind: AgentRollout
metadata:
  agent: deployment-diagnostics
  environment: dev                    # dev, stg or prod
  generation: 3                       # optional: refuse if the rollout has moved on
spec:
  version: 1                          # required in every apply
  paused: false
  revoked: false                      # true stops serving the agent; the version stays in the spec
  strategy:                           # leave out for immediate
    type: canary                      # immediate, canary or blueGreen
    steps:
      - percent: 10
        pause: 10m                    # empty: wait for `robotelos advance rollout`
      - percent: 50
```

`strategy` here is the **rollout** strategy (`RolloutStrategy`, `platform.proto:737-755`): `type`, `steps[] {percent, pause, match}`, `match` (required for `blueGreen`), `autoPromote`. It is unrelated to the execution strategy of section 3.3.

### 5.4 `Environment` and `Evaluation`

```yaml
apiVersion: robotelos.io/v1
kind: Environment
metadata:
  name: stg
spec:
  enabled: true
  promotion:
    requireEvaluation: true
    requireApproval: true
    approvers: [maintainer]           # role names (owner, maintainer, developer, reporter, operator), at least one
    minApprovals: 1
    progressDeadline: 5m
---
apiVersion: robotelos.io/v1
kind: Evaluation                      # has no metadata block
spec:
  agent: deployment-diagnostics
  version: 1
  environment: dev
  name: regression-suite
  passed: true
  evidence: {suite: nightly}
```

### 5.5 TARGET: declarative files for every authored resource

TARGET: design agreed by the owner on 2026-11-26. **Nothing in this subsection is built.** Sections 5 (up to 5.4), 6, 8 and 9 describe today. The slices are MA-DECL-01 to MA-DECL-36 in [ROBOTELOS-AGENT-TASKS.md](ROBOTELOS-AGENT-TASKS.md).

**Rename first (owner decision of 2026-11-26; built for the API, CLI, MCP and the web UI `ui/`).** `AgentVersion` is renamed to `AgentRelease` everywhere visible (CLI, API, MCP, UI), as its own task (MA-DECL-33) before the new kinds; database tables keep their names. Decided: one message `AgentRelease` replaces `AgentVersion` and the wrapper (DO22), as a clean break (DO23). Old web links to the former versions tab and page are not redirected (clean break, DO23).

**Kinds.** `Model`, `Prompt`, `Skill`, `McpServer` and `McpServerBinding` become resource kinds of `robotelos apply -f`. `Persona`, `MockUser` and `Channel` follow later in the same shape. MCP tools are discovered, not a kind (unchanged).

**Commands.** The CLI is kubectl-like:

| Command | Meaning |
|---|---|
| `robotelos apply -f FILE\|FOLDER` | create or update; a folder's documents are ordered by their dependencies |
| `robotelos diff -f ...` (the only spelling; no `apply --dry-run`, DO19) | show what an apply would change |
| `robotelos get KIND [NAME] [-o yaml]` | read; built 2026-12-06 for `prompt`, `model`, `skill` and `mcp-server` (singular and plural names, no name lists; `-o yaml` re-applies as `unchanged`, `apply -f -` reads stdin); built 2026-12-09 for `agent` and `agents` (issue #226, MA-DECL-12): the current draft with version and release ids, not names (owner decision 2026-12-06), unset values left out, skill-added server pins as explicit `servers[]` entries, refused when guardrails are stored; the other kinds and name@version references are not built (MA-DECL-04). Taken from the tests the issue-#219 and issue-#226 workers reported, not from a test run for this document |
| `robotelos delete KIND NAME` | remove, where deletion exists; asks for confirmation (`[y/N]` on stderr) and reads the answer from standard input, a terminal or a pipe; no answer (an empty line or the end of the input) deletes nothing and fails, and `--yes` skips the question; it also reads the current version itself; `--ignore-not-found`, `--scope` (prompt and skill), `--account`. Built 2026-12-10 for `prompt`, `model`, `skill` and `mcp-server` (issue #220, MA-DECL-10 and part of MA-DECL-15); `prompt delete`, `model delete`, `skill delete` and `mcp-server delete` are removed with no alias. Agent, McpServerBinding and the other kinds are not built. Taken from the unit tests and the PostgreSQL integration tests of `cli` that passed for issue #220, not from a live cluster |
| `robotelos init KIND` | write a template file |

The per-type `create` and `update` commands are removed. A command is removed **only once the apply kind that replaces it exists**. `agent update` goes too (DO14, decided 2026-11-26), once what it still does besides renaming has its replacement. Replaced commands get no aliases (DO9). `archive` stays an action, and `duplicate` (clone) stays.

**Round-trip limits (2026-11-26).** `AgentRelease` and `Evaluation` are read-only in round-trip (DO10). `generation` appears in `get` output only in `status`; the existing input precondition `metadata.generation` of today's apply stays; labels and annotations come later (DO11, DO2). Strategy gets a manifest key. Guardrails (stored, enforced nowhere, no plan) stay out of the file: export fails if any are stored, and apply keeps the stored ones (DO12). A rollout with a pending approval shows the requested `spec.version` plus `status`, and applying it again creates no second request (DO17). An apply that overwrites reports who wrote the overwritten state, when, and through which surface (UI, CLI, MCP or API); the surface is not stored today (MA-DECL-34). Creating an `McpServer` still requires a binding, which apply sends in the same call; a server has one transport, and the `init` template writes `streamable_http` (DO4; correction 2026-12-06: an empty `transport` means `sse` and both `sse` and `streamable_http` are valid, so apply compares the normalised value). Built as a safe subset for `McpServer` (issue #190): apply never changes how an existing connection is reached (see ADR 0032).

**Noted gap, outside this design:** `Evaluation` `passed` is a manual claim; nothing links test runs to it.

**Files.** A document has `apiVersion`, `kind`, `metadata` and `spec`; the server provides `status`. `spec` holds the author's intent: a dependency reference is by name, with a version only if the author gave one. The server stores that intent as the resource id and a "version pinned" flag, not as the name text (D1); names are immutable, so reading it back gives the same name. The output of `get -o yaml` uses names, not ids. It never writes a resolved version into `spec`; `status` shows the resolved version and whether it is outdated. `apply` ignores `status`. `metadata` can name the scope (prompt, skill, model and MCP server names are unique per account; for prompts and skills since issue #227).

**References and resolution** (owner decision of 2026-11-26; decides DO5). The server resolves each dependency reference at apply and records the resolved version and its id in `status`.

- A reference **without** a version is resolved again on every apply, to the newest version. The diff and the apply output show it.
- A reference **with** a version stays frozen.
- This applies to dependency references only. `spec.version` of an `AgentRollout` is required in every apply ("spec.version is required"); stopping is the field `spec.revoked: true` (2026-12-04, issue #62; [design](../design-delete-rollout.md), section 4; section 5.3).
- "Re-applying is a no-op" means: nothing changes when the newest versions equal the resolved ones. An outdated reference without a version re-applies as a change.
- "Newest" is the current version of the resource. For a sub-agent it is the current published version, never a draft or a preview (`AgentSpec.sub_agent_release_ids` in `platform.proto`); MA-DECL-08 orders a folder accordingly. A reference to an archived resource fails (see "Owner decisions of 2026-11-26" below). A reference that names an MCP tool the resolved server version no longer has is refused.

**Versions.** Numbered immutable versions stay read-only history that the server creates when content changes. `Agent` is excluded: an `AgentRelease` stays an explicit step (section 3.4). It still freezes all resolved ids (rule 2 of section 1), and a rollout delivers it.

Illustrative only (the layout of `status` is not fixed):

```yaml
apiVersion: robotelos.io/v1
kind: Agent
metadata:
  name: deployment-diagnostics
spec:
  prompt: diagnostics          # no version: resolved again on every apply
status:
  prompt:
    version: 4                 # what the last apply resolved
    outdated: true             # a newer version exists; the next apply moves to it
```

**Secrets** never appear in a file or in `get` output; `set-credential` stays a command.

**Actions stay verbs:** `sync-tools`, the tool call, the test run, `approve` and `reject`, the rollout commands. A skill that references MCP tools can be applied only after the server is applied, its credential is set and its tools are synced; one `apply` of a folder cannot do those two actions.

**The API keeps its shape and grows additively.** It stays typed proto services per resource, not a generic Kubernetes-style API (no CRDs, patch strategies or generic watch). The CLI reads files and calls these services (look up by name, then create or update), but it does not decide what a reference means: the server stores the intent and resolves it. Today the draft binds version ids only, so this needs additive API and data work (MA-DECL-14). The existing create and update RPCs stay; only the CLI commands go (except for the `AgentRelease` rename, a clean break: DO23). For the CLI parity rule an apply kind counts as the CLI way for Create and Update ([`../multi-surface-operations.md`](../multi-surface-operations.md)). Existing API, MCP and UI calls keep their behaviour except where the decisions below change it (names, archived references); for example an empty `server_version_id` keeps the draft's pin (`platform.proto:284-286`), unless the held version belongs to an archived server. The earlier assumption that the MCP tools stay unchanged is withdrawn.

**Owner decisions of 2026-11-26.** TARGET, none built.

1. **Stored intent (D1).** The server stores a reference's intent as the resource id and a "version pinned" flag, not as name text.
2. **Existing drafts (D2, DO15)** count as pinned.
3. **Writes that name ids (D3, DO16).** For UI, API and MCP writes an unchanged id keeps the stored intent and a changed id is pinned. The UI has no "follow newest" control for now.
4. **Names without scope (D4, DO6)** resolve if the name is unique across the visible scopes; otherwise apply fails and the author uses the version id (2026-12-06; since issue #227 prompt and skill names are unique per account, so a name always resolves).
5. **Connections (D5).** A changed MCP URL or credential gets its own gradual rollout on the connection, with versioned credentials; tool changes still go through a server version and an agent rollout. Direction only: [ADR 0032](../../adr/0032-connection-rollout-and-versioned-credentials.md). Supersedes DO3; DO4 is decided separately (below).
6. **Names are immutable (D6, DO7, DO14),** as in Kubernetes. No rename in CLI, API or UI. `title` is freely editable on every resource; today only the MCP server contract has one (VERIFIED: `title` appears in `controlplane/v1` only in `mcp_servers.proto`). The UI shows the title, or the name if the title is empty. To rename, clone under a new name and re-point the dependents; users must see where a resource is used. Clone (duplicate) stays; `Model`, `McpServer` and `Channel` have none today (VERIFIED: duplicate RPCs exist for agents, prompts, skills, personas and mock users). `agent update` goes.
7. **Archived resources (D7, DO8).** A reference to an archived resource fails on every agent write (apply, UI, API, MCP), also for one the draft already holds. Publishing (creating an `AgentRelease`) is refused too; cloning is allowed, and the clone must name the archived references. Running rollouts are not affected. This changes today's behaviour: a held pin is kept (`runtime/controlplane/agents/pins.go`). Only `Model` and `McpServer` can be archived today.
8. **Version purge (D8, D10).** A housekeeping job purges old versions that are unused and whose last use is older than a configurable interval: [ADR 0031](../../adr/0031-version-retention-and-purge.md), decided in its points 1 to 8.
9. **Changed in the UI since (D9, DO2).** The file wins (last write wins, ADR 0018 decision 5); `diff` shows the difference and apply reports what it overwrote. Apply names who, when and through which surface the overwritten state was written. The existing `metadata.generation` input precondition stays. DECIDED for `Prompt` on 2026-12-06: `metadata.generation` is optional and equals the prompt's version; if it differs from the stored version, apply refuses and writes nothing (read in `cli/promptapply.go`). OPEN: the same for the other new kinds (rest of DO2).

**The same on every surface** (owner rule of 2026-11-26): each capability works through the `robotelos` CLI, the MCP tools and the web UI in `ui/`. TARGET; each story that touches a row tests all three, except where a cell is OPEN under an id (DO18, DO20, DO21). A feature slice is not done until CLI, MCP tools and `ui/` have the same operations; a backend-first or CLI-first cut needs to be said openly and needs the owner's OK. For the five declaration forms (the first five rows) the owner explicitly OK'd CLI-first on 2026-11-26; their MCP and `ui/` form follows (MA-DECL-32).

| Capability | CLI | MCP tools | Web UI |
|---|---|---|---|
| Create or update from a declaration | `apply -f` | OPEN (DO18) | OPEN (DO18) |
| Show the difference | `diff` | OPEN (DO18) | OPEN (DO18) |
| Template | `init KIND` | OPEN (DO18) | OPEN (DO18) |
| Read as a declaration | `get KIND NAME -o yaml` | OPEN (DO18) | OPEN (DO18) |
| Delete by kind and name | `delete KIND NAME` | OPEN (DO18) | OPEN (DO18) |
| Stored intent (decisions 1 to 3) | `apply`: without a version follows the newest, with a version is pinned; a flag or command that names ids follows decision 3 | tool inputs name ids: decision 3; whether a tool can ask for "follow newest" is OPEN (DO18; the owner's stated exception covers only the UI) | saving names ids: decision 3; no "follow newest" control for now (the owner's stated exception) |
| Scope of a name (4) | `apply` fails asking for the scope | the same refusal where a tool takes a name | the same refusal where a name is entered; a picker chooses an id |
| Immutable name, editable title (6) | title in the file or command; rename refused | title input; rename refused | title field; name read-only; shows title, else name |
| Clone (6) | command per kind | tool per kind | action per kind |
| Where used (6) | read command | read tool | view on the resource |
| Archived reference refused (7) | error names the resource | the same error | the same error shown |
| Overwrite and difference (9) | `diff` and the apply output | writes stay last write wins; what a tool reports is OPEN (DO20) | what the UI shows is OPEN (DO20) |
| Version purge (8) | preview and tombstones (ADR 0031 point 8) | the same | the same |
| Connection rollout (5) | design OPEN (DO21, ADR 0032) | design OPEN (DO21) | design OPEN (DO21) |

**OPEN.** The table says what is decided. MA-DECL-01 takes the rest to the owner. A story that depends on an open point stays blocked until that point is settled. For a DECIDED row nothing blocks any more; its last column names the stories concerned.

| Id | Question | What blocks on it |
|---|---|---|
| DO1 | **DECIDED 2026-11-26:** add version lists for `Model` and `McpServer` (CLI, MCP, UI); the shape of the lookup by id is left to MA-DECL-03. Background: `Models` and `McpServers` have no RPC that lists versions, and no kind has a lookup by version id (VERIFIED in `api/proto/robotelos/controlplane/v1`: only `ListPromptVersions`, `ListSkillVersions` and `ListAgentVersions` exist). `name@version` and `get -o yaml` need additive API work of an undecided shape | references with a version; `get -o yaml` with names; MA-DECL-03, 04 |
| DO2 | **DECIDED in part 2026-11-26** (D9: the file wins, `diff` shows it, apply reports what it overwrites, naming who, when and which surface; the existing `metadata.generation` input precondition stays and `get` writes `generation` only into `status`). Decided for `Prompt` on 2026-12-06: the file wins; `metadata.generation` is an optional precondition equal to the prompt's version (the same for `Model` and `Skill`, issues #188 and #189). Still OPEN: whether and how the other new kinds offer such a precondition. Background: write precondition of `apply`: model, prompt and skill updates need `expected_version` or `force` (VERIFIED: `models.proto`, `prompts.proto`, `skills.proto`), and so do MCP server and binding updates (`mcp_servers.proto:318-328, 461-471`), channel updates (`channels.proto:89-94`) and persona and mock user updates (`test_fixtures.proto:149-150, 163-164`); ADR 0018 decision 5 says a plain `apply` is last write wins | every update through `apply`; MA-DECL-02 onwards |
| DO3 | **SUPERSEDED 2026-11-26** by D5 and ADR 0032 (design open, MA-DECL-31). Background: after a binding change, applying the same rollout again is a no-op (VERIFIED: `planActivation`, `runtime/controlplane/deploy/rollout.go:179-204`, returns no activation for the same release without a candidate), so the new address does not reach the environment | the `McpServerBinding` kind being useful on its own; MA-DECL-06 |
| DO4 | **DECIDED 2026-11-26:** creating a server still requires a binding and apply sends both in one call; the `init` template writes `streamable_http`. **Correction 2026-12-06:** the earlier "one transport per server" is wrong: an empty `transport` means `sse`, and `sse` and `streamable_http` are both valid (`mcp_servers.proto:162`, `spec.go:178-183`, read in the issue, not re-run here). Background: `CreateMcpServer` requires `initial_binding` (`mcp_servers.proto:312`); separate `McpServer` and `McpServerBinding` kinds need a rule for creation | MA-DECL-06 |
| DO5 | **DECIDED 2026-11-26:** applying a file without a version again resolves to the newest version; with a version the reference stays frozen (see "References and resolution" above) | nothing; built by MA-DECL-14 and MA-DECL-04. Built in the CLI (issue #225, 2026-12-06) for the name references of model, prompt, personality, skill and sub-agent: a name resolves to the current version at each apply. Not built for MCP servers, where a missing version keeps the held version |
| DO6 | **DECIDED 2026-11-26** (D4): a name without scope resolves if unique across visible scopes, else apply refuses and the author uses the version id (amended 2026-12-06; since issue #227 prompt and skill names are unique per account) | nothing |
| DO7 | **DECIDED 2026-11-26** (D6): names are immutable; no rename | nothing; MA-DECL-21 to 23 |
| DO8 | **DECIDED 2026-11-26** (D7): a reference to an archived resource fails on every agent write | nothing; MA-DECL-25 |
| DO9 | **DECIDED 2026-11-26:** replaced commands get no aliases; clone/duplicate stays, there is no rename; `archive` stays an action | command removal; MA-DECL-02 onwards; MA-DECL-10, 15, 16 |
| DO10 | **DECIDED 2026-11-26:** both are read-only in round-trip. Background: round-trip of `AgentVersion` and `Evaluation` (an action and append-only evidence) | `get -o yaml` for these kinds |
| DO11 | **DECIDED 2026-11-26:** `get` writes `generation` only into `status`; labels and annotations come later. Background: `status`, `generation`, labels and annotations in files (ADR 0018 decision 15 wants labels and annotations). Narrowed 2026-11-26: `get -o yaml` shows the resolved version and "outdated" in `status`, and `apply` ignores `status`. The layout and other content of `status`, `generation`, labels and annotations stay open | file envelope; MA-DECL-02, 20 |
| DO12 | **DECIDED 2026-11-26:** strategy gets a manifest key; guardrails stay out, export fails if any are stored, apply keeps the stored ones. Background: the `Agent` round-trip needs the keys for guardrails and strategy (strategy: MA-PARITY-01; guardrails: no manifest key today) | MA-DECL-12 |
| DO13 | **DECIDED 2026-11-26:** `delete KIND NAME` asks for confirmation, `--yes` for scripts, and the CLI reads the version itself. Background: delete precondition: the delete RPCs require `expected_version` or `force` (VERIFIED: for example `prompts.proto:241-249`, `platform.proto:454-461`). How `delete KIND NAME` supplies it is not decided; the precedent is `agent delete --expected-version N` or `--force`, with `--yes` (`runtime/cmd/robotelos/agentcmds.go:106`) | MA-DECL-10, 15, 16 |
| DO14 | **DECIDED 2026-11-26** (D6): `agent update` goes. Background: fate of `agent update`: its `--name` renames, which a file identified by name does not express (`runtime/cmd/robotelos/agentcmds.go:29`; related to DO7) | removal of `agent update` |
| DO15 | **DECIDED 2026-11-26** (D2): existing drafts count as pinned | nothing |
| DO16 | **DECIDED 2026-11-26** (D3): an unchanged id keeps the stored intent, a changed id is pinned; no "follow newest" control in the UI for now | nothing |
| DO17 | **DECIDED 2026-11-26:** a pending approval shows the requested `spec.version` plus `status`; applying again creates no second request. Background: an `AgentRollout` that was never deployed and has only a pending promotion reads back without `spec.version`, so applying the output again fails with "nothing is deployed" (VERIFIED by reading, before issue #62 removed the apply without a version: `readRollout` and the apply without a version in `runtime/controlplane/deploy/rollout.go:147-149, 245-254`). A revoked or already serving rollout does not fail this way. **Amended 2026-12-04 (issue #62):** a revoked rollout keeps its stable version in the spec and shows `spec.revoked: true` and `status.state: REVOKED`, so `get -o yaml | apply` is round trip safe; an apply without `spec.version` is `INVALID_ARGUMENT` | MA-DECL-20 |
| DO18 | **DECIDED in part 2026-11-26:** the owner explicitly OK'd CLI-first. `apply -f` for `Prompt` is built in the CLI first (2026-12-06, issue #184); the MCP and UI form follows in MA-DECL-32. Still OPEN: what form `apply`, `diff`, `init`, `get -o yaml` and `delete` take in the MCP tools and the web UI (MA-DECL-32). Also: MCP tool inputs name ids, so MCP too has no "follow newest" way, while the owner stated that exception only for the UI | the MCP and UI form of these five operations (MA-DECL-32). The CLI stories do not wait for it |
| DO19 | **DECIDED 2026-11-26:** only `robotelos diff` | nothing; MA-DECL-09 |
| DO20 | **Deferred to MA-DECL-32 for the MCP tools and the web UI (2026-12-06); decided for the CLI `Prompt` apply:** the output line says `changed: was version N (updated_at T), now version M`. Open question: What an MCP tool reports, and what the web UI shows, about an overwrite or a difference (decision 9) | MA-DECL-02, 09, 32 |
| DO21 | The CLI, MCP and UI form of the connection rollout (decision 5, ADR 0032). MA-DECL-31 settles it | MA-DECL-06; **not** MA-DECL-31 |
| DO22 | **DECIDED 2026-11-26:** one message `AgentRelease` merges today's `AgentVersion` and the `AgentRelease` wrapper (`platform.proto`, about lines 327 to 344): number, status, digest, time, artifact (the artifact is filled only on a single get). The fate of `id`, `agent_id`, `release_id` and `schema_version` is for the rename task | nothing; MA-DECL-33 |
| DO23 | **DECIDED 2026-11-26:** clean break, no old names in API, MCP, CLI or UI. An exception to "existing RPCs stay" (above; ADR 0018 decision 9) | nothing; MA-DECL-33 |
| DO24 | Tombstone content for dependency versions (prompt, skill and others), which have no digest | MA-DECL-30 |

**Status of labels and selectors (2026-12-06, DO11; by reading code and proto, no test run for this note).** Designed in ADR 0018 decision 15 (labels and annotations as Kubernetes-style `metadata`, with selectors). Built: the package `runtime/internal/selector`, imported in `runtime/controlplane/deploy/strategy.go`, `runtime/internal/dataplane/configprovider/engine.go` and `runtime/internal/dataplane/split/select.go`; the data plane's `candidate_match` uses it (canary targeting). Not built: no resource proto in `api/proto` carries `metadata.labels` (a search there for `metadata.labels`, `labelSelector` and `label_selector` found nothing), and no list RPC takes a `labelSelector`. The `spec.labels` of a `Model` is the model's own field, not these labels.

## 6. Walkthrough: an agent with skills and MCP tools (`react`)

This is what a developer does. Every command and flag below was VERIFIED against the usage strings in `runtime/cmd/robotelos` (`modelcmds.go`, `promptcmds.go`, `skillcmds.go`, `mcpservercmds.go`, `mcpbindingcmds.go`, `resources.go`) before that code moved to `cli`; the `skill` step was changed on 2026-12-06 from issue #189 and not re-verified. The verb commands take the account id as their first argument; `apply`, `get`, `approve` and `advance` take `--account` or use the active account.

This is today's walkthrough. Steps 1, 2 and 4 already use documents of `apply -f` (kinds `Model`, `Prompt` and `Skill`, MA-DECL-05, MA-DECL-02 and MA-DECL-07); `set-credential` stays a command. In the TARGET of section 5.5 the remaining `create` commands of steps 3 and 7 become documents of `apply -f`, and the version ids of step 5 are no longer copied by hand; `set-credential`, `sync-tools` and `approve` stay commands.

```sh
robotelos login
robotelos account use <account-id>

# 1. Model: a file (kind Model, MA-DECL-05), and its credential (the value comes from a variable or a file, never an argument).
#    model.yaml: apiVersion robotelos.io/v1, kind Model, metadata.name main, spec.type chat (required),
#    spec.provider openai, spec.providerModelId <id>, spec.authStrategy api_key. No credential key.
robotelos apply -f model.yaml --account <account-id>
# <model-id>: from `robotelos model list` or `robotelos apply -f model.yaml -o json`
robotelos model set-credential <account-id> <model-id> --credential-env OPENAI_API_KEY

# 2. Prompt: a file (kind Prompt, built by MA-DECL-02), applied again it changes nothing.
#    prompt.yaml: apiVersion robotelos.io/v1, kind Prompt, metadata.name diagnostics, spec.type chat, spec.content "...".
robotelos apply -f prompt.yaml --account <account-id>

# 3. MCP server: a file (kind McpServer, built as a safe subset by issue #190) with its bindings (the address per environment).
#    mcp-server.yaml: apiVersion robotelos.io/v1, kind McpServer, metadata.name deployments, spec.transport streamable_http,
#    spec.authType api_key, spec.authConfig {header: X-Api-Key}, spec.bindings [{environment: dev, url: https://mcp.example.com/mcp}].
#    Prints `mcp-server/deployments created version 1` and `binding deployments/dev created`. Credentials never go in the file. `<server-id>` below comes from `robotelos mcp-server list <account-id>` or `-o json` of a created server (the JSON omits the first binding; `mcp-server binding list` lists them).
robotelos apply -f mcp-server.yaml --account <account-id>
robotelos mcp-server binding set-credential <account-id> <server-id> --environment dev --credential-env DEPLOYMENTS_MCP_KEY
robotelos mcp-server sync-tools <account-id> <server-id> --environment dev
robotelos mcp-tool list <account-id> <server-id>

# 4. Skill: a file (kind Skill, MA-DECL-07). Tools are named by server and tool name, not by id;
#    a tool that was never synced (step 3) is refused with a pointer to sync-tools.
#    skill.yaml: apiVersion robotelos.io/v1, kind Skill, metadata.name deployment-diagnostics,
#    spec.description "Diagnose a failed rollout", spec.instructions "...",
#    spec.tools [{server: deployments, tool: NAME}]. The file is the whole state.
robotelos apply -f skill.yaml --account <account-id>

# 5. Read the version ids the agent pins (field versionId).
robotelos model show <account-id> <model-id> -o json
robotelos prompt show <account-id> <prompt-id> -o json
robotelos skill show <account-id> <skill-id> -o json

# 6. Agent, version, rollout (the manifests of section 5).
robotelos apply -f agent.yaml
robotelos apply -f version.yaml
robotelos apply -f rollout-dev.yaml
robotelos get rollout deployment-diagnostics/dev
robotelos get release deployment-diagnostics/1          # the release artifact

# 7. Another environment: a binding there, then the same rollout manifest with that environment.
robotelos mcp-server binding create <account-id> <server-id> --url https://mcp.prod.example.com/mcp --environment prod
robotelos mcp-server binding set-credential <account-id> <server-id> --environment prod --credential-env DEPLOYMENTS_MCP_KEY_PROD
robotelos apply -f evaluation.yaml                      # evidence, if the environment asks for it
robotelos apply -f rollout-prod.yaml                    # a gated environment answers with a pending promotion
robotelos approve promotion <promotion-id> --comment "checked"
```

What happens at each step (VERIFIED unless tagged):

- **Skill.** A skill version is instruction text plus the set of MCP tools it allows (`skills.proto`, `tool_ids`). A server whose tools a pinned skill allows is pinned by the agent too (`platform.proto:271`). A changed tool set is a new skill version; the same set stores none.
- **Publish.** `apply AgentRelease` compiles the release: the prompt text, the skill contents with their permitted tools, and the definition of every pinned tool with its server contract are copied in. Nothing is discovered at run time from the release's point of view.
- **Rollout.** Applying an `AgentRollout` makes a new generation. Each generation records, per MCP server of each release it serves, the binding version of that environment (`agent_rollout_connections`: url, `secret_ref`, transport, kind of authentication). A release is pinned when it starts to serve (a new candidate, or a new stable release); its steps, a pause, a changed strategy, the completion and an abort carry those connections, and a rollback restores the ones of the revision it returns to (issue #445). A changed address reaches an environment only with a release that starts to serve there.
- **Gated environments.** `prod` asks for an evaluation and an approval by default (`db/control/migrations/20261118170000_promotion_policy.sql:20`). Applying a rollout there creates a promotion and leaves the generation unchanged (`AgentRolloutStatus.pending_promotion`); `robotelos approve promotion` (permission `promotions.review`) lets it proceed. Approved is not succeeded: a promotion succeeds when the fleets observe the release `Ready`.
- **Status.** `get rollout` shows the desired version and generation, the phase (`Accepted`, `Progressing`, `Distributed`, `Applied`, `Ready`, `Degraded`), the observed generation and one line per fleet. Readiness is never inferred from delivery. `Deployments.GetDeploymentStatus` returns the same facts without the rollout spec.

What is **not** available for `react` today:

- VERIFIED (2026-11-26): the strategy is written with `spec.strategy: react` in the `Agent` manifest or the `strategy` input of the MCP tools `create_agent` and `update_agent_draft`. The web UI has no strategy control.
- No runtime executes a `react` release (gap G3). VERIFIED: the fleet reports such a release `Blocked` with the reason that the strategy is not wired (`fleet/agent.go:372, 421`), and the data plane refuses it at admission (`runtime/dataplane/internal/split/router.go:123`, `runtime/dataplane/internal/configprovider/provider.go:85, 95`, `turn.go:42`). It never falls through to `goal_task`. TARGET: the invariant that survives the ReAct runtime is "a strategy a process cannot run is refused at admission with a named reason and reported `Blocked`". The runtime is planned in [`REACT-STRATEGY-PLAN.md`](REACT-STRATEGY-PLAN.md) and decided in ADR 0024.
- Connections stop at the fleet (gap G6) and credentials of MCP servers cannot be resolved in the data plane; a server with `forward_user_token` will fail closed in round one (ADR 0024, ADR 0025).

TARGET behaviour of a `react` agent (ADR 0020, ADR 0024; not built): the model sees the pinned MCP tools and a catalog of the pinned skills by name and description; fetching a skill activates it and narrows the usable tools to the ones the active skills permit; `maxSteps` bounds the model steps. A `react` agent never sees semantic capabilities or typed ports.

## 7. What `goal_task` adds

A `goal_task` agent is authored, published and rolled out exactly as in section 6. The difference is what the engine plans with: semantic capabilities instead of the raw tool list.

**Today (VERIFIED).** Capabilities are not Control Plane resources and are not part of an agent or a release.

- The catalog is Go code: `reminder.create`, `restaurant.reserve`, `taxi.book` (`runtime/dataplane/capabilities/registry.go:24-33`), `agent.create_draft` (same file) and 28 `platform.*` capabilities built from Control API methods (`runtime/dataplane/capabilities/platform/catalog.go:60-209`; see [`MCP-CAPABILITY-INVENTORY.md`](MCP-CAPABILITY-INVENTORY.md)).
- What an engine offers is decided by the deployment's configuration, the same for every agent it serves: a capability is offered when a provider exists for it; the authoring and platform capabilities are offered when the engine has a Control API address and a delegation key (`runtime/dataplane/engine_role.go:272-341`).
- Every account may use the whole catalog (`Policy: allowAll{}`, `engine_role.go:256`).
- The pinned skills, tools and sub-agents of a release are compiled into it for both strategies; the goal path does not use them as capabilities.
- Typed ports (`taskplanner.PortType`, `InputTypes`, `OutputTypes`, `runtime/dataplane/planning/taskplanner/plan.go:50-66`) exist only on the compiled-in definitions.

**TARGET, stage 1 (ADR 0019 decision 2, owner decision O8).** A `goal_task` release carries a list of capability ids. Before selection and planning the engine intersects its process catalog with that list; an id the process does not know is refused at admission and the release is reported `Blocked`. A `react` release carries no such list. OPEN (ADR 0019, open point 1): where the list lives in the release and how an agent version states it in the Control API and in the manifest. PROPOSED by this document: a field of `AgentSpec` (working name `capability_ids`), a key `spec.capabilities` of the `Agent` manifest, a top-level `capabilities[]` in the release with a new schema version, and a `react` spec that names capabilities is refused at validation. Tasks: 14, 15 and 15a to 15d of [PLANNING-IMPROVEMENTS-TASKS.md](PLANNING-IMPROVEMENTS-TASKS.md); stage 2 is S2-1 to S2-7 there.

**TARGET, stage 2 (ADR 0019 decisions 3 and 4, ADR 0027).** `Capability` becomes a versioned Control Plane resource with a contract (what `taskplanner.CapabilityDef` holds today: input schema, outputs, outcome, kind, retry safety, approval, typed ports) and an implementation (`native`, `mcp`, `http`, `agent`, later `wasm`). An agent version then pins capability version ids as it pins every other dependency, and the release compile writes contract and implementation into the release. A capability may be implemented by an MCP tool inside the goal path; that does not make the tool visible to `react` and does not change the `react` tool list (ADR 0020).

## 8. Rolling out and operating

VERIFIED (`platform.proto:145-189, 727-854`, `resources.go:565-580, 944-1046`).

| Need | Command |
|---|---|
| What an environment should serve | `robotelos apply -f` with kind `AgentRollout` |
| Read one rollout, all rollouts of an agent, the history | `robotelos get rollout AGENT/ENV`, `robotelos get rollouts AGENT`, `robotelos get revisions AGENT/ENV` |
| Take a canary's next step now | `robotelos advance rollout AGENT/ENV [--generation N]` |
| Roll back | apply the earlier version again (ADR 0018) |
| Decide a promotion | `robotelos approve promotion ID [--comment TEXT]`, `robotelos reject promotion ID`, `robotelos cancel promotion ID` |
| Read promotions | `robotelos get promotion ID`, `robotelos get promotions AGENT` |
| Read agents, the draft, releases, one release | `robotelos get agents`, `get agent NAME`, `get draft NAME`, `get releases NAME`, `get release NAME/NUMBER` |
| Environments and their promotion policy | `robotelos get environments`, kind `Environment` |
| Who changed what; what the fleets reported | `robotelos get audit [AGENT]`, `robotelos get fleet-events [AGENT]`, `robotelos get fleets` |
| Ask before trying | `robotelos can-i [PERMISSION]` |
| Rename, copy an agent | `robotelos agent update|duplicate <account-id> <agent> ...` |
| Delete an agent | `robotelos delete agent NAME [--yes]` |

Output formats are `text` and `json` (`-o`). TARGET (section 5.5): `-o yaml` that re-applies (a no-op as section 5.5 defines it), `diff`, `delete KIND NAME` and `init KIND`. The decisions about rollouts and promotions are in ADR 0018; shared runtime pools in ADR 0014; fleet sync in ADR 0015.

## 9. Surfaces and their differences

VERIFIED. This table is today; section 5.5 changes the CLI column as TARGET and leaves the API as it is.

| Operation | API | CLI | MCP tool | Difference |
|---|---|---|---|---|
| Create an agent | `Agents.CreateAgent` | `apply` kind `Agent` | `create_agent` | Command id: API yes; MCP tool yes, when the caller gives one; CLI no (section 4) |
| Select the strategy | `AgentSpec.strategy` | `spec.strategy` | input `strategy` of `create_agent` and `update_agent_draft` | The web UI has no strategy control |
| Guardrails | `guardrails_input`, `guardrails_output` | no manifest key | inputs `guardrails_input`, `guardrails_output` (`mcpserver/mcpapi/agents.go:67-68`) | The manifest lacks the key |
| Rollouts, promotions, environments | yes | yes | no tool (`mcpserver/mcpapi` has none for `AgentRollouts`, `Promotions`, `Deployments`), except `revoke_agent_rollout` (issue #62) | The parity map of the MCP adapter covers the authoring services only |
| Credentials | never in the Control API | `set-credential` writes to the intake over HTTP | `set_model_credential` and `set_mcp_binding_credential` return a one-time link | By design |

## 10. Not yet available

The list is taken from the review of 2026-11-25 (workstream B, section 3) and keeps its ids. "Implementation gap" means the target is decided and the code lags. "Architectural deficiency" means the target was wrong, inconsistent or under-specified; the last column says what was decided since.

### 10.1 Implementation gaps

| Id | Gap | Evidence (VERIFIED) | Where it is decided or planned |
|---|---|---|---|
| G1 | No `Capability` Control Plane resource, store, API, CLI kind or MCP tool; catalog and providers are compiled in | `runtime/dataplane/capabilities/registry.go:24-33`; `engine_role.go:272-341`; no capability table in `db/control/migrations` | ADR 0019 |
| G2 | The release carries no `capabilities[]`; `engine.Config.Providers` is keyed by capability id | `compile.go:173-187` | ADR 0019 (release list first) |
| G3 | No ReAct runtime: the packages of the plan do not exist; `(*Models).RequestTools` has no production caller | `runtime/internal` has no `steps`, `react`, `mcpconn`, `mcptools`, `reactagent`, `toolschema` directory | ADR 0024; `REACT-STRATEGY-PLAN.md` |
| G4 | **Closed 2026-11-26** (MA-PARITY-01): the strategy is authored through the CLI manifest and the MCP tools; the web UI has no control for it | `platformcmds.go`, `mcpapi/agents.go` and their tests | ADR 0020 |
| G5 | `agents.visibility` is stored and unused | search for "visibility": the two migration lines only | ADR 0023 (O3) |
| G6 | Connections stop at the fleet: no data-plane table, no secret resolver | `db/data/migrations` has seven files, none for connections | ADR 0024 |
| G7 | The gateway serves a statically configured agent; there is no directory built from the release store | not rechecked for this document; taken from the review | ADR 0023 |
| G8 | The harness contract is unary (`Start`, `Inspect`); the message set `Model`, `Invoke`, `Emit`, `Yield` exists only in documents | `api/proto/robotelos/harness/v1/harness.proto:20-23` | ADR 0021 |
| G9 | **Closed 2026-11-26** (MA-PARITY-01): `create_agent` forwards a command id the caller supplies | `mcpapi/agents.go`; `strategy_parity_integration_test.go` | Section 4 (CLI excluded on purpose) |
| G10 | Typed ports exist only on compiled-in capabilities; no resource or manifest carries them | `plan.go:50-66` | ADR 0027, ADR 0019 |
| G11 | No per-account execution policy: every account may use the whole catalog | `engine_role.go:256` | ADR 0019 |
| G12 | **Closed 2026-11-26** (MA-PARITY-01): `apply` refuses an `apiVersion` other than `robotelos.io/v1` | `splitDocuments` in `resources.go` and its test | Section 5 |
| G13 (added) | `max_steps`: default 10 is decided but no reader applies any default; proto comment and column default say 20 | Section 3.3 | ADR 0020 decision 7 |
| G14 (added 2026-11-26) | Models, prompts, skills, MCP servers and bindings cannot be declared in files: no `apply` kind, per-type commands, references by version id; no `diff` or `init` for resources | Section 5 (kinds of `apply`), section 6 | Section 5.5; MA-DECL-01 to 36; points DO1 to DO24 (most decided on 2026-11-26, see the table in 5.5) |

### 10.2 Architectural deficiencies

| Id | Deficiency | State after the decisions of 2026-11-25 |
|---|---|---|
| A1 | How an agent references a capability was undefined | Decided in two stages (O8, ADR 0019): a list of capability ids in the release now; a versioned resource later, pinned by capability version id. OPEN (ADR 0019, open point 1): where the stage 1 list lives in the release and how the Control API and the manifest state it (section 7) |
| A2 | Strategy as tagged union with a config object versus scalar enum | Decided: scalar enum, parameters in existing spec fields (ADR 0020). Removed from this document: `strategy.config`, `planningProfile`, `maxTasks`, `stopOnApprovalRequired`, independent versions per strategy contract |
| A3 | Two definitions of Skill | Decided (O4): a skill is versioned instruction text that may narrow a run's tools, as built. `docs/PRD.md` 5.3 is corrected by its owner |
| A4 | Visibility default would make existing agents unreachable | Decided (O3), not built: section 3.2 |
| A5 | `max_steps` had two defaults and none enforced | Decided: 10, cap 50. Now an implementation gap (G13) |
| A6 | The role of `agent-sdk` was undecided | Decided (O5): section 10.3 |
| A7 | "Semantic capability graph in PostgreSQL" was never specified | Decided by ADR 0019 (resource with contract and implementation) and ADR 0027 (typed ports); no graph exists in PostgreSQL |
| A8 | Three overlapping execution selectors (`execution_type`, `strategy`, sub-agent pins) | Partly decided: `state_machine` is a carried-over setting (section 3.3). PROPOSED: refuse it for new agents |
| A9 | Execution parameters in the untyped `runtime_behavior` | OPEN. PROPOSED: validate at publish the keys the runtime reads |
| A10 | Name collisions: strategy (execution and rollout), `AgentSpec` (`controlplanev1.AgentSpec` and `server.AgentSpec`), binding (MCP binding and capability implementation), visibility (two columns) | The glossary is in `docs/architecture/README.md`. This document says "execution strategy" and "rollout strategy", and "implementation" for what a capability runs on |
| A11 | The earlier text promised a receipt lookup command and status conditions the API does not have | Decided: removed. Replay is the lookup; status is `AgentRolloutStatus` and `DeploymentStatus` |
| A12 | Dynamic sub-agents versus visibility: whether a pinned sub-agent must itself be deployed in the environment is not stated; a release pins a sub-agent by release digest, not by deployment | OPEN; not urgent before sub-agent calls are in scope |

### 10.3 Code-authoring SDK

VERIFIED (before `execution-sdk/` was removed on 2026-11-27): no Go file outside `agent-sdk/` and `execution-sdk/` imports either module path.

- `agent-sdk` (`robotelos/agent`: `Agent[I,O]`, `Context`, `CapabilityInvoker`) is **not a supported surface** (owner decision O5). An agent is defined as data through the Control Plane, as this document describes. Writing an agent as code is not offered until the remote harness defines code authoring against the message set of ADR 0021.
- `execution-sdk` (`robotelos/execution.Provider`) was **removed on 2026-11-27** (O5; ADR 0001 withdrew the provider layer; ADR 0022). Its record is in `CLEANUP-MARKED-FOR-DELETION.md`.
- There is no `Strategy` Go interface. The earlier sketch of this document (`Strategy.Step(StepInput) StepProposal`) is withdrawn. A strategy is a pure decision over committed state that returns the next harness message (`Model`, `Invoke`, `Emit`, `Yield`) as a Go value; an interface is added only when a second producer exists (ADR 0021, decisions 2, 3 and 6). The engine owns retries, continuation, fencing and durable state (ADR 0002). Model access stays behind the internal adapter and no Genkit type appears in a public schema (ADR 0009).

## 11. Conformance: what tests must keep true

| # | Rule | State |
|---|---|---|
| 1 | An omitted strategy is stored as `goal_task` and the release pins it | VERIFIED in code (`agents.go:206-210`, `compile.go:517`) |
| 2 | An unknown strategy value is refused before anything is written | VERIFIED in code |
| 3 | A schema 4 release pins a recognized strategy; the data plane refuses release metadata that disagrees with the artifact | VERIFIED in code (`fleet.ReleaseStrategy`) |
| 4 | A strategy a process cannot run is refused at admission with a named reason and reported `Blocked`; it never falls through to another strategy | VERIFIED today for `react`; stays the rule after ADR 0024 |
| 5 | References are resolved inside the caller's account; creation is atomic with the receipt | Recorded as done in `ROBOTELOS-AGENT-PROGRESS.md` (proof I01); not rechecked here |
| 6 | Same command id and payload returns the original receipt after authorization is rechecked; a changed payload conflicts | VERIFIED in code (`agents.go:240-270`) |
| 7 | Draft and status reads never bypass the shared authorization | Rule of ADR 0012; not rechecked here |
| 8 | A tool request of a strategy has no effect without policy and Operation ledger admission | TARGET for `react` (ADR 0024); nothing built |
| 9 | An `UNKNOWN` outcome stays uncertain through every projection | TARGET for `react` (ADR 0024); the rule itself is ADR 0002 |
| 10 | A `react` run is never offered a semantic capability; a `goal_task` run plans only with the capabilities of its release list | TARGET (ADR 0019, ADR 0020) |
