# The web slices on the control plane (plan)

> Status: PLAN | 2026-11-25 | Executed in part: steps 2 to 6a are done, by its own step records. Path pinned by five migrations and `runtime/controlplane/releases/compile.go`.

**Status when written:** proposal, no code. Written 2026-11-18 on the branch `feat/port-onto-control-plane` (commit `2921cbb`, from
`claude/robotelos-go-prd-plan-review-c5ae6c`). It answers one decision of the owner: the **control plane line (A)** is the base, the
**web line (B)** is moved onto it. A's tables and A's agents service are the truth; B's duplicate agents service and
B's own rollout proposal (`feat/rollout`, `rollout-slice.md`, a document only) are dropped; the pages talk to the control plane's API.

**Sources read.**
(A) this worktree: `docs/architecture/{hybrid-control-plane-prd,hybrid-control-plane-implementation-plan,control-plane-poc}.md`,
ADR 0011, 0012, 0013, 0016; `db/control/migrations/*` (24 files), `db/data/migrations/*`, `db/README.md`;
`runtime/controlplane/{core,agents,deploy,platformapi,releases,apiserver} runtime/controlplane/internal/server`, `runtime/controlplane/internal/web/auth`,
`runtime/internal/mcpapi`, `runtime/cmd/robotelos`, `api/proto/robotelos/controlplane/v1/{accounts,platform}.proto`, `apps/console`, `platform/`.
(B) exported with `git archive` into a scratch directory, not into any worktree: `origin/feat/agents` (the five Go slices, stacked) and
`origin/feat/ui-agents` (the UI); the handoff and plan documents of line B, `{prompts,skills,mcp-servers,agents}-slice.md`;
their migrations `20261117110000` to `20261118110000`, protos, services, adapters, MCP tools, CLI, tests.
Not read: the 217 agent route files of the earlier web app, the bodies of B's integration tests (counted and skimmed only),
the content of `ui/` beyond its layout, `lib/control-api.ts` and the Playwright config. Claims that rest on reading only are marked
**[unverified]**.

**Run to verify (scratch PostgreSQL 16 on a private port, then stopped; nothing in this worktree changed):**
`go build ./...` and `go vet ./runtime/controlplane/...` on this worktree (clean); then the real migration runner
(`robotelos db migrate up --dir <engine>:<control>`) against three databases:
1. A's engine chain and A's control chain (applies), then B's five migrations added to the engine chain:
   `20261117110000_ai_models.sql` **fails**: `column "current_version_id" referenced in foreign key constraint does not exist (42703)`.
2. The same, on an empty database with all files merged: **fails at the same file**. The chain does not get past B's first slice.
3. B's own tree applied first (a developer database of B), then A's chains: `20261117100000_control_plane_resources.sql` **fails**:
   `there is no unique constraint matching given keys for referenced table "agent_versions" (42830)`. Also, B's three identity
   migrations in `db/migrations` and A's in `db/control/migrations` have the same version: the loader refuses
   (`share the version 20261115104500`). The two sets of files are byte-identical (`diff`), A only moved them.
So a plain merge is impossible in both directions, and existing developer databases of B must be recreated (nothing is deployed;
`db/README.md` says the same of earlier renames).

## 0. The eight most important findings

1. **A already contains the identity, account, membership, role and invitation tables, byte for byte B's** (moved into the
   control chain). Decision "same identity tables" is already true; only B's copies in `db/migrations` must go.
2. **A has the dependency tables (`ai_models`, `prompts`, `skills`, `mcp_tools` and their versions) but no service, no API, no MCP tool,
   no CLI command and no UI for them.** Only `platformtest` fixtures write them. B has all of that. So for Models, Prompts, Skills and
   MCP servers B's services stay (rebuilt on A's tables); for Agents A's service stays and B's is dropped.
3. **A's tables are a thin subset of B's**: no personal scope, no sealed credentials, no `mcp_servers`, no health checks or call
   attempts, no `skill_version_tools`, no prompt output contract, no skill modality/channels, no `current_version_id` pointers.
   The rest of B's requirements are already met or exceeded: composite `(id, account_id)` keys, `ON DELETE RESTRICT`, an
   immutable-version trigger, the draft model of ADR-0067 (`is_working_draft`, `draft_revision`, `released_revision`), tool-version pins
   in `agent_version_tools`, sub-agent links with a cycle guard, compiled releases, a trigger that forbids editing a published version.
   (The owner's list named some of these as missing: they are not.)
4. **Row level security would silently void B's rules.** A's `account_isolation` policy is `FOR ALL TO robotelos_app USING (account_id = ...)`
   on every dependency and agent table. PostgreSQL ORs permissive policies of one role and command, so B's `account_read`/`account_write`
   (personal scope, `models.manage`) added beside it would never restrict anything. A port must `DROP POLICY account_isolation` on those
   tables and replace it, not add to it. [standard PostgreSQL semantics; not run]
5. **Both lines define `service Agents`, the messages `Agent`, `AgentVersion`, `CreateAgentRequest`, ... in package
   `robotelos.controlplane.v1`, and the REST paths `POST/GET /api/v1/accounts/{account_id}/agents` and `GET .../agents/{agent_id}` with
   different bodies.** B's `agents.proto` cannot coexist with A's `platform.proto`. The Wails console (`apps/console/control.go`)
   and `platform/` already call A's `Agents` RPCs, so A's shape is the one other programs depend on.
6. **A's rules differ from B's in places that matter**: A's immutability trigger forbids `DELETE` of any dependency version and of any
   published agent version, and A's deployments, releases and approvals reference versions with `RESTRICT`. B's `Delete*` operations
   (hard delete of an unused model, prompt, skill, agent) cannot work unchanged. The PRD says to prefer tombstones. B's `expected_version`
   / `force` / `VERSION_CONFLICT` / protovalidate rules (handoff rules 4 and 5) are missing in A (`platform.proto` has no
   `buf.validate`; conflicts are `ABORTED` with a message only; no `force`).
7. **Credentials**: B seals a credential into `credential_ciphertext` (AES-GCM, account id as AAD, `credentialseal`), which is the ADR 0005
   decision 1 shape. A's `ai_model_versions.secret_ref` is a reference only, and the release compiler refuses a secret value
   (`ErrSecretInRelease`). Both are right; they must be joined (the release carries a reference, the ciphertext stays in the control
   database). How the engine, which runs against the **data** database and may not read the control database (ADR 0013 decision 3), gets
   the secret is **undecided** in A (the engine is not integrated, `implementation-plan.md` status: "B1 not built") and must be asked.
8. **MCP and CLI parity**: B has MCP tools (`mcpapi/{models,prompts,skills,mcpservers,agents}.go`, 38 tests) and per-resource CLI verbs
   with parity tests for all five slices. A's MCP server has **only the ten account tools** (`mcpapi.go` lines 41-50) and A's CLI is kubectl style
   (`apply`, `get`, `advance`, `approve`, `can-i`, ... with an `rpcToCommand` parity map). A's plan lists "UI and MCP parity beyond the console
   view" as not built. The owner's rule "every UI feature also works through MCP and CLI" is met by B for its slices and by neither line for
   deployments, promotions and fleets.

Other facts: `main` already contains the Models slice (#25) and the faultkit work; A branched at #14 and has not merged `main`, so
merging `main` into A collides on Models as well (section 3). ADR number 0016 exists twice (A's rollouts ADR, `main`'s OpenBao ADR).
A does not touch `ui/` at all, so the UI branches merge into A without a path conflict.

## 1. What A has and what B has, per resource

"A" = this worktree. "B" = `origin/feat/agents` (Go) and `origin/feat/ui-agents` (UI).

### 1.1 AI models

| | A has | B has | Difference |
|---|---|---|---|
| Tables | `ai_models(id, account_id, name, description, version, created_by, ...)`, `ai_model_versions(provider, model, parameters jsonb, secret_ref, status)`, `UNIQUE(account_id,name)`, composite FK `RESTRICT` | `ai_models(model_type, labels, is_active, current_version_id, updated_by)`, `ai_model_versions(provider CHECK list, provider_model_id, auth_strategy, auth_config, credential_ciphertext, credential_key_id, context_window, max_output_tokens, capabilities[])`, `ON DELETE CASCADE`, no composite keys | Disjoint column sets; same two table names. |
| Service / API | none | `models` (28 tests), `modelapi` (12), `models.proto` (7 RPCs: list, get, create, update, archive, unarchive, delete), REST `/api/v1/accounts/{id}/models` | A has nothing to keep. |
| MCP / CLI | none | `mcpapi/models.go`, `robotelos model ...`, parity tests | |
| Credentials | `secret_ref` text; compiler refuses secret values | sealed ciphertext + key id, `CHECK ((ciphertext IS NULL) = (key_id IS NULL))` | Join them (section 2.6). |
| Tests | pgTAP (control-plane.test.sql, 145 assertions for all tables) and `platformtest` builders | pgTAP `ai-models.test.sql` (14), integration tests incl. concurrency, live and earlier e2e | |

### 1.2 Prompts

| | A has | B has | Difference |
|---|---|---|---|
| Tables | `prompts(name, description, version)`, `prompt_versions(content, status)`; `UNIQUE(account_id,name)` | `prompts(prompt_type chat/completion/personality, features, scope team/personal, owner_user_id, current_version_id)`, `prompt_versions(content, args, messages, output_mode, output_schema, output_enum_values, output_examples, output_strict)`; per-scope unique indexes | B: personal scope, personality type, output contract. |
| Service / API | none (`agents.resolveSource` reads `prompt_versions.content` only) | `prompts` (29 tests), `promptcontract` (1102 lines), `promptapi`, `prompts.proto` (7 RPCs incl. `DuplicatePrompt`), `promptpatch` | |
| MCP / CLI | none | `mcpapi/prompts.go`, `robotelos prompt ...` | |

### 1.3 Skills

| | A has | B has | Difference |
|---|---|---|---|
| Tables | `skills`, `skill_versions(content, metadata jsonb, status)` | `skills(scope, owner_user_id, current_version_id)`, `skill_versions(instructions, modality, channels[], examples[], features)`, `skill_version_tools(skill_version_id, tool_id)` RESTRICT to `mcp_tools` | B: scope, typed fields, tool links. A's compiler reads `content` and `metadata`. |
| Service / API / MCP / CLI | none | `skills` (36), `skillapi`, `skills.proto`, `skillpatch`, MCP, CLI | |

### 1.4 MCP servers and tools

| | A has | B has | Difference |
|---|---|---|---|
| Tables | `mcp_tools(account_id, server_name text, name, description)` unique `(account_id, server_name, name)`; `mcp_tool_versions(mcp_tool_id, definition jsonb)` | `mcp_servers` (url, transport, auth_type, auth_config, forward_user_token, status, health_percentage, version, archived_at), `mcp_server_versions`, `mcp_server_secrets` (ciphertext), `mcp_tools(server_id FK, removed_at, current_version_id)`, `mcp_tool_versions(tool_id, title, description, input_schema, output_schema, annotations, needs_approval, needs_auth, definition_hash)`, `mcp_server_health_checks`, `mcp_tool_call_attempts` (PENDING/SUCCEEDED/FAILED/UNKNOWN), `skill_version_tools` | A has no server entity at all. Column `mcp_tool_versions.tool_id` (B) vs `mcp_tool_id` (A). |
| Service / API | none | `mcpservers` (22 tests), `mcpclient` with egress guard (885 lines), `mcpmock`, `mcpserverapi`, `mcp_servers.proto` (12 RPCs: sync, check health, call tool, ...) | |

### 1.5 Agents, drafts, versions, releases

| | A has | B has | Difference |
|---|---|---|---|
| Tables | `agents` (name, description, metadata, `visibility`, `category`, `current_version_id`, `version` record counter), `agent_versions` (draft = row with `version=0, is_working_draft`; `draft_revision`, `released_revision` triggers; status draft/published/preview/retired; guardrails, execution_type), `agent_version_{prompts,skills,tools,agents}`, `agent_releases` (compiled artifact, digest, schema version, one per version) | `agents` (scope, owner_user_id, category default 'general', `version` record counter, `current_version_id`, `draft_version_id`), `agent_versions` (draft has `version NULL`; model, prompt, personality, temperature, max_steps, interrupt_on, voice_settings, runtime_behavior), `agent_version_{skills,tools}` | A is richer (releases, sub-agents, guardrails, preview, trigger-based draft revision). B has scope/owner, `category`, name unique over both scopes (A is unique per account too). |
| Rules | `UpdateDraft` with `expected_revision`, no write when `sameSpec`; `CreateVersion` returns the latest version when nothing changed, otherwise compiles the release in the same transaction; deferred trigger "a version has a release"; preview runs in dev only | Draft/release, fingerprint to find unreleased changes, `CreateAgentVersion` refuses with FAILED_PRECONDITION when nothing changed, one transaction create with version 1, team agent may not pin personal prompts/skills | Both satisfy "a version only when something changed". |
| Operations | `CreateAgent` (draft only, **no version 1**), `GetAgent`, `ListAgents` (paging only), `GetAgentDraft`, `UpdateAgentDraft`, `CreateAgentVersion(preview)`, `ListAgentVersions`, `GetAgentRelease` | `ListAgents` (query, scope, category), `GetAgent`, `ListAgentVersions`, `CreateAgent` (+v1), `UpdateAgent` (metadata and draft, `expected_version`, `force`), `CreateAgentVersion`, `DuplicateAgent`, `DeleteAgent` | A lacks: edit of name/description/category, duplicate, delete, list filters and counts, `force`, `ErrorInfo VERSION_CONFLICT`, binding checks by name, personal scope. B lacks: releases, sub-agents, preview, guardrails, execution type. |
| MCP / CLI | none for agents; CLI `apply Agent|AgentVersion`, `get agents|agent|draft|versions|version` | 8 MCP tools, `robotelos agent list|get|versions|create|update|release|duplicate|delete`, parity tests | |
| Tests | `agents` (22 tests + rules), `platformapi` (17), `e2e` (59), pgTAP | `agents` (22), `agentapi` (13), pgTAP `agents.test.sql` (36) | |

### 1.6 Environments, deployments, promotions, rollouts

| | A has | B has | Difference |
|---|---|---|---|
| Tables | `environments` (fixed `dev`/`stg`/`prod`, stg disabled by default, seeded by trigger on account insert), `agent_rollouts` (desired state per agent and environment, generation; created as `active_agent_versions`, renamed by `20261118210000`), `agent_rollout_revisions` (history; was `deployments`), `agent_rollout_observations` (was `agent_deployment_status`), `promotion_requests`, `promotion_approvals` (digest-bound, requester cannot approve), `evaluation_results`, rollouts with strategy, steps and revisions (`20261118190000`..`210000`), `fleets*`, `runtime_pool_*`, `agent_deployment_status` | none (the proposal `rollout-slice.md` on `feat/rollout`: a document of 551 lines, no code) | B's proposal is dropped. |
| API | `Deployments`, `AgentRollouts`, `Promotions`, `Permissions`, `Audit`, `FleetEvents`, `Fleets` in `platform.proto`, 30+ RPCs, all with CLI mapping | none | |
| UI | the Wails console "Management view" (`apps/console`) uses it; no Next.js page | staged routes only (`agents`, `agent`, `personalities`, copied unchanged, not wired) | |
| Environments in B | | five rows `draft, dev, stg, prod, unknown` (`agents-slice.md` section 1) | A has three and says draft is an authoring state, not a target (ADR-0060 of the earlier web app, cited in the migration). |

### 1.7 Accounts, identity, web sessions, roles, permissions

| | A has | B has | Difference |
|---|---|---|---|
| Identity tables | `robotelos_users`, `robotelos_external_identities`, `roles` (owner, maintainer, developer, reporter, operator), `accounts`, `accounts_memberships`, `robotelos_web_sessions`, `invitations`, `role_permissions`, `active_account_id` | **identical files** in `db/migrations` | None. A moved them to `db/control/migrations`. |
| Permissions | 13 named permissions in `core.Permission`, seeded in `20261118150000`/`180000`; checked in Go by `core.Require` inside every transaction (`core.InTx`), role names in `role_permissions` (data, not code); `ListPermissions` RPC and `core.Held` return the caller's role and permissions | `models.manage` (owner, maintainer), `prompts.manage`, `skills.manage`, `mcp.manage`, `agents.manage` (owner, maintainer, developer); checked in Go (`tenanttx`) **and** in RLS (`robotelos_account_permission`) | B's open item "Account.permissions RPC" is already built in A. Names differ for agents: A `agents.read/create/update`, `versions.publish`, `agents.deploy`; B `agents.manage`. |
| Web path | `accounts` role of `runtime/controlplane/cmd/controlplane` (`robotelos_web`, member of `robotelos_app`): OIDC code flow + PKCE, opaque cookie session `robotelos_session`, grpc-gateway over `bufconn`, **`web/auth.Extension{RegisterServer, RegisterHandlers}`** to add services behind the same session, plus a native gRPC listener (bearer tokens) for CLI/MCP | same role, but `apiserver.NewWithServices` and five `Register*Handler` calls added by hand in `controlapi.go` | A's `Extension` is the better seam; B's per-service wiring is replaced by it. |

### 1.8 Tenancy, audit, outbox

| | A has | B has |
|---|---|---|
| RLS | `account_isolation` (account only) on 24 tables for `robotelos_app` (names as created in `20261117100000`; three were renamed later); `control_all` for `robotelos_control`; `fleet_granted` for `robotelos_fleet`; seed policy for environments | `account_read` / `account_write` per table, with scope and permission |
| Audit and outbox | every service call writes `audit_events` and `outbox_events` in the same transaction (`core.Audit`, `core.AppendOutbox`); outbox feeds the reconciler | none: B's services write neither |
| Test SDK | `platformtest` (private schema per test, pools per role, builders) | `pgtest` + per-package fixtures |

### 1.9 UI

A: `ui/` is the shell only (`[[...path]]` legacy routes, `auth`, `api` proxy, one e2e spec); no resource pages; the console is Wails. B: `ui/` has the copied
the web UI and, at the time, the starter-kit-derived components under `vendor/` (removed since: see `ui-independence.md`), `app/workspace/[account]/{models,prompts,skills,mcp}`
wired to the REST gateway through `lib/control-api.ts` (server-side `fetch`, session cookie forwarded, `Origin` set for writes), Playwright projects `live`
(own tests, real Keycloak and PostgreSQL) and `earlier version` (the earlier tests, unchanged, depend on `live`; since folded into `live`, see `ui/README.md`), `scripts/ui-e2e.ps1`. Agents routes are staged only.

## 2. Schema comparison, table by table

Legend for the verdict: **A** = take A's, **B** = take B's, **both** = both are needed.

### 2.1 Keys, cascades, scope (all dependency tables)

| Point | A | B | Right for the owner's rules |
|---|---|---|---|
| Id | `DEFAULT gen_random_uuid()` | no default, the service supplies the id | A (additive: B's inserts that name an id still work). |
| Tenant key of children | composite `(parent_id, account_id) -> parent(id, account_id)`, `UNIQUE(id, account_id)` everywhere | single-column `parent_id REFERENCES parent(id)`; only the agent migration adds `UNIQUE(account_id,id)` to four version tables | **A**: a version of another account cannot be attached even by a service bug. |
| Version -> parent | `ON DELETE RESTRICT` | `ON DELETE CASCADE` (agent versions too) | **A** for anything a release can pin (PRD section 9, "RESTRICT, tombstones instead of cascaded deletion"). B's "delete a never-used prompt" needs a controlled exception (section 2.4). |
| Version immutability | trigger `robotelos_dependency_version_guard` forbids UPDATE and DELETE of all four version tables; `robotelos_agent_versions_guard` forbids editing or deleting a published version; link guard; release guard; deferred "version has a release" | service convention only for dependency versions; B adds `robotelos_agent_release_guard` for agents (allows the delete when the agent row is already gone) | **A** (database-enforced). B's allowance for cascading deletes is the one thing to carry over. |
| Scope | none: every row is account-wide | `scope team/personal`, `owner_user_id`, `CHECK`, per-scope unique names (prompts, skills), one name over both scopes (agents) | **B**, if personal scope is kept (design question 2). Needed on `prompts`, `skills`, `agents`. Models, MCP servers: account-wide in both. |
| Names | `agents`: 1-64, `^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`, no `--`; the others unconstrained | same agent rule, and the same rule on prompts and skills; MCP server name `^[A-Za-z0-9]...[A-Za-z0-9]$` | **B** (stricter, in `CHECK`s and in `.proto`). |
| Pointer to current version | `agents.current_version_id` only | `current_version_id` on every parent | **B** (additive, makes list queries cheap). A's code derives "current" as the highest number. |
| Parent counter `version` | present on `ai_models`, `prompts`, `skills`, `mcp_tools`, `agents` (record counter); no code reads it for the four dependency kinds | B's lock for models, prompts, skills is the **latest version number** (`expected_version`); agents use the record counter | Keep B's rule (one number is the lock) and keep the A column in step with it or leave it unused. Needs the owner's yes (question 8). |

### 2.2 `ai_models`, `ai_model_versions`

| Column / rule | A | B | Verdict |
|---|---|---|---|
| `name` | `text`, unique per account | `varchar(64) CHECK length>0`, unique per account | both unique; add B's `CHECK`. |
| `description` | yes | no | A. |
| `model_type`, `labels`, `is_active`, `current_version_id`, `updated_by` | no | yes | B, add. |
| Version `provider` | free text | `CHECK IN (openai, azure, anthropic, google, aws, huggingface, cohere)` | B's list as a `CHECK ... NOT VALID` or in `.proto`; new providers are a migration. Later addition: `ollama`, which pairs only with auth strategy `none` (no credential, no `secret_ref`; the server address is gateway configuration), see [models-slice.md](models-slice.md). |
| Version model id | `model` | `provider_model_id` | keep A's `model` (the compiler and fixtures use it); B's service maps to it. |
| Version config | `parameters jsonb` (object) | `auth_strategy`, `auth_config`, `context_window`, `max_output_tokens`, `capabilities[]` | both: add B's columns, keep `parameters`. B's `NOT NULL`s need defaults or A's `platformtest` builder changes (it inserts only `provider, model`). |
| Secret | `secret_ref` | `credential_ciphertext`, `credential_key_id` | both (2.6). |
| `status` | `published` | none | A, keep. |
| RLS | `account_isolation` | `account_read`, `account_write` with `robotelos_can_manage_models` | replace A's with B's (finding 4). |
| Grants (`robotelos_app`) | parents SELECT, INSERT, UPDATE; versions SELECT, INSERT | all four DELETE too | A plus a narrow DELETE where the delete rule allows it. |

### 2.3 `prompts`, `prompt_versions`; `skills`, `skill_versions`

| Point | A | B | Verdict |
|---|---|---|---|
| Prompt version fields | `content`, `status` | `content` (non-empty), `args`, `messages`, `output_*` (contract), no `status` | add B's columns to A's table; keep `status`. |
| Prompt type | no | `prompt_type chat/completion/personality`, `features` | B. The agent's personality picker needs it. |
| Skill version fields | `content`, `metadata jsonb`, `status` | `instructions`, `modality`, `channels[]`, `examples[]`, `features jsonb`; tools in `skill_version_tools` | `content` = B's `instructions` (rename in B's code, not the column); add the rest; `metadata` kept for the compiler. |
| `skill_version_tools` | none | `(skill_version_id, tool_id)`, `RESTRICT` to `mcp_tools`, composite account FK | B, add (agents pin tool **versions**; skills pin tools: the skill part floats, as B documented). |
| Names | unique per account | unique per scope (team per account, personal per owner) | B (with scope). |
| Release effect | compiler resolves `content` of pinned versions | | The compiler must also carry the new fields that change behaviour (output contract, modality, channels, tools) into the artifact: a **schema_version bump** of `releases.SchemaVersion` (currently 1). [unverified that no deployed release exists; the PoC is not deployed] |

### 2.4 `mcp_*`

A's `mcp_tools` has no server. B's model is a superset, so the port **adds** `mcp_servers`, `mcp_server_versions`, `mcp_server_secrets`, `mcp_server_health_checks`,
`mcp_tool_call_attempts`, `skill_version_tools`, and **alters** `mcp_tools` (add `server_id` FK, `current_version_id`, `removed_at`, `updated_at` exists) and
`mcp_tool_versions` (add `title`, `description`, `input_schema`, `output_schema`, `annotations`, `needs_approval`, `needs_auth`, `definition_hash`).
Rules to settle: keep A's `definition jsonb` as the one input of the release compiler (the service writes it from the typed columns, or the typed columns are
derived views of it); `server_name` stays and must be kept equal to the server's name (a server rename would drift it: forbid rename or update both in one
transaction, [unverified] whether B allows a rename); A's unique `(account_id, server_name, name)` and B's unique `(server_id, name)` agree when the two names
are in step. B's `mcp_tool_call_attempts.tool_version_id ... ON DELETE SET NULL` against A's immutable-delete trigger: attempts are not versions, so fine; but the FK from
`skill_version_tools` and `agent_version_tools` to a tool **version** or **tool** (B: tool, agent: version) must be `RESTRICT` as A does.

**Delete rule (applies to 2.2 to 2.5).** A's trigger forbids any delete of a version row, B's `Delete*` removes unused resources. Recommended: change the guard to
"a version row may be deleted only in the same statement as its parent when nothing pins it" (the pattern of B's `robotelos_agent_release_guard`: allow when the parent
row no longer exists) and add `GRANT DELETE` on the parent tables. A pinned version stays protected by the `RESTRICT` keys. Anything that was ever released or deployed is
archived, not deleted (`archived_at`, as MCP servers and models already have).

### 2.5 `agents`, `agent_versions`, links

| Point | A | B | Verdict |
|---|---|---|---|
| Draft marker | `version = 0`, `is_working_draft`, `CHECK` on status | `version IS NULL` | **A** (`UNIQUE(agent_id, version)` works either way; A's code and triggers use 0). |
| Draft revision | trigger-counted `draft_revision` on the draft **and** its link rows (every writer counted) | no counter; fingerprint compare | **A**: also catches writers that skip the service. The fingerprint idea of B (one canonical form shared with copy-to-project) is kept only for the later copy feature. |
| `expected_*` | `expected_revision` of the draft | `expected_version` of the agent record | both exist in A (`agents.version` and draft revision). The UI must send the draft revision for edits of the spec and `agents.version` for edits of name/description/category (new RPC). |
| Model/prompt pins | `ai_model_version_id NOT NULL`, `prompt_version_id` nullable, personality | model and prompt `NOT NULL` | A (nullable prompt) unless the owner wants B's strictness (question). |
| Behaviour fields | + `guardrails_config`, `execution_type` | `voice_settings`, `runtime_behavior` (opaque objects, both have them) | A. |
| `visibility` (agent: public/internal; version: private) and version `status` | present | left out on purpose | A. |
| Scope / owner | none | `scope`, `owner_user_id` | B, add (with the deploy guard in 2.7). |
| `category` | nullable | `NOT NULL DEFAULT 'general'` 1-64 | B's default; keep nullable column with default. |
| `agent_versions.agent_id` delete | `RESTRICT` | `CASCADE` | A. Hard delete of an agent only when it has no created version (2.4 rule). |
| Links | `agent_version_{prompts,skills,tools,agents}` with `added_at/by`, guard, draft counter | `agent_version_{skills,tools}` | A. |
| Tool pins | `agent_version_tools.mcp_tool_version_id` `RESTRICT` | `tool_version_id` `RESTRICT` | **same decision** (owner decided "tool versions" on 2026-11-18). Column name differs; A's wins. |
| Release | `agent_releases` (`artifact`, `digest`, immutable) | version id is the release ref | A (PRD invariant 4 and ADR 0013). |

### 2.6 Sealed credentials against `secret_ref`

Keep both columns, with one meaning each. B seals at write time (`credentialseal`, key from `ROBOTELOS_WEB_CREDENTIAL_KEY_FILE`) and stores ciphertext;
the service sets `secret_ref = 'secret://models/<version id>'` (and `secret://mcp-servers/<version id>`), which is what the release artifact carries.
The compiler's `ErrSecretInRelease` test stays. What is **not** decided: how the engine, in the data database, resolves a `secret://` reference
(ADR 0005 says ciphertext in PostgreSQL decrypted by the engine's Broker, ADR 0013 forbids the engine to read the control database; ADR 0016 of `main`
(OpenBao) keeps the same structure). See question 4. `mcp_server_secrets.ciphertext` and `auth_config` must never appear in `ListMcpServers` or in an audit
detail (B's tests cover the API side; A's `core.Audit` details are free-form and need a rule).

### 2.7 Constraints B needs that A's deployment side would break

- A personal agent must never be deployed, promoted or rolled out (a personal agent is invisible to the other members; fleets serve account-wide). Needs a
  check in `deploy` and a trigger on `agent_rollouts`, `agent_rollout_revisions` and `promotion_requests`
  (like A's preview guard in `20261118230000`, which already guards `agent_rollouts` and `promotion_requests`). [A's `deploy` code not read for the agent lookup; unverified how it would behave under the new policy.]
- A team agent may pin only team prompts and skills (B's rule, not from the earlier web app): the service checks; a trigger on the link tables would make it a data property.
- Fleet and worker policies (`fleet_granted`, `control_all`) stay and see everything: correct for a release that only carries compiled team content.

### 2.8 RLS, grants, in one list

1. Replace `account_isolation` by account + scope (+ permission for B's tables) on: `ai_models`, `ai_model_versions`, `prompts`, `prompt_versions`, `skills`,
   `skill_versions`, `mcp_tools`, `mcp_tool_versions`, `agents`, `agent_versions`, the four link tables, `agent_releases`. Keep `control_all` and the fleet policies.
2. New B tables get `account_read` / `account_write` as in B, and `control_all` for `robotelos_control` is not needed unless the reconciler reads them [unverified: whether A's
   pgTAP asserts a `control_all` policy on every account table].
3. Grants: B's `GRANT SELECT, INSERT, UPDATE, DELETE ... TO robotelos_app` must be narrowed: no UPDATE on version tables (A's triggers refuse it anyway), DELETE only where 2.4 allows.
4. Every new file must run twice (pgTAP applies each migration twice) and the control chain must still apply alone (no reference to engine tables).

## 3. Collisions a merge would cause

### 3.1 Files changed on both sides (from `git diff --name-only 6989ed1 <side>`; 6989ed1 is the merge base of A, B and `main`)

| File | A's change | B's change | Resolution |
|---|---|---|---|
| `runtime/controlplane/agents/` (`agents.go`, tests) | A's service (796 lines, `Spec`, `Draft`, `Version`, `Release`) | B's service (1708 lines in `agents.go`, `spec.go`, tests), same package name and same exported names | **Delete B's package.** Extend A's. |
| `runtime/controlplane/apiserver/apiserver.go` | unchanged signature, `New(authenticate, accounts, logger)` | `NewWithServices(Services{Accounts, Models, Prompts, Skills, McpServers, Agents})` + protovalidate interceptor | Take A's `New`, add the protovalidate interceptor to it; drop `Services`. |
| `runtime/controlplane/internal/web/auth/controlapi.go`, `oidc.go` | `Extension` list | five hard-coded `Register*Handler` blocks, `newControlGatewayWithServices` | Take A's `Extension`; B's services register through one. |
| `runtime/controlplane/internal/server/accounts.go`, `native.go` | `buildPlatform` (agents, deploy, audit, fleet events, fleets), `startNativeAPI(... platform ...)` | builds five services, reads `ROBOTELOS_WEB_CREDENTIAL_KEY_FILE`, `ROBOTELOS_MCP_EGRESS_ALLOW(_HTTP)`, passes them to `NewWithServices` and `startNativeAPI` | Put B's construction in a new file `server/authoring.go` returning a `platformapi`-style `Services`; one line in `accounts.go` and `native.go`. |
| `runtime/internal/mcpapi/mcpapi.go` | unchanged (ten account tools) | 5 new files + generic helpers, parity tests | Take B's generator pattern, adapt agents to A's RPC names. |
| `runtime/cmd/robotelos/api.go`, `accountcmds.go` | `platformClients`, `dial` for platform services | `apiRuntime` struct with the five new clients | Merge by hand: one struct for all clients. |
| `runtime/dataplane/gateway/config.go` | `RequiredSchemaVersion = "20261118300000"`, a test keeps it equal to the newest file in **both** `db/migrations` and `db/control/migrations` | `"20261118110000"` | Take A's rule; the constant becomes the newest port migration (every step bumps it). |
| `Makefile` (`test-integration` list) | adds agents, deploy, fleets, fleetsync, fleetevents, reconcile, platformapi, platformtest, e2e, ... | adds models, prompts, skills, mcpservers, agents; `test-faults` | union of lists. |
| `.testcoverage.yml` | exclusion regex `(agents|core|deploy|fleets|fleetsync|reconcile|platformapi)`, `platformtest|e2e`, `releasestore` | per-package exclusions for models, prompts, skills, mcpservers, agents, tenanttx; total threshold 42 to 45 | Union. **Do not lower the 45 floor and add no new exclusion without the owner's yes** (rule 6); B's five exclusions were agreed by the owner, A's were not recorded as agreed [unverified]. |
| `db/README.md`, `docs/README.md`, `REUSE.toml`, `internal/architecture/architecture_test.go`, `go.mod`, `go.sum`, `go.work.sum`, `apps/console/go.{mod,sum}` | chain table, new packages, modules | rows for B's migrations; faultkit rule | mechanical. |

Files that exist only on `main` and touch the same area: `db/migrations/20261117110000_ai_models.sql`, `runtime/dataplane/models`, `modelapi`, `mcpapi/models.go`,
`modelcmds.go` (PR #25). A has none of them.

### 3.2 Tables with the same name and different shape

`ai_models`, `ai_model_versions`, `prompts`, `prompt_versions`, `skills`, `skill_versions`, `mcp_tools`, `mcp_tool_versions`, `agents`, `agent_versions`,
`agent_version_skills`, `agent_version_tools`, plus the functions `robotelos_account_permission`/`robotelos_can_manage_models` (B only) and `robotelos_account_id`
(A only). B's `CREATE TABLE IF NOT EXISTS` does **not** reshape A's tables: it silently keeps A's shape and then fails on the first statement that names a column A lacks
(`current_version_id`, `scope`, `server_id`: verified, section "Run to verify"). Worse, a statement that does not name a missing column would succeed and leave a hybrid. So B's migrations
must never be applied as they are; they become `ALTER TABLE ... ADD COLUMN IF NOT EXISTS` migrations (and `CREATE TABLE IF NOT EXISTS` only for the tables A lacks).

### 3.3 Migration chains and timestamps

- Where each of B's migrations goes: **all five into `db/control/migrations/`**, as new files with timestamps **after `20261118300000`**. Reasons: they reference `accounts`,
  `robotelos_users`, `role_permissions`, which exist only in the control chain; the engine chain must not depend on them; the data chain is applied to data databases that must hold no
  authoring table (ADR 0013 decision 1); the control chain "stands on its own" (a pgTAP run applies it alone).
- B's five timestamps (`20261117110000`, `20261117120000`, `20261118090000`, `20261118100000`, `20261118110000`) lie **between** A's applied versions. In a database A already applied,
  a migration with a lower version than the newest recorded is shown as `pending` but applies after later ones: depending on order it fails (as run) or
  succeeds in the wrong shape. They are dropped, not renumbered.
- `20261118090000` is also the version of `db/data/migrations/20261118090000_release_store.sql`. The loader refuses two files of one version **only when it loads both chains into
  one list**; the data chain is applied to a data database, but a data database "applies the engine chain and this one" (`db/README.md`). If B's skills migration stayed in
  `db/migrations` it would land in every data database and collide. Another reason to keep authoring tables out of the engine chain.
- B's three identity migrations in `db/migrations` (same content as A's) are **deleted** in the port.
- `robotelos db migrate up`'s default loads the engine and control chains (`LoadInstance`); `platformtest.MigrationsDir` and `pgtap` do the same. No runner change is needed.

### 3.4 Protobuf

| Clash | Detail | Resolution |
|---|---|---|
| `service Agents` and its messages | A `platform.proto`: `CreateAgentRequest{account_id,name,description,spec}`, `Agent{id,name,description,current_version_id,revision}`, `AgentVersion{number,status,release_id,digest}`; B `agents.proto`: different fields, same names | One service. Remove B's `agents.proto`; extend A's `Agents` (section 4). Two files defining the same fully-qualified name make the generated Go packages panic at start-up ("name conflict") [not run]. |
| REST paths | both `POST/GET .../agents`, `GET .../agents/{agent_id}`; A `PUT .../agents/{agent_id}/draft`, `POST .../agents/{agent_id}/versions`; B `PUT .../agents/{agent_id}`, `POST .../agents/{agent_id}:createVersion`, `:duplicate`, `DELETE` | A's paths stay; B's `PUT .../agents/{agent_id}` becomes metadata update only, `:duplicate` and `DELETE` are added. |
| Other files | `models.proto`, `prompts.proto`, `skills.proto`, `mcp_servers.proto`: no counterpart in A, package `robotelos.controlplane.v1`, fine | kept; `accounts.proto` of B = A's + protovalidate annotations; `buf.yaml` gains the `protovalidate` dependency. |
| Validation | A: no `buf.validate` in `platform.proto` (0 occurrences); B: rules in every request | Add rules to A's messages (owner rule 5) and the interceptor. |
| Errors | A: `ErrConflict` to `ABORTED` message only; B: `ABORTED` + `ErrorInfo reason VERSION_CONFLICT` + current record | Add the `ErrorInfo` to `platformapi.toStatus`. |

### 3.5 Permissions and roles

A's names (`agents.read|create|update|deploy`, `versions.publish`, `deployments.read|manage`, `environments.manage`, `evaluations.record`, `promotions.*`, `audit.read`, `invites.manage`)
and B's (`models.manage`, `prompts.manage`, `skills.manage`, `mcp.manage`, `agents.manage`) do not overlap. B's `agents.manage` would grant nothing in A (no code asks for it) and must not be inserted.
Roles are the same five rows. Role seeding is `ON CONFLICT DO NOTHING` in both, so the order of files is harmless. B's UI cannot hide controls today; A's `ListPermissions` can.
Web role versus server roles (ADR 0011): B's "web role" **is** A's `accounts` role of `cmd/controlplane` (database role `robotelos_web`, `GRANT robotelos_app TO robotelos_web`, `deploy/dev/web-role.sql`
identical on both sides). No new role is needed; the services run on the same pool as the account service.

### 3.6 Gateway, session path, native path

Browser: Next.js server component -> `controlApi()` -> `ROBOTELOS_WEB_API_URL` (`:8090`) with the session cookie and `Origin` -> `web/auth` gateway -> `bufconn` -> gRPC with `sessionAuthFunc`. This is **the path A's
`platformapi` already uses** for the agent and deployment RPCs (`Extension`), so platform RPCs are reachable from the UI today without new transport code. Native: A's second listener
(`ROBOTELOS_API_GRPC_ADDR`, OIDC bearer, TLS unless loopback) serves CLI and MCP; B's native wiring (`native.go`, 5 lines) just passes more services. Console: dials the same native API with a bearer token.
So **the cookie session path and the platform API are the same path**; nothing to reconcile except registration code.

### 3.7 Other

- **ADR 0016** exists twice: A `0016-agent-rollouts-and-promotions-as-desired-state-resources.md`, `main` `0016-openbao-as-portable-secrets-backend.md` (its own text says "renumber if that changes"). Renumber the OpenBao one (to 0018).
- `main` has the faultkit/conformance work and the Models slice; merge `main` first (step 0), not last.
- `.github/workflows/ci.yml`, `flake.yml`: B only (integration list, `web-e2e` job); A did not touch them. No conflict, but the CI lists must name A's packages too.
- Existing developer databases of B cannot be migrated forward (section "Run to verify", case 3). Recreate them.

## 4. The port plan

### 4.1 Decision per resource: whose API do the pages call

Principle: **one Control API per operation**, the generated gRPC + REST of `robotelos.controlplane.v1`, used by the pages (REST through the cookie gateway), the CLI, the MCP server and the console. That is
PRD section 11 and ADR 0012 decision 2. A "UI facade" over A's API would be a second contract and is rejected.

| Resource | Service | API the pages call | Why |
|---|---|---|---|
| Models, Prompts, Skills, MCP servers and tools | **B's services**, rebuilt on A's tables and on `core` (`core.InTx`, `core.Actor`, error vocabulary, audit, outbox, permission by name) | B's own protos (`models.proto`, `prompts.proto`, `skills.proto`, `mcp_servers.proto`): same REST paths as today, so the copied pages and their data mappers do not change | A has no service for them. Keeping the contract keeps B's 100+ tests and the UI. |
| Agents (create, edit draft, versions, releases, list) | **A's `agents` service**, extended | A's `Agents` service in `platform.proto` | A is the truth; the console uses it; compile and release depend on it. |
| Environments, deployments, rollouts, promotions, audit, permissions | A's services | A's `Deployments`, `AgentRollouts`, `Promotions`, `Audit`, `Permissions` | B has nothing; the UI pages come in later slices. |
| Sealed credentials | B's `credentialseal` + `secret_ref` into the release | via models and MCP servers APIs | section 2.6 |

Extensions needed in A's `Agents` service and `platform.proto` (each one a failing test first): `UpdateAgent` (name, description, category, scope fixed at create; `expected_version`, `force`), `DuplicateAgent`
(next free `name-2`), `DeleteAgent` (hard delete only when no created version; otherwise `ArchiveAgent`/`archived_at`), `ListAgents` filters (`query`, `scope`, `category`) and the fields `category`, `scope`, `visibility`, `version_count`,
`current_version_number`, `has_draft`, `CreateAgentRequest.create_version` (so the wizard can keep "version 1 on create" while `apply Agent` keeps "draft only"), `force` on `UpdateAgentDraft`, `ErrorInfo VERSION_CONFLICT`, protovalidate rules,
binding checks (model, prompt, skills, tools of the caller's account and scope), and the team/personal pin rule. MCP tools and CLI for these RPCs follow B's generator pattern; CLI stays A's kubectl style for agents and keeps B's verbs for the four new kinds
(or moves them to `apply`/`get` kinds later: question 10).

TARGET (2026-11-26, not built): names become immutable, so `UpdateAgent` and the other updates no longer rename; see [authoring contract, section 5.5](robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md).

### 4.2 What happens to B's branches

**Do not rebase.** `feat/models` ... `feat/agents` are stacked, contain merges of `main` and the faultkit work, and every commit touches migrations that cannot apply on A. Create `feat/web-on-control-plane` from
A's tip (this branch), merge `main` once (step 0), then bring B's files per step with `git checkout origin/feat/<slice> -- <paths>` and adapt them; one commit per step, explicit paths (rule 6). The old branches stay as the reference until the port lands and are deleted after.

Salvageable **unchanged** (or with import-path edits only): `runtime/controlplane/internal/credentialseal`, `promptcontract`, `mcpclient`, `mcpmock`, `cmd/mcpmock`, `entityname`; `*patch` packages; the `.proto` files of models, prompts, skills, MCP servers (+ generated code regenerated, not copied);
the pure rule tests (`spec_test.go`, `constraints_test.go`, `patch_test.go`); `mcpapi/*` and their tests (agents file adapted); `cmd/robotelos/{model,prompt,skill,mcpserver}cmds*.go` (client struct adapted); the pgTAP test **ideas** (assertions rewritten for the ALTER-based schema); `docs/architecture/{models,prompts,skills,mcp-servers}-slice.md`,
the handoff and plan documents of line B, `PROVENANCE.md`; **all of `ui/`** from `feat/ui-*` (A has no `ui/` change); `scripts/ui-e2e.ps1`; the e2e specs (`ui/e2e/**/*.live.spec.ts`; the earlier specs, then under `an earlier e2e folder`, are among them now).
Salvageable **with rework**: `models`, `prompts`, `skills`, `mcpservers` services (replace `tenanttx` by `core.InTx`, error type by `core.Err*`, add `core.Audit` and `core.AppendOutbox`, drop their own RLS-permission dependency if question 5 says Go-only), `*api` adapters (use `platformapi.toStatus`, `actorFrom`), `apiserver` protovalidate interceptor, `web/auth` handler registration.
**Dropped:** B's `agents`, `agentapi`, `agentpatch`, `agents.proto`, `20261118110000_agents.sql`, `tenanttx`, `apiserver.Services`, all five B migrations as written, B's copies of the identity migrations, `rollout-slice.md` and `feat/rollout`.

### 4.3 Steps (small / medium / large), each starts with failing tests, each ends with the checks named

Common verification for every step touching Go or SQL: the new tests red then green; `go test ./...`; `make test-integration` on real PostgreSQL (never mocks); pgTAP for the control chain (also applied alone, also applied twice); `buf lint && buf generate` and `make generate-check`;
`make check` (coverage floors unchanged); and, from step 2 on, the live e2e project of the resource. Each step bumps `gateway.RequiredSchemaVersion` and keeps its test green.

| # | Step | Tests first | Verified against | Size | Dropped by it |
|---|---|---|---|---|---|
| 0 | **Foundation.** New branch from A's tip; merge `origin/main`; resolve Models by deleting `db/migrations/20261117110000_ai_models.sql` and keeping main's models code as the start of step 2; renumber OpenBao ADR to 0018; union the `Makefile`, `.testcoverage.yml`, `db/README.md`, architecture rules. | `go build ./...`, `make check` on the merge result; `robotelos db migrate up` on an empty database applies A's chains. | real PostgreSQL | medium (mostly mechanical, conflicts in 14 files) | B's identity files |
| 1 | **Shared edge.** Protovalidate interceptor in `apiserver.New`; `ErrorInfo VERSION_CONFLICT` and `force` in `platformapi`; generalise `mcpapi` and the CLI parity map to services added through `Extension`; one `Services` struct and one `Register`/`RegisterGateway` for the authoring services. | interceptor test (a bad request is `INVALID_ARGUMENT` for gRPC, REST and MCP); conflict test returns the current record in `ErrorInfo`; parity tests (RPC without MCP tool or command fails). | A's existing `platformapi` and `e2e` suites must stay green | small | `apiserver.Services`, `newControlGatewayWithServices` |
| 2 | **Models.** Control migration `ALTER`s `ai_models`, `ai_model_versions`, replaces the RLS policy, adds `models.manage`, relaxed delete guard, `GRANT DELETE`; service and API on `core`; credential sealing and `secret_ref`; compiler change (`ModelRef` from the new columns, `SchemaVersion` bump); MCP, CLI. | pgTAP (columns, `CHECK`s, policy denies a member without `models.manage`, cross-account version refused, immutability, delete rule, runs twice, control chain alone); B's service tests ported (28); compile test: release carries `secret_ref`, never ciphertext. | PostgreSQL, existing A `agents` tests (they create versions through `platformtest`) | medium | `models` duplicate tables |
| 3 | **Prompts** (+ output contract, personality type, personal scope). Same shape as 2; first use of scope RLS; unique indexes per scope. | pgTAP: personal prompt invisible to other members and to its versions; both names unique per scope; contract checks (B's 1102-line package and tests); concurrency test of B (lock in a statement of its own). | PostgreSQL | medium | |
| 4 | **Skills** (+ typed fields, scope). `content` stays the column of `instructions`. | pgTAP, B's 36 tests, compile test with the new fields. | PostgreSQL | medium | |
| 5 | **MCP servers and tools.** New tables, `ALTER` of `mcp_tools`/`mcp_tool_versions`, `skill_version_tools`, sealed secrets, health, call attempts (store before call, lost answer `UNKNOWN`), egress guard config. | pgTAP (30 assertions of B rewritten); B's service tests against `mcpmock`; a test that `auth_config`/ciphertext never leave the API or the audit detail. | PostgreSQL, mock MCP server | large | `skill tools floating` stays documented |
| 6 | **Agents on A.** Migration: `scope`, `owner_user_id`, `archived_at`, RLS swap on the agent tables, personal-agent deploy guards, team/personal pin rule. Service: the extensions of 4.1. `agents.proto`/`platform.proto` additions. MCP tools, CLI. `platformtest` builders take the new dependency fields. | pgTAP (personal agent invisible, cannot be deployed, team agent cannot pin personal prompt, delete rule, release still immutable); service tests: B's 22 agent rules re-cast on A's service (names, duplicate, delete refusal, bindings, `expected_version`/`force`); A's 96 deploy tests and 59 e2e unchanged. | PostgreSQL; the e2e stack of A (`platformtest/stack`) | large | B's agents service and API |
| 7 | **Environments and deployments through the pages** (read only first): Environments page on `ListEnvironments`; later a Release page on rollouts/promotions. | page tests + live e2e against `Deployments`. | the live stack | medium, later | B's `rollout-slice.md` |
| 8 | **Docs and handoff.** `db/README.md` chain table, `docs/README.md`, one status document replacing the handoff text that no longer holds, PROVENANCE, ADR for "authoring tables in the control chain, services on `core`". | link and `make docs` check | | small | |

### 4.4 UI order and the earlier tests

Steps 2 to 6 each have a UI half done right after the Go half passes: **Models, Prompts, Skills, MCP servers, Agents**, one branch/PR each. For the first four the REST contract does not change, so the pages and their data mappers come from `feat/ui-models`,
`feat/ui-prompts`, `feat/ui-skills`, `feat/ui-mcp-servers` unchanged (`git checkout origin/feat/ui-x -- ui scripts/ui-e2e.ps1`), and the work is to run them against A's stack: `scripts/ui-e2e.ps1` must apply the **instance** chains
(engine + control: the default of `robotelos db migrate up`), start the control plane with `ROBOTELOS_WEB_CREDENTIAL_KEY_FILE` and `ROBOTELOS_MCP_EGRESS_ALLOW`, and keep Keycloak and the mock MCP server. The Agents pages are new work against A's REST
(`PUT .../agents/{id}/draft`, `POST .../agents/{id}/versions`, list/get/delete/duplicate as extended), with a mapper in `agents/_lib` and `use-workspace-capabilities` fed by `ListPermissions` (this closes B's "hide what a role may not do").
The `earlier version` Playwright project keeps running the earlier specs unchanged against the real stack (dependency on `live`); a spec that cannot pass because A's model differs is listed in `PROVENANCE.md` and skipped by name, never edited:
`environments.spec.ts` (expects the four environment names of the earlier specs, A has `dev/stg/prod`; **[unverified]**, read from `agents-slice.md`, not from the spec), and `agents-crud.spec.ts` only if `CreateAgent` does not create version 1 (hence `create_version`). The Next.js shell build and `pnpm test`/`tsc` are as before.

### 4.5 What stays untouched

The fleet, operator, reconciler, rollout, data-database code and the console. Their tests are the regression net for steps 2 to 6; none is edited except `platformtest` builders.

## 5. Risks and what could not be decided from the sources

1. **Credentials to the engine** (finding 7): no source says how a data-database engine resolves `secret://models/...`. Until it does, B's sealed columns are only a control-side store. Needs the engine/Broker owner.
2. **Personal scope against fleets and releases** (2.7): the interaction of personal agents with deploy, promotion and the reconciler is designed here, not tested anywhere. Highest technical risk of step 6.
3. **RLS policy swap on A's 15 tables** can break A's tests that read as `robotelos_app` without a user id (A's policies never needed `robotelos.user_id`; B's personal-scope policies do). Every A service path must set `robotelos.user_id` (`core.InTx` does). `platformtest` fixtures run as admin and are not affected. [unverified: other readers of these tables as `robotelos_app`, e.g. `selector`].
4. **Release schema bump**: the compiler's inputs change (output contract, skill fields, tools); `releases.SchemaVersion` and any pointer/digest tests (`releases/fuzz_test.go`, data-database admission) must be revisited. [unverified how readers in `releasestore` treat an unknown schema version beyond "refuse"].
5. **Hard delete versus tombstones** changes PRD/ADR text (section 2.4); the guard relaxation must be proven by pgTAP that a pinned or released version still cannot be deleted.
6. **Size of the permission surface**: five new names plus A's thirteen; a `role_permissions` matrix for `reporter`/`operator` on the new resources is not specified anywhere (B gives them none).
7. **Coverage gate**: A's agents package is excluded from the unit gate like B's; the extended code adds untested-by-unit lines, covered by integration tests only. Raising the floor needs tests first; lowering is not allowed. [A's gate not run.]
8. **Windows-only e2e script**: `scripts/ui-e2e.ps1` is the only way the browser suite runs; the `web-e2e` CI job is unverified under Linux (handoff).
9. **Starter-kit-derived components** in `ui/vendor` blocked publishing the repository (handoff). Resolved after this port: the folder is deleted and its modules are replaced by independently written files, see `ui-independence.md` (which lists its limits). The console/Next.js decision of ADR 0012 still applies.
10. **MCP egress** (`mcpclient`) makes outbound calls from the web role: it needs the same SSRF guard in the control plane's network policy; the control plane servers of A have no egress concept [unverified].
11. **Counts and sizes in section 4.3 are estimates** from line counts and test counts, not from a trial port.

## 6. Design questions for the owner (by impact)

1. **Which API do the pages call?** *Recommend:* A's generated Control API for everything (B's four resource services added next to it on the same gateway; A's `Agents` extended). *Alternative:* keep B's `agents.proto` as a web-only service on top of A's tables (two APIs for one table; the console and CLI would diverge from the UI; rejected for the parity rule).
2. **Keep personal scope (prompts, skills, agents)?** *Recommend:* yes for authoring, with "a personal agent is never deployed" enforced in the database, and a later "share to team" operation. *Alternative:* drop personal scope (team only): removes the RLS swap, the owner column and risk 2/3; loses a feature (`duplicatePersonal`, personal skills).
3. **Does a new agent get version 1 on create?** *Recommend:* optional `create_version` (UI sends true, `apply` does not). *Alternative:* never (UI shows an agent with only a draft), simpler but changes `agents-crud.spec.ts` expectations [unverified].
4. **Where do model and MCP credentials live for the engine?** *Recommend:* sealed ciphertext in the control database behind a small `SecretStore` interface (B's `credentialseal` is the development implementation, ADR 0005 decision 11) and `secret://` references in releases; the fleet agent or the Broker resolves them; decide with ADR 0018 (OpenBao). *Alternative:* copy ciphertext rows into the data database by the fleet agent (one more distribution path, key must reach the engine).
5. **Who owns permissions: Go only (A) or Go and RLS (B)?** *Recommend:* Go is authoritative (one place, shown by `ListPermissions`), and keep B's RLS permission checks only on B-owned tables as defence in depth; agents tables get scope-only RLS. *Alternative:* Go only everywhere (simplest policies, loses B's pgTAP permission tests) or RLS for all A tables too (large, rewrites A's pgTAP).
6. **Hard delete or tombstone?** *Recommend:* hard delete only when nothing ever pinned or released it; otherwise `archived_at` (A and PRD direction). *Alternative:* archive only, never delete (loses the earlier delete and its `ErrInUse` tests).
7. **Is B's deployments/environments design dropped completely?** *Recommend:* yes; the Release pages use A's promotions and rollouts, the Environments page uses `ListEnvironments`; the earlier `draft` and `unknown` environments and the `deployments` approval workflow are not rebuilt. *Alternative:* none worth building; the earlier deployment e2e specs are skipped by name.
8. **Which number is the lock for models, prompts, skills?** *Recommend:* B's (the latest version number), and A's parent `version` column kept equal or unused. *Alternative:* A's record counter on the parent (a second counter, as agents already have).
9. **One database or the control/data split for the web role?** *Recommend:* all authoring tables in the **control** database/chain, used by the `accounts` role, as A already does; the data database never sees them. *Alternative:* none consistent with ADR 0013.
10. **CLI style for the four new kinds.** *Recommend:* keep B's verbs (`robotelos model ...`) for now, add `apply`/`get` kinds later. *Alternative:* convert to `apply Model`, `get models` immediately (consistent UX, rework of B's CLI tests). Later (2026-11-26, TARGET, not built): the `apply` kinds are agreed and replace the per-type `create` and `update` verbs once each kind exists (built for `Prompt` in issue #184, for `Model` in issue #188 and for `Skill` in issue #189: their `create` and `update` commands are removed, `apply -f` replaces them; for `McpServer` in issue #190 as a safe subset: `mcp-server create` is removed, `mcp-server update` and `mcp-server binding create`/`update` stay until the connection rollout of ADR 0032 exists); see [authoring contract, section 5.5](robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md).
11. **Same identity/account tables?** Already true (byte-identical). No decision needed; confirm that B's `accounts` pages and tests (`account.spec.ts`) run against A's chain unchanged (step 0).
12. **Permission names for agents.** *Recommend:* A's names; add B's `models|prompts|skills|mcp.manage`; do not add `agents.manage`. *Alternative:* collapse A's agent permissions into `agents.manage` (loses A's separation of publish and deploy).
13. **Coverage exclusions** for the four new service packages (as B's agreed): confirm the owner's earlier yes carries over, or write the missing unit tests first.

## 7. Dropped and kept

**Dropped (of B):** the agents service, adapter, patch package, `agents.proto`, `20261118110000_agents.sql`; `tenanttx`; `apiserver.Services` and the hand-written gateway registration; all five migrations as written and the three identity copies; the second set of agent REST paths;
`rollout-slice.md`, `feat/rollout`; hard-delete cascades through version rows; `agents.manage` as a permission; the stacked branch structure and every merge-of-main commit.

**Kept (of B):** the Models, Prompts, Skills and MCP server services with their rules and tests; sealed credentials; the output contract; MCP client, egress guard and mock; protovalidate and the conflict/`force` rule; personal scope (pending question 2); skill-to-tool links; health checks and test-call attempts;
MCP tools and CLI verbs with parity tests; the copied UI, its adapters, its Playwright harness, the `live` project and the earlier project, `PROVENANCE.md`; the working rules of the handoff; the design documents of the four slices (agents-slice.md is rewritten as a section of this one).

**Kept (of A):** everything not named above: the schema of the control chain, `agents`, `releases`, `deploy`, `fleets*`, `reconcile`, `platformapi`, `core`, the data chain, the console, `platform/`, the operator and fleet agent, and the CLI's `apply`/`get`.

## Decided by the owner on 2026-11-18

Answers to design questions 1, 2, 4 and 5 (the rest of section 6 is still open):

1. **One API.** The authoring API is the Control API, and the CLI, the MCP tools and the web UI all use it. It is not a second, web-only API. The control plane (A) set much that matters, but did not know the requirements of the UI, so the data model of the UI (B) is the model for MCP and CLI too: what A's tables and API lack for it is added to A's.
2. **Optimistic locking applies to every Control API** that changes a stored resource, so that users cannot overwrite each other: `expected_version` and `force`, `ABORTED` with `ErrorInfo VERSION_CONFLICT`, for A's resources as well as for the four resources of B. This reaches beyond the web slices: the in-place mutable operations of A's platform API (environments, policies, ...) need it too; step 1 starts with the list of them.
3. **Agents have team and personal scope** (question 2: yes). The personal scope is kept, so A's `account_isolation` policy must be replaced on the tables that carry a scope (the OR trap of finding 4). Still a recommendation, not a decision: a personal agent may be released but never deployed, promoted or rolled out (a database guard).
4. **Credentials are references to a secret, not sealed copies** (question 4, changed). The control database stores a `secret://` reference; the value lives in a secret store (ADR 0005, OpenBao ADR 0016, renumbered to 0018 in step 0). Rotating a secret then means changing the value in one place, not re-sealing and storing it everywhere. This replaces `credentialseal` for models and MCP servers: the write-only `secret` field of the API is written to the secret store by the service, and only the reference is stored and returned (`has_secret`). A development and e2e secret store is needed. How the engine resolves a reference stays open (risk 1).
5. **Permissions live in the database** (question 5, the alternative of the plan): row level security enforces them on the authoring tables (models, prompts, skills, MCP servers and tools, agents), with the account and the scope, per command. The Go services keep checking them first for a clear error (`core.Require`), so the two cannot disagree: the database is the authority and the Go check a mirror of it. For agents the policies map to A's permission names (insert needs `agents.create`, update `agents.update`; the permission for deleting is decided in step 6). A's other tables (deployments, promotions, fleets) keep their current rules until the owner asks for more.

## Step 2: done (Models, 2026-11-18)

Branch `feat/web-on-control-plane`. The Models slice runs on the control chain's tables and on `core`, for the web UI, the CLI and the MCP server
through one Control API. The design of the slice, its rules and the credential flow are in [models-slice.md](models-slice.md); this section is the
record of the step.

**Built, each from a failing test.**

| Layer | What | Where |
|---|---|---|
| Database | `ALTER` of `ai_models` and `ai_model_versions` to the UI's data model; `models.manage` and `models.read`; the catch-all `account_isolation` replaced by one policy per command (read: the account; insert, update, delete: the account and `models.manage`); a trigger keeps `current_version_id` and the lock number `ai_models.version`; the versions of a model go only with the model and never while an agent version pins one; `credential_links` | `db/control/migrations/20261118320000_models.sql`, `20261118330000_credential_links.sql`; pgTAP `db/control/tests/ai-models.test.sql` (65), `credential-links.test.sql` (20) |
| Service | `models` on `core.InTx`, the error vocabulary, audit and outbox; the lock by `expected_version` or `force`; a new version only when what it pins changed; the row is locked in a statement of its own and then read | `runtime/controlplane/models` (34 tests, the 28 of the web migration ported and extended) |
| Secrets | `SecretStore` (Put, Get, Has, Delete by reference, per account) and a development provider in sealed files that refuses to start unless `ROBOTELOS_ENVIRONMENT` is `development` or `test` | `runtime/controlplane/internal/secretstore` |
| Intake | write-only `PUT` and `DELETE /api/v1/accounts/{account_id}/credentials/{secret_ref}` behind the session or the bearer token and `models.manage`; the one-time link and its form | `runtime/controlplane/internal/secretintake`, hosted by the accounts server through `web/auth.Extension.RegisterRoutes` |
| API | `models.proto` (8 RPCs, protovalidate on every field, `VERSION_CONFLICT`), `platformapi/models.go`, one registration through `platformapi.Services` | `api/proto/robotelos/controlplane/v1/models.proto` |
| Release | `releases.SchemaVersion` 2: the model carries `authStrategy`, `authConfig`, `contextWindow`, `maxOutputTokens`, `capabilities` and the reference `secretRef`, never a value | `releases/compile.go`, `fleet.SupportedSchemaVersion` |
| MCP and CLI | 8 tools; `robotelos model list/show/create/update/archive/unarchive/delete/credential-link/set-credential/remove-credential` | `mcpapi/models.go`, `cmd/robotelos/modelcmds.go` |
| Parity | package `controlplane/authoring` lists the authoring services; the MCP table (`AuthoringToolForMethod`), the CLI table (`platformCommandForMethod`) and the server each have a test that fails for a service on one list and not on the others | later slices add their service to `authoring.Services()` and nothing else |

**Decisions taken in this step that the owner should confirm** are listed in [models-slice.md](models-slice.md#to-confirm).

**Not done in this step.** The pages of the UI (they read `expected_version` from the model and send it in the query of `PUT`, `POST :archive`, `:unarchive` and `DELETE`;
the REST paths are those of main's `models.proto`); the credential form is the intake's own minimal page, so no UI work is needed for it; the engine
resolving a `secret://` reference (risk 1 above is unchanged).

## Step 3: done (Prompts, 2026-11-18)

Branch `feat/web-on-control-plane`. The Prompts slice runs on the control chain's tables and on `core`, for the web UI, the CLI and the MCP server through one Control API, with the personal scope
decided in row level security. The design of the slice and its rules are in [prompts-slice.md](prompts-slice.md); this section is the record of the step.

**Built, each from a failing test** (which layers were seen red is in the report of the step, not here).

| Layer | What | Where |
|---|---|---|
| Database | `ALTER` of `prompts` and `prompt_versions` to the UI's data model (type, scope and owner, the output contract); `prompts.manage` and `prompts.read`; a name unique per scope; the catch-all `account_isolation` replaced by one policy per command with the personal scope; a trigger keeps `current_version_id` and the lock number `prompts.version`; the versions of a prompt go only with the prompt and never while an agent version pins one | `db/control/migrations/20261118340000_prompts.sql`; pgTAP `db/control/tests/prompts.test.sql` (87) |
| Service | `prompts` on `core.InTx`, audit and outbox; the lock by `expected_version` or `force` on update and delete; a new version only when what a version holds changed (a rename, a description, a type, feature flags or a scope is saved without one, as for models); the row is locked in a statement of its own and then read | `runtime/controlplane/internal/prompts` (42 tests; the old line's 29 ported and extended) |
| Contract | the output contract check, ported unchanged; the duplicate-name helper; the patch that merges a partial update onto the stored prompt | `runtime/controlplane/internal/promptcontract` (21), `runtime/controlplane/internal/entityname` (2), `runtime/internal/controlplane/promptpatch` (8) |
| API | `prompts.proto` (7 RPCs, protovalidate on every field, `VERSION_CONFLICT`, the contract's nodes in `BadRequest`), `platformapi/prompts.go`, one registration through `platformapi.Services` | `api/proto/robotelos/controlplane/v1/prompts.proto` |
| MCP and CLI | 7 tools; `robotelos prompt list/show/versions/create/update/duplicate/delete` | `mcpapi/prompts.go`, `cmd/robotelos/promptcmds.go` |
| Parity | `authoring.Services()` lists `Prompts`; the MCP table, the CLI table and the server tests passed without a change of their own | `controlplane/authoring` |

**Decisions to confirm** are listed in [prompts-slice.md](prompts-slice.md#to-confirm).

**Not done in this step.** The pages of the UI (`DELETE` now needs `expectedVersion` in the query); the team/personal pin rule of agents (step 6); nothing else; the coverage exclusion for `prompts` was agreed by the owner and is in its own commit.

## Step 4: done (Skills, 2026-11-18)

Branch `feat/web-on-control-plane`. The Skills slice runs on the control chain's tables and on `core`, for the web UI, the CLI and the MCP server through one Control API, with the personal scope
decided in row level security. The design of the slice and its rules are in [skills-slice.md](skills-slice.md); this section is the record of the step.

| Layer | What | Where |
|---|---|---|
| Database | `ALTER` of `skills` and `skill_versions` to the UI's data model (scope and owner; modality, channels, examples, features; the instructions stay the `content` column); `skills.manage` and `skills.read`; a name unique per scope; the catch-all `account_isolation` replaced by one policy per command with the personal scope; a trigger keeps `current_version_id` and the lock number `skills.version`; the versions of a skill go only with it and never while an agent version pins them | `db/control/migrations/20261118350000_skills.sql`, `db/control/tests/skills.test.sql` (83) |
| Service | `skills` on `core.InTx`, audit and outbox; the lock by `expected_version` or `force` on update and delete; a new version only when what a version holds changed (a rename is none); the row is locked in a statement of its own and then read | `runtime/controlplane/internal/skills` (the old line's tests ported and extended) |
| API | `skills.proto` (7 RPCs, protovalidate on every field, `VERSION_CONFLICT`), `platformapi/skills.go`, one registration through `platformapi.Services`; the patch that merges a partial update onto the stored skill | `api/proto/robotelos/controlplane/v1/skills.proto`, `controlplane/skillpatch` |
| MCP and CLI | 7 tools; `robotelos skill list/show/versions/create/update/duplicate/delete` | `mcpapi/skills.go`, `cmd/robotelos/skillcmds.go` |
| Parity | `authoring.Services()` lists `Skills`; the MCP table, the CLI table and the server tests demand a tool and a command per RPC | `controlplane/authoring` |

**Not done in this step.** The tool selection of a skill version (`skill_version_tools`, `tool_ids`): it belongs to step 5 with the MCP server tables it points at (see [skills-slice.md](skills-slice.md#the-tools-a-skill-version-may-use));
the pages of the UI (`DELETE` now needs `expectedVersion` in the query); the team/personal pin rule of agents (step 6); carrying the new skill fields into the release; a coverage exclusion for `skills` (not added: needs the owner's yes).


## Step 5: done (MCP servers, bindings and tools, the tools of a skill, release schema 3, 2026-11-19)

Branch `feat/web-on-control-plane`. The MCP servers and their tools run on the control chain's tables and on `core`, for the web UI, the CLI and the MCP server through one Control API; the first slice that
calls out (through the client with its egress guard), with credentials as references written at the intake. The first build (2026-11-18) was **reworked on 2026-11-19 before anything was pushed**, after the owner
decided the model below. The design and its rules are in [mcp-servers-slice.md](mcp-servers-slice.md); this section is the record of the step.

| Layer | What | Where |
|---|---|---|
| Database | A server version is the **contract and the catalog** (`mcp_server_versions`, `mcp_server_version_tools`), with no address and no credential. A **binding** per server and environment holds the address and the **reference** of the credential in immutable versions (`mcp_server_bindings`, `mcp_server_binding_versions`). `mcp_tools` and `mcp_tool_versions` altered; health checks per binding; test calls stored before they run and finished once, with the server version and the binding version; `skill_version_tools`. One policy per command, `mcp.manage` and `mcp.read` in the database. The migration was rewritten in place (unpushed) | `db/control/migrations/20261118360000_mcp_servers.sql`, `db/control/tests/mcp-servers.test.sql` (151) |
| Client | The MCP client with its egress guard and the mock MCP server, ported unchanged | `runtime/controlplane/mcpclient`, `runtime/internal/mcpmock` |
| Service | `mcpservers` on `core.InTx`, audit and outbox; the lock on update, archive, unarchive and delete of a server and on update and delete of a binding; a server version only for a change of the contract or of the catalog; sync, health and test calls through a binding | `runtime/controlplane/internal/mcpservers` |
| Credential | The kind of the intake for `secret://mcp-bindings/<binding id>`; never a value through the API, the MCP tools or the CLI flags | `mcpservers.CredentialKind`, `secretintake` |
| API | `mcp_servers.proto` (18 RPCs, protovalidate, `VERSION_CONFLICT`), the errors of the client mapped to codes | `api/proto/robotelos/controlplane/v1/mcp_servers.proto`, `platformapi/mcpservers.go` |
| MCP and CLI | 18 tools, none takes a credential value; `robotelos mcp-server ...`, `robotelos mcp-server binding ...`, `robotelos mcp-tool ...` | `mcpapi/mcpservers.go`, `cmd/robotelos/mcpservercmds.go`, `mcpbindingcmds.go` |
| Skills | `tool_ids` on the spec, the skill and its versions; the set is part of a version; a tool must be in the current catalog of a server that is not archived | `skills`, `skillpatch`, `skills.proto` fields 9, 16, 12 |
| Release | Schema 3: prompt type, arguments, messages and output contract; skill modality, channels, examples, features and allowed tools; the **contract** of the MCP server of every tool, **without an address and a credential reference**. The fleet supports 3 and reads 1 and 2 | `controlplane/releases`, `fleet` |
| Parity | `authoring.Services()` lists `McpServers`; the MCP table, the CLI table and the server tests demand a tool and a command per RPC | `controlplane/authoring` |

**Not done in this step.** The pages of the UI; the data plane does not read the new fields of a release; the pin of a binding version by a deployment and the pin of a server version by an agent version
(step 6); a job that turns an old `PENDING` call into `UNKNOWN`; the per-environment credential of the models (a follow-up step).

**Step 6 gets** (decided 2026-11-19): an agent version pins **one server version per server and the names of the tools it uses from that catalog** (instead of tool versions); a **deployment pins the binding
version** of its server in its environment, so a new address is rolled out through the promotion policy, the canary and the rollback like a change of an agent; a bulk command "roll out again every agent that
uses server X in environment E"; the team/personal pin rule of agents. **Follow-up:** the models get the same per-environment credential binding.

## Step 6a: done (Agents, authoring, 2026-11-19)

Authoring of agents on the control plane's own `Agents` service, one API for the pages, the CLI and MCP; see [agents-slice.md](agents-slice.md). Control migration `20261118370000_agents.sql` (scope and owner, the pins on MCP servers
as `agent_version_servers` and `agent_version_tools`, per-command row level security with `agents.delete` new for owners and maintainers, the delete exception for a published version and its release, the pin scope guard), pgTAP `agents.test.sql` (93).
`UpdateAgent` (name, description, category: no version, no move of the lock number), `DuplicateAgent` (the draft, under the next free name, team or personal), `DeleteAgent` (locked, refused by deployments, rollouts, promotions and sub-agent links);
`expected_version` from 1 on or `force` on update and delete, in the parity table of the locking tests; `AgentSpec.mcp_servers` replaces `tool_version_ids`; the release reads the pinned server versions. MCP tools and CLI commands for every RPC of the service
(the parity tests accept the kubectl style ways `apply Agent` and `get agent`). A personal agent is not deployed (a guard in `deploy`).

TARGET (2026-11-26, not built): `UpdateAgent` refuses a changed name (names become immutable); see [authoring contract, section 5.5](robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md).

**Not done in 6a.** The deployment half (6b): the deployment pins the binding version of each server and environment, and the command that rolls out again every agent using a server; the pages of the UI; the agents' own credentials do not exist (their servers' credentials are set through the intake).

## Decided by the owner on 2026-11-19

1. **The coverage gate counts the integration tests.** `make coverage` runs `-tags=integration`; the exclusions that
   existed only because the gate could not see the PostgreSQL tests are gone (see `control-plane-test-coverage.md`).
2. **One lock for every resource changed in place.** `expected_version` is a number from 1 on (protovalidate:
   `INVALID_ARGUMENT` for 0 or less, also with `force`; missing without `force` is the same). A stale version is
   `ABORTED` with `ErrorInfo VERSION_CONFLICT`; `force` stores on top. The rule is in `core.VersionCheck`, used by
   models, prompts, skills, MCP servers and the environments, and the services refuse a version below 1 on their own, too.
   One table (`platformapi/locking_parity_integration_test.go`, `lockedRequests`) runs every operation through the REST
   gateway; a request message with an `expected_version` that is not in it fails a unit test.
   The draft of an agent (`expected_revision`, A's design) is not a version: a new draft is at revision 0, so 0 is a
   value there, and it keeps its rule. Step 6 gives the agent itself an `expected_version` from 1 on, in the same table.
   The environment message of a stale change now reads "the environment stg is at version 3, not 2: reload it and apply again".

3. **MCP servers: a server version is the contract and the catalog, the address and the credential are a binding per environment** (see the step 5 section and [mcp-servers-slice.md](mcp-servers-slice.md)).
   A change of an address is a new binding version and reaches an environment through the rollout of the agents, not at once; the release carries no address and no credential reference.
4. **MCP servers: the first binding is required, and a binding can be the default for all environments.** A server is created with its first binding (an environment or `all`). The default binding applies to
   every environment without a binding of its own and has one credential for all of them; one rule (`robotelos_mcp_resolve_binding`) resolves the binding of an environment: its own, else the default, else none
   (`FAILED_PRECONDITION` naming the environment). A binding delete stays a hard delete; step 6 adds the guard against deployment pins. See [mcp-servers-slice.md](mcp-servers-slice.md).

5. **There is one web app, `ui/`; `apps/web` goes.** The Vite app `apps/web` is deleted once nothing in `ui/` imports it.
   Today `ui/app/legacy-routes.tsx` imports five of its components from `apps/web/src/components`, and CI installs
   `apps/web` for the React those components need. They are replaced, in this order, by pages of `ui/`:
   `ProjectAgents` by the Agents pages (UI half of step 6); `ProjectMembers` and `InviteAcceptance` by the accounts step
   (members, invitations, settings; the Go tests of `accounts/invitations.go` come first, and the existing Playwright
   tests `invitations`, `team-accounts` and `account` are copied with the pages); `AuthLanding` by a sign-in page on the
   OIDC login of the control plane; `AuthenticatedConversation` by the conversation and chat pages (its reach, only the
   playground or the whole agent conversation, is to be settled with the owner before it starts). `apps/web` is deleted in
   the pull request that replaces the last of them, together with `legacy-routes.tsx`, the CI install step, its
   `REUSE.toml` and `.gitignore` entries and the links in the living documents (historical ADRs are not rewritten).
   Comments in `ui/` that point at `apps/web/supabase/seed.sql` are stale and are cleaned up on the way.

6. **Lists page and order by one convention, and every body is `body: "*"`** (Google AIP-158 and AIP-132, package
   `core/page`). The rules are in [multi-surface-operations.md](multi-surface-operations.md): `page_size` 0 is 50 and more
   than 100 is 100, an opaque position token that is bound to the request and expires after three days, `next_page_token`
   empty only at the end, `total_size`, and an `order_by` over a fixed set of fields per list. They replace the `page`,
   `page_count` and `total` of the prompts and skills lists and A's page-size rule of the agents list (a size outside 1 to
   200 was the default of 50: it is now coerced to 100). Models and MCP servers had no paging and now have it, with a
   `query`.

   **UI contract changes** (what the pages must do; the UI halves adapt them):
   - A list response has `nextPageToken` and `totalSize`; `page`, `pageCount` and `total` are gone. A table loads a page at
     a time with `pageSize` and `pageToken`; "next" sends the token, and the table keeps the tokens it has seen for
     "previous". It shows `totalSize`.
   - A column header sets `orderBy` (`name`, `name desc`, `updated_at desc`): the fields of each list are in the
     convention. The search box sets `query`; the scope, category and type filters set `scope`, `category` and
     `promptType`. A change of the filters or the order starts again without a token.
   - A create or an update sends `{"spec": {...}}` (and `expectedVersion` or `force` for an update) in the body, for models,
     prompts, skills and MCP servers, and `{"policy": {...}}` for the promotion policy: there is no flat spec any more.
   - A list that is not paged yet in the UI (the models and the MCP servers pages loaded everything) must page.
