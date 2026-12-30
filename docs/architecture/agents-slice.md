# Agents slice (on the control plane), step 6a: authoring

> Status: IMPLEMENTED | 2026-11-25 | Verified by existence: service `Agents` (`platform.proto`), package `runtime/controlplane/agents`. The deployment half (6b) is not built, by its own text. The body was not re-checked claim by claim.

Sixth step of the web slices on the control plane ([web-slices-on-control-plane.md](web-slices-on-control-plane.md)), after [Models](models-slice.md),
[Prompts](prompts-slice.md), [Skills](skills-slice.md) and [MCP servers](mcp-servers-slice.md). It is the **authoring** half (6a): the agent record, its
draft, its pins on the other resources, its versions and releases, and the lifecycle (rename, copy, delete). The **deployment** half (6b: the deployment
pins the binding version of each server and environment; the command that rolls out again every agent that uses a server) is not built here.

There is **one agents API**: the `Agents` service of `platform.proto`, which the CLI, the MCP server and the pages all use. The old line's own
`agents.proto` and its REST paths are dropped; what the pages need beyond what the control plane had was added to the control plane's service, under the
same paths and in the same format (versions with a `number`), because the rollout pages read them.

| Before (the control plane's agents) | Now |
|---|---|
| Every agent is the team's | `scope` team or personal, with an `owner_user_id`; a personal agent is seen by its owner only, in row level security |
| `agent_version_tools`: a pinned **tool version** | `agent_version_servers`: one pinned **server version** per MCP server, and `agent_version_tools`: the **tools used, by their place in the catalog of that server version** |
| `account_isolation`: any member writes anything | One policy per command; `agents.create`, `agents.update`, `versions.publish` and the new `agents.delete` are checked in the database too |
| Create, get, list, draft, update draft, create version, list versions, get release | And `UpdateAgent` (description, category, visibility: `internal` or `public`, empty keeps it; a personal agent cannot be public), `DuplicateAgent`, `DeleteAgent`; list filters (`query`, `scope`, `category`) |
| `Agent.revision` (the record counter) | `Agent.version`, the number a change of the agent is built on, locked like every resource: `expected_version` from 1 on, or `force` |

## Data model

`agents` gains `scope` (`team`/`personal`) and `owner_user_id` (`NOT NULL` exactly for a personal agent, `ON DELETE RESTRICT`); `category` (already there) and
`description` get their limits. **The name stays unique over the whole account**, team and personal agents together: an agent's name is how a release, a
deployment and a route refer to it. The scope and the owner never change (a trigger refuses it): a shared personal agent would carry what only its owner
could see into the team's releases, and a team agent that became personal would vanish from the deployments that serve it. A copy in the other scope is the way (`DuplicateAgent`).

**Pins.** An agent version (a working draft or a published one, both rows of `agent_versions`) pins:

- one **model version**, an optional **prompt version** and **personality**, **skill versions** (as before),
- for every MCP server it uses **one server version** (`agent_version_servers(agent_version_id, server_id, server_version_id)`) and the **tools used** from the
  catalog of that version (`agent_version_tools(agent_version_id, server_version_id, tool_id)`, which names a row of `mcp_server_version_tools`, so a tool that
  the pinned version does not offer cannot be pinned), and
- sub-agent versions (unchanged).

A server version is the immutable contract and tool catalog of an MCP server. What a tool is (its schema, its description) therefore cannot move under a released
agent, and a change of the server reaches an agent only through a **new agent version** that pins the new server version, rolled out through the usual promotion.
The address and the credential of a server are a **binding per environment**, pinned by the deployment (6b), not by the agent.

**Capabilities** (ADR 0058, robotelos/robotelos#954). `AgentSpec.capabilities` (18) is optional, `goal_task` only, one entry per capability:
`{capability, server_id, tool, access: read|write, input: {ours: theirs}, output: {ours: theirs}}` (agent file: `spec.capabilities[]` with `server`; MCP tools:
`capabilities`). The server and tool are ones in `mcp_servers`; the mappings only rename fields (a list element field is `busy.start`). The contracts are in
`runtime/internal/domain/capabilitycontract` (today `calendar.busy`, whose tool takes `from` and `to`: Robotelos derives them from the planner's `on`, the start of that day and of the next, in the zone, and computes the output `day` itself, so an owner maps neither `on` nor `day`). A reading capability needs `access: read` and the pinned tool's `readOnlyHint`. Every required
input of the contract and of the tool must be mapped, to string fields that are not of the format `date`, none twice to one tool field; every output that is not optional or derived must be mapped, a list element field (`busy.start`) to a path under the list's field, and a path never crosses a list. Output fields are checked against the tool's output schema only when it states one. A release with capabilities is
**schema 5** and freezes contract version, tool version and hint; every other release stays schema 4, byte for byte. **Nothing executes them yet:** every
runtime refuses schema 5 (`fleet.SupportedSchemaVersion` is 4). The console pages do not edit them; a save keeps them.

**What a team agent pins.** Team prompts, personalities and skills only; a personal agent pins team ones and its **owner's own** personal ones. Enforced twice: in Go
(a clear message that names the item) and by a trigger on `agent_versions`, `agent_version_skills` and `agent_version_prompts` (`SECURITY DEFINER`, because another
member's personal prompt exists and must be refused all the same).

**Existing rows.** The migration carries the old tool pins over where the tool is in the catalog of the current version of its server, and pins that server version
with them; a pin for a tool without a server (the control plane allowed it) or in no catalog has no place in the new shape and is **not carried over**. The migration says
how many it dropped (`RAISE NOTICE`).

## Rules

- **A pin without a version keeps what the draft holds.** `UpdateAgentDraft` with a server pin that names no `server_version_id` keeps the version the draft pins for that
  server, or takes the **current** version of a server the draft did not use before. A draft does not move under its author because a server got a new version; naming a
  version moves it. A draft read back always names the version and the name of the server.
- **A server a pinned skill allows tools of is pinned too**, with no tool of its own, so that the skill's tools resolve against a pinned version. If that version's catalog
  lacks a tool the skill allows, the draft is refused, **naming the tool and the server version**.
- **An archived server is pinned no more** (a pin that already exists stays, a new one is refused). A tool, a server or a version of another account is refused as one that does not exist.
- **Saving what the draft holds changes nothing** (not a revision, not an audit event, not an outbox event); the resolved pins are what is compared, so the retry of a draft read back is safe.
- **The two locks.** The **draft** is locked by its **revision** (`expected_revision`, as before; a new draft is at revision 0, so 0 is a value there). The **agent** is locked by its
  **version** (`Agent.version`): it moves with every change of what the draft holds and with every version created, and **not with a change of the description, the category or the visibility**. `UpdateAgent` and `DeleteAgent` name it
  (`expected_version` from 1 on) or set `force` (`core.VersionCheck`, one row each in the parity table of the locking tests). Two members who change the description at the same moment do not conflict:
  the later one stands, as for models, prompts, skills and MCP servers. A change built on a version the draft has moved past is refused. The row is locked in a statement of its own, then read.
- **The name of an agent never changes (owner, 2026-11-26; built for agents).** It is the address of the agent in A2A, as the id is. `UpdateAgent` still takes the name, because the request is a whole, but it must be the stored one: another name is `FAILED_PRECONDITION` and nothing is written. To use another name, make a new agent. `UpdateAgent` replaces the description, the category and the visibility as a whole and, when they are what is stored, writes nothing. The CLI (`agent update`) and the MCP tool have no name option; the web page shows the name read-only.
- **TARGET (owner, 2026-11-26), not built for the rest.** The name of an agent is immutable now (above). The keeping of a held pin on an archived server still goes, and the other resources follow: a reference to an archived resource fails on every agent write. See [the authoring contract, section 5.5](robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md) and MA-DECL-21, 22 and 25.
- **Duplicate.** Copies the **working draft** (what the author sees), with its pins, under the next free name (`name-2`); the copy has a draft and **no version**. It is a **team** agent, or a **personal agent
  of the caller** when `personal` is set: that is how a personal agent is shared (a team copy of it, refused naming the pin when it pins the owner's personal items) and how a team agent becomes the caller's own.
  Copies made at the same moment take their names one after the other (an advisory lock); a name taken by a personal agent of another member, whom the caller cannot see, is retried with that name added.
- **Delete** (whoever may update an agent may delete it: `agents.update`, migration `20261119130000_agents_delete_with_update.sql`; the separate `agents.delete` of the first version of this slice is gone) removes the agent with its draft, versions and releases in one transaction. A published version and its release hold still, except for the agent being deleted
  (the service names it in `robotelos.deleting_agent`); a **rollout, a deployment or a promotion** that refers to one of the versions, or **another agent that uses one as a sub-agent**, fails on its own `RESTRICT` key and the delete is refused
  with `FAILED_PRECONDITION`. The server versions the agent pinned are not touched. (The control chain has no execution table: the engine's executions are not checked here.)
- **A personal agent is not deployed.** `deploy` refuses to serve, promote or roll out a version of a personal agent (`FAILED_PRECONDITION`, "duplicate it as a team agent first"). Not decided by the owner: see "To confirm".
- **The release** (schema 3) reads the **pinned** server versions and the tools of their catalogs, not the current ones, and carries the contract (transport, kind of authentication, forwarding) of each; it still holds **no address and no credential reference**.

## API

Names in an agent file (CLI only, issue #225): `robotelos apply -f` of an Agent resolves `spec.model`, `spec.prompt`, `spec.personality`, `spec.skills[]` and `spec.subAgents[]` before any write for that document. A string shaped like an id is an id and goes unchanged; any other string is a name resolved to the current version id (for a sub-agent: the current release id of the agent of that name). Unknown names, an ambiguous prompt, personality or skill name (use the version id; since issue #227 prompt and skill names are unique per account, so this cannot occur against a real server), an archived model and a sub-agent without a release are refused. The server API is unchanged: it still takes ids, and it checks neither `is_active` of the model nor the type of the personality.

REST paths (grpc-gateway over the same RPCs): `GET/POST /api/v1/accounts/{account}/agents`, `GET/PUT/DELETE …/agents/{agent}` (`PUT` is `UpdateAgent`; `DELETE` takes `expectedVersion` in the query), `POST …/agents/{agent}:duplicate`,
and the draft, version and release paths as before. Rules are declared on the messages (protovalidate): the name (`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`, 1 to 64, no `--`), lengths, the scope, the limits of a spec
(temperature 0 to 2, steps 1 to 50, at most 100 skills, 50 server pins, 200 tools per pin). The list pages like every list of authored resources (page size 0 is 50, more than 100 is 100, an opaque position token, `total_size`, `order_by` over name, updated_at, created_at, category and scope; see multi-surface-operations.md), and, for `UpdateAgentRequest` and `DeleteAgentRequest`, `expected_version` of 1 or more unless `force`.
`AgentSpec.tool_version_ids` (14) is reserved; `AgentSpec.mcp_servers` (16) and `McpServerPin` replace it. `Agent.revision` (5) is `Agent.version` (same number, same wire format); `Agent` gains `category`, `scope`, `owner_user_id`.

MCP tools (`AuthoringToolForMethod`, parity-tested): `list_agents`, `get_agent`, `get_agent_draft`, `create_agent`, `update_agent_draft`, `create_agent_release`, `list_agent_releases`, `get_agent_release`, `update_agent`, `duplicate_agent`, `delete_agent`.
No tool takes a credential (an agent has none; its servers' credentials are set through the binding's intake). CLI: `robotelos apply -f agent.yaml` (create or update the draft and the record) and `robotelos get agent|agents|draft|versions|version` stay the kubectl style ways in; the three
new RPCs have commands of their own, `robotelos agent update|duplicate`; an agent is deleted with `robotelos delete agent NAME`. The agent file names its servers: `spec.servers: [{server: <name or id>, version: <id, optional>, tools: [names]}]`; the CLI resolves a name to an id. The old `spec.tools` list of tool versions is refused.
The parity map of the CLI (`platformCommandForMethod`) maps `CreateAgent`/`UpdateAgentDraft` to `apply Agent`, `GetAgent` to `get agent`, `ListAgents` to `get agents`, … : one kind may serve several RPCs, and the test accepts a way that is a kind `apply` writes or `get` reads, like the test of the lifecycle services.
TARGET (2026-11-26, not built): more resources get `apply` kinds; see [authoring contract, section 5.5](robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md).

How long an agent's questions stay open (issue #1067): `runtimeBehavior.questions.maxOpenSeconds` is how long a question of the agent to the person (a missing value, or a yes to a step) stays open at most, a whole number from 60 to 2592000 (30 days). Without it the limit is 24 hours. When the matter comes earlier, the question ends with it: the capability declares that, not the agent. A draft and a release with another value, or with another key under `questions`, are refused. The goal engine role does not read releases yet (`robotelos-agent/ROBOTELOS-AGENT-CURRENT-STATE.md`, section 3), so the setting is stored and released, and takes effect with that.

How many new goals a person may start (issue #594, ADR 0065 decision 6): `runtimeBehavior.goals.admissionsPerMinute` is how many new goals one person may start with the agent within a minute, a whole number from 1 to 120. Without it the installation's rate holds (`ROBOTELOS_GATEWAY_GOAL_ADMISSIONS_PER_MINUTE`, 10 by default). There is no limit on how many goals are open. A draft and a release with another value, or with another key under `goals`, are refused. The goal agent does not read releases yet (robotelos/robotelos#1071), so the setting is stored and released, and takes effect with that.

Reading an agent back as a file (CLI only, issue #226, MA-DECL-12): `robotelos get agent NAME -o yaml` writes the current draft as an Agent file; `get agents -o yaml` writes one document per agent, separated by `---`; `-o name` prints `agent/NAME`. The spec has exactly the keys `apply -f` reads. References are the stored ids, not names (owner decision 2026-12-06): model, prompt, personality and skills as version ids, sub-agents as release ids, `servers[].server` as the server id with `version` as the pinned server version id, so applying the printed file later never moves the agent to a newer version. Because apply passes an id unchanged, a pin to a server that was archived after it was pinned stays valid and the printed file still applies as `unchanged` (a name would resolve among active servers only). Unset values (temperature, maxSteps, maxOutputTokens, strategy, interruptOn, runtimeBehavior, voiceSettings) are left out, because `sameSpec` tells an unset value from a set 0; a set 0 is written. A server a pinned skill added is printed as an explicit `servers[]` entry: applied again, that pin is part of the spec and stays even if the skill is later removed. A top-level `status` (draft revision, current release id, changed since release) is for people; apply ignores it. `get` refuses an agent with stored guardrails, naming the field, because the file has no key for them; no auth value or secret is part of the file. A stored empty `voice_settings` object (`{}`) cannot round trip, because the API reads it back as unset; the API itself never writes one.

## Database

Migration `20261118370000_agents.sql` (control chain), pgTAP `db/control/tests/agents.test.sql` (93 assertions, applied twice and alone). `agent_versions`, `agent_version_prompts/skills/servers/tools/agents` and `agent_releases` have one policy per command
(`select`, `insert`, `update` where it exists, `delete`): the row is seen as its agent is seen (a personal agent's rows are the owner's), written by whoever holds `agents.create`, `agents.update` or `versions.publish`, and a version or a release is removed only with `agents.delete`.
There is no `update` policy on links and releases. `gateway.RequiredSchemaVersion` is `20261118370000`.

## To confirm

1. **The permission for deleting**: decided on 2026-11-19, it is `agents.update` (it was a new `agents.delete` for owners and maintainers).
2. **Names over both scopes.** One name space for team and personal agents (the old line did the same). Alternative: a name per scope, which would let a personal agent shadow a team agent's name in the lists.
3. **The scope never changes.** A copy in the other scope is the way. Alternative: allow personal to team when the pins are team ones.
4. **A personal agent is not deployed** (a guard in `deploy`; recommended, not decided). Alternative: deploy it for its owner to test, which needs a rule for who may see its release.
5. **Duplicate copies the draft**, not the newest release (the old line copied the release). The draft is what the author sees; the copy has no version.
6. **A server pin without a version keeps the draft's version**, and a new server takes the current one (not "always the current").
7. **Old tool pins** that have no place in a catalog are dropped by the migration (counted in a notice).
8. **The personality** is not checked to be a prompt of the type `personality` (nothing checked it before); the check could be added.
9. **Executions** are not checked when deleting an agent: the control chain has none. Deleting is refused by deployments, rollouts, promotions and sub-agent links.
10. **UI contract.** `Agent.revision` is now `Agent.version`; `AgentSpec.tool_version_ids` is gone for `mcp_servers`; `PUT` and `DELETE` of an agent need `expectedVersion` (or `force`). The pages use the draft, version list and release calls now: see "The pages" below.

## The pages

The pages under `ui/app/workspace/[account]/agents` and `agent` speak this API and nothing else (the client is `agent/_lib/server/agent-api.ts`, one function per RPC,
each with a unit test of the request it sends; the mapping to what the pages hold is `agent/_lib/agent-wire.ts`). What follows from the API for them:

- **An agent is read with three calls**: its record (`GET agents/{id}`), its working draft (`GET agents/{id}/draft`) and its releases (`GET agents/{id}/releases`). The editor edits the
  draft. The list shows the record and asks the version list of each row for the latest number and the count (`pageSize=1`, `orderBy=number desc`, `totalSize`).
- **A save writes what was edited.** The description, the category and the visibility go to `UpdateAgent` with `expectedVersion` (`Agent.version`); everything else goes to `UpdateAgentDraft`
  with `expectedRevision` (the revision of the draft). The edit session keeps both locks. A save that edits only one of the two does not send the other, so it does not put back what
  someone else changed there. What the pages do not edit (the execution type, the strategy, the guardrails, the sub-agents) is sent back as the draft holds it. `robotelos apply -f` of an existing
  Agent likewise carries the strategy and the guardrails of the draft forward (the file has no key for them); a `state_machine` agent is sent without a strategy. A REST or gRPC caller of
  `UpdateAgentDraft` that omits the strategy still gets `goal_task`.
- **Conflict.** Before it writes, the save reads the record and the draft: if the part it is about to write has moved past what the page showed, nothing is written and the page offers
  to force the save (`force` on both calls); the locks of the API stand behind that check.
- **A change of the metadata is no unreleased change.** Only a change of the draft sets `changed_since_version`, so only then does Release > Versions offer "Create version".
- **Create version** sends the revision the page showed (`POST agents/{id}/releases`). The API answers a draft with nothing new with the latest version; the page reads the draft first
  and says "There is nothing new to release" when another member released it meanwhile, and does not announce that version as new.
- **The wizard** creates the agent (`CreateAgent`: a draft, no version) and then version 1 from that draft, so a new agent can be deployed. They are two calls: if the second fails the
  agent is there with its draft.
- **Tools.** The pages hold one selection per tool, the server and the name of the tool; a save groups them into one `McpServerPin` per server without a version, so the API keeps the
  version the draft pins and takes the current one for a new server. A pinned tool that the current catalog no longer has stays selected.
- **Versions and compare.** A version has a number, a status and the digest of its release; its content is the release artifact, which is what Evaluate > Compare reads (settings, the
  content of the prompt, the skills and the tools with their servers). The artifact names a skill by its version id only.
- **Delete** reads the agent and names its version, as `robotelos delete agent` does; **duplicate** and the personal copy open the copy, which has a draft and no version.

