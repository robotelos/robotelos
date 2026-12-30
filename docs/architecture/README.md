# Architecture documentation: glossary, status convention and rules

> Status: IMPLEMENTED | 2026-11-25 | Verified: every "as built" entry of the glossary was read in the code at the path it names on 2026-11-25; entries marked TARGET or "see ADR" are decisions, not code.

This file defines the words, the status banner and the rules that every document under `docs/` follows.
The list of all documents and the authority for each concept is [../README.md](../README.md); it is not repeated here.
The entry point for work on the agent platform is [robotelos-agent/README.md](robotelos-agent/README.md).

## 1. Current work

Strategic carrier communications extension (proposed, not a prerequisite for the current IMS epic): [carrier multimedia communication strategy](carrier-multimedia-communication-strategy.md). Existing native IMS and principal-aware concierge decisions remain in force.

| Line of work | Start at |
|---|---|
| Agent platform: the strategies `goal_task` and `react`, capabilities, planning, measurement | [robotelos-agent/README.md](robotelos-agent/README.md) |
| Principal-aware shared concierge definitions | [principal-aware-concierge-plan.md](principal-aware-concierge-plan.md) |
| Web UI status and open tasks | [web-ui-status.md](web-ui-status.md) |
| Conversation protocol backlog | [protocol-slices.md](protocol-slices.md) |
| GitHub-authoritative issue plans and resumable agent workflows | [issue-plan-state.md](issue-plan-state.md) |
| Repository-local coding-agent skill installation and recovery | [agent-skill-installation.md](agent-skill-installation.md) |
| GitHub backlog traceability and templates | [github-backlog-traceability.md](github-backlog-traceability.md) |
| Releases, snapshots, published images and charts, local installation | [release-and-publishing-plan.md](release-and-publishing-plan.md) |

## 2. Glossary

"As built" was read in the code on 2026-11-25. "Target" is a decision that is not, or not fully, built.
Where two words were used for one thing, the first column is the word to use.

### 2.1 Product identities

The product invariant ([../PRD.md](../PRD.md) section 3.1) names Goal, Task, AgentExecution, Operation, Effect, Conversation and the
customer-visible result as distinct identities. Which table holds which identity, and whether Task and Effect get tables of their own,
is decided in ADR 0026 (Persistence of Task and Effect, [../adr/](../adr/)). **See ADR 0026 for the mapping**; the rows below state only what exists today.

| Term | Meaning | As built (verified) |
|---|---|---|
| **Conversation** | The durable exchange between people and agents: an ordered journal of events with members. It outlives any single piece of work. | Tables `robotelos_conversations`, `robotelos_conversation_events`; packages `protocol/` and `runtime/dataplane/conversations`. |
| **Goal** | What a person wants achieved, accepted by the platform. A conversation can hold several goals ([robotelos-agent/DESIGN-MULTI-GOAL.md](robotelos-agent/DESIGN-MULTI-GOAL.md)). | Table `robotelos_goals`; package `runtime/dataplane/internal/goals`. |
| **Task** | One unit of work inside a goal: the use of one capability with its input ([robotelos-agent/DESIGN-TASK-CONTRACT.md](robotelos-agent/DESIGN-TASK-CONTRACT.md)). | A step of a plan (`runtime/dataplane/planning/taskplanner`). There is no task table; `runtime/internal/tasks` held only `doc.go` (removed 2026-11-27). Persistence: see ADR 0026. |
| **AgentExecution** | The PRD's word for one execution of an agent on behalf of a goal, with attempts and fencing. | No table or Go type has this name. The engine's unit is the **Run** (below). `robotelos_executions` (written by `runtime/internal/persistence/postgres` for the role `dispatch`) belongs to the earlier scaffold and is not the engine's record. Mapping: see ADR 0026. |
| **Run** | One execution of the engine for one goal. | Table `robotelos_engine_runs`; package `runtime/dataplane/engine`. |
| **Operation** | One recorded step of a run in the Operation ledger: intent is written before anything external happens, the result after (ADR 0002, decision 3). | Table `robotelos_engine_operations`, with `robotelos_engine_waits` and `robotelos_engine_commands`. |
| **Effect** | A change outside the platform caused by a capability or tool call. Its outcome is `APPLIED`, `NOT_APPLIED` or `UNKNOWN`; an ambiguous outcome is `UNKNOWN`, never guessed. | The outcome is recorded with the Operation (`OutcomeStatus` in `runtime/dataplane/engine/types.go`). There is no effect table; `runtime/internal/effects` held only `doc.go` (removed 2026-11-27). Persistence: see ADR 0026. |

### 2.2 What an agent is made of

| Term | Meaning | As built (verified) |
|---|---|---|
| **Strategy** | How a run decides its next step. A scalar value of the agent spec and the release: `goal_task` or `react`. The two are separate and stay comparable on the same tasks (ADR 0020). | The Control API and the release compiler accept both values (`runtime/controlplane/agents/agents.go`, `releases/compile.go`). Only `goal_task` runs: the fleet agent refuses any other strategy as "not wired for execution" (`fleet/agent.go`). |
| **Capability** | A semantic unit of work with a typed contract (inputs, outputs, effect class) that the Task Planner of `goal_task` selects and the engine runs through an Execution Provider. Capabilities belong to `goal_task` only; `react` never sees them. | Go literals in `runtime/dataplane/capabilities` (`registry.go` and the sub-packages). Target: a control-plane resource and a list of capability ids in the release (ADR 0019). |
| **Skill** | Versioned instruction text that may narrow the tools of a run. It is not code and not a capability. | Control-plane resources `skills`, `skill_versions`, `skill_version_tools`; service `Skills` (`api/proto/robotelos/controlplane/v1/skills.proto`); [skills-slice.md](skills-slice.md). |
| **Tool** | A function of an MCP server that a model can call. MCP servers are control-plane resources. In `react` the model calls tools directly; in `goal_task` a capability may be implemented by a tool through that path's own binding. | Resources `mcp_servers`, `mcp_tools` and their versions; service `McpServers`; client `runtime/internal/mcpclient`; [mcp-servers-slice.md](mcp-servers-slice.md). Calling tools inside a run is not built (see [robotelos-agent/README.md](robotelos-agent/README.md)). |
| **Release** | The immutable, compiled form of one agent version, addressed by digest, that the data plane serves. It pins the strategy and every resolved resource. | `releases.SchemaVersion = 4` (`runtime/controlplane/releases/compile.go`); package `releasestore`; ADR 0013. |
| **AgentRelease** | A numbered, immutable release of an agent: one message with id, number, status, digest, publish time and, on a single get, the compiled artifact. Not the same as **Release** above, the compiled artifact alone. | CURRENT in the API, CLI and MCP (MA-DECL-33); the web UI `ui/` follows. Database tables, audit actions, event names and permission scopes keep the word `version`. |
| **Rollout** | The desired state "this agent runs this version in this environment", including a candidate next to the stable release. | Service `AgentRollouts` (`api/proto/robotelos/controlplane/v1/platform.proto`); ADR 0018; [canary-and-blue-green-plan.md](canary-and-blue-green-plan.md). |

### 2.3 What runs an agent

| Term | Meaning | As built (verified) |
|---|---|---|
| **Engine** | The platform component that owns progression: it claims a run, records Operations, enforces fencing, authorization, approvals and waits (ADR 0002). Pictures of the owner drawn before 2026-11-25 call this box "Agent Harness"; that name is retired (ADR 0022). | Package `runtime/dataplane/engine`; role `engine` of the data plane program (`runtime/dataplane/roles.go`). |
| **Harness** (the `harness/` runner) | The repository's sandboxed runner for one bounded step of agent code. It holds no authoritative state. This is the only thing "Harness" names in new text. | Directory `harness/`; contract `api/proto/robotelos/harness/v1/harness.proto` with `Start` and `Inspect` only. The bidirectional stream of ADR 0002 is not built. Rule (not a code check): the Goal Manager, the Task Planner and the Behavior Tree are Runtime code and never run in a sandbox ([engine-and-harness.md](engine-and-harness.md), section 2). |
| **"Agent Harness"** (retired name) | The owner's earlier name for the box that is now called **Engine**. Do not use it; when an older document says "Agent Harness", read "Engine". | Not a package. |
| **Harness message set** | The four messages `Model`, `Invoke`, `Emit`, `Yield` of ADR 0002, spoken by the in-process step executor (ADR 0021). It is a message set, not the `harness/` runner. | Target. Not built. |
| **Execution Provider** | The seam through which the engine runs a capability or tool call and later looks up its outcome. | Interface `engine.Provider` with `Invoke` and `Lookup` (`runtime/dataplane/engine/types.go`). ADR 0022 fixes this as one of two abstractions; no third is added. |
| **Sandbox Provider** | The seam that gives a run an isolated place to execute code (ensure, resume, suspend, inspect, endpoint). | Interface `hosts.ExecutionHost` (`runtime/dataplane/internal/execution/hosts/contracts.go`), with the Agent Substrate adapter in `hosts/substrate`. ADR 0022. |
| **Control plane / data plane** | Two programs (ADR 0011). The control plane holds definitions, versions, releases and rollouts; the data plane serves conversations and runs agents from compiled releases, with its own database (ADR 0013). | `cmd/robotelos-control-plane`, `cmd/robotelos-data-plane` (roles `gateway`, `engine`, `dispatch`); migration chains `db/control`, `db/data`, `db/migrations`. |

### 2.3a Who acts

A token names a **subject**. The gateway checks the token and makes a **principal** of it. From there on the data plane knows the principal only:
runs, goals, allowances, things and personal connections belong to one. The claim and the principal are not the same: the claim is what an issuer
wrote, the principal is what Robotelos relies on. Its id has a prefix, it belongs to one account, and it carries the path it came by.

| Term | Meaning | As built (verified 2026-12-30) |
|---|---|---|
| **Account** | The tenant: a company or a personal workspace. All data is separated by it. | `account_id` on every tenant row, with row level security; claim `account` of the token. |
| **Subject** | The claim `sub` of an OAuth 2 or OpenID Connect token, before it is a principal. No name for the identity after the check. | `oidcverify.Identity.Subject`, the claim structs of the token packages. |
| **User** | A person who is registered in the control plane, found by the issuer and the subject of their sign-in. A user may belong to several accounts; the membership holds the role. | `apiidentity.Principal.UserID` is the verified caller of the Control API, `core.Actor` that caller in one account. |
| **Principal** | The verified identity in one account of the data plane, a human or a service. Today it is exactly one identity; a group as a principal is planned and not built (ADR 0065 decision 2, robotelos/robotelos#1076). Its id is the token's subject with the prefix `par_`, added when it is missing. In a token of the control plane that is `par_` and the user's id, so the two ids give each other. A development token states the id itself. "Person" is prose for a human principal and no name in code. | `server.Principal` (`protocol/server/server.go`), built in `protocol/server/auth`; the form of the id in `protocol/principalid`. |
| **Path (`Via`)** | How the principal came in: `direct` with their own sign-in, `gateway:<credential>` when a gateway acts for them. Empty means unknown and never counts as direct. It says nothing about how strong the sign-in was. | `server.Principal.Via`, `protocol.Event.Via`, `owner_via` on runs. |
| **Participant** | A member of one conversation: a human, an agent, a party or the system. A human takes part under the id of their principal, an agent under one of its own that begins with `par_` too: the prefix alone proves no principal. | `protocol.ParticipantContent`. |

`internal/architecture/principal_names_test.go` fails when a text field of the data plane is named after a subject or a person, or when code builds or cuts
the prefix itself. Stored names are older than this rule and stay, because migrations are additive and the wire formats are contracts. These hold the
id of a principal: `subject` of `robotelos_agent_turns`, `Subject` in the stored request of a run, `person_id` of
`robotelos_capability_rules`, `principal_id` of allowances and notifications, `owner_id` of `robotelos_things`, `sender` of events and
receipts when a principal sent them (an agent sends under its participant id), `allowed_subject` of rollouts and serving releases, `member_id` of usage records. In `usage_member_budgets`, `member_id` is the id of a user. The column `subject` of
`robotelos_engine_commands` does not: it is the question or approval that the command is about.

### 2.4 Words with more than one meaning

| Word | Meanings, and which one to write |
|---|---|
| **owner** | (a) The owner of work: environment, agent and principal a run, goal or standing goal belongs to (`goals.Owner`, columns `owner_environment`, `owner_agent`, `owner_principal`; `owner_via` is the path that principal came by). (b) The engine process that holds a run (`robotelos_engine_runs.owner`): write "lease holder". (c) A role in a conversation, and the member who added an agent (`ParticipantContent.Role`, `.Owner`). (d) The user a personal resource belongs to in the control plane (`owner_user_id`). Say which one. |
| **subject** | The claim `sub` of a token (section 2.3a). In `capabilities/research` it is what a person wants to know about, and the meter calls an account its subject. For a verified identity write "principal". |
| **connection** | (a) Where the MCP server of a release is and how it is spoken to, the same for everyone who uses the agent (`runtime/dataplane/mcpconn`): write "MCP connection". (b) One principal's access to an outside service (`runtime/dataplane/personalconn`, ADR 0060): write "personal connection". It does not depend on MCP. |
| **catalog** | (a) The capability catalog: the set of capabilities a `goal_task` release may use. (b) `evalkit/internal/catalog`: the manifest of the acceptance scenarios S1 to S50. Write "capability catalog" or "scenario catalog". |
| **SDK** | (a) The protocol SDKs (client, server, test, conformance): [sdk-strategy.md](sdk-strategy.md). (b) The agent authoring contract (AgentSpec, manifest, CLI): [robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md](robotelos-agent/ROBOTELOS-AGENT-SDK-DESIGN.md). (c) The directory `agent-sdk/`: not a supported surface (`execution-sdk/` was removed 2026-11-27); see [../README.md](../README.md), "Legacy scaffolding". |
| **MCP** and **RoboCoP** | MCP is the Model Context Protocol. It appears in three roles: Robotelos as an MCP server ([mcp-clients.md](mcp-clients.md)), MCP servers as resources ([mcp-servers-slice.md](mcp-servers-slice.md)), MCP tools at run time (`react`). RoboCoP is the Robotelos Conversation Protocol ([protocol-v1-proposal.md](protocol-v1-proposal.md)); newer text also says "Robotelos Conversation API". |
| **PRD** | [../PRD.md](../PRD.md) is the product PRD (it ends at section 12). [hybrid-control-plane-prd.md](hybrid-control-plane-prd.md) is the control plane PRD; ADR 0014 and ADR 0017 mean this one when they cite "PRD section 13" or "section 18". [robotelos-agent/ROBOTELOS-AGENT-PRD.md](robotelos-agent/ROBOTELOS-AGENT-PRD.md) is the agent platform PRD. Always name the file. |
| **engine role** | Since 2026-11-17 the role `engine` of the data plane program runs the ADR 0002 engine. Before that the word named the dispatch outbox worker, which is now the role `dispatch`. |
| **Execution** | Older documents use Execution, AgentRun and run for the same thing. Write **Run** for the engine's record and **AgentExecution** only when quoting the PRD. |

## 3. Status convention

Every document under `docs/` carries exactly one status banner as the first line under its title:

```
> Status: <CLASS> | <date of the banner, YYYY-MM-DD> | <one line: what was verified, against what>
```

The line starts with `> Status: ` and one of the classes below, so that a search for `^> Status: ` lists every banner.
The date and the verification note follow on the same line; a long note may continue in quote lines directly below.

| Class | Meaning | What a coding agent does with it |
|---|---|---|
| `IMPLEMENTED` | The document describes what the code does. The banner names a proof that can be read or rerun (a package, a test, a ledger row). | Rely on it; when the code disagrees, the code is right and the document is corrected in the same change. |
| `TARGET` | A decided direction (accepted by the owner or by an Accepted ADR). It may be built in part; the banner says `Built: none` or which part. | Implement towards it. Do not propose the options it rejects. |
| `PROPOSED` | Written, not agreed. | Not a constraint. Do not implement from it without the owner's agreement. |
| `PLAN` | An agreed sequence of work or a task list for a target. The banner says how far it is executed. | Take tasks from it in its order. It is not evidence that anything exists. |
| `HISTORICAL (superseded by <path>)` | Replaced by the named document. Kept for the reasoning. | Read the successor. Do not implement from it. |
| `HISTORICAL (record)` | A dated record with no successor: learnings, studies, measurements, executed plans, session notes. | Background only. Its statements about the code were true on its date at best. |

Rules:

1. One banner per document. A document that is built in part is `TARGET` with the built part named; the detail stays in its status section.
2. Never write `IMPLEMENTED` on a claim that was not checked. When unsure, the class is `PROPOSED` or `HISTORICAL`, with the reason in the banner.
3. The banner changes in the same change that makes it untrue. The date is the date of the last check, not the date the document was written.
4. An older status sentence inside a document that the banner overrules is kept and marked "Status when written"; it is history, not status.
5. **ADRs** keep their own header and vocabulary: `- **Status:** Proposed | Accepted | Superseded by ADR NNNN`, and directly under it `- **Implemented:** yes | partly | no`, with the date and what was verified. `Status` says whether the decision holds; `Implemented` says whether the code follows it. An ADR has no `> Status:` line.
6. [../README.md](../README.md) repeats the class of every document. When a banner changes, the index row changes with it.

Banners were first set on 2026-11-25. For documents whose class came from the documentation audit and a targeted check, not from a full reading, the banner says so.

## 4. One authority per concept

1. Each concept has one authoritative document, listed in [../README.md](../README.md), "Where each concept is decided". Other documents link to it and do not restate it.
2. The order of precedence when documents disagree: code and tests (for what exists) > Accepted ADRs (for decisions) > the `TARGET` document of the area > `PLAN` documents > everything else. `PROPOSED` and `HISTORICAL` documents never win.
3. Decisions live in `docs/adr/`. An ADR starts with the section `## In short`: the problem, the options and the decision in plain words. A new ADR also needs its entry in the architecture specification: `go run ./cmd/robotelos-arc spec decision docs/adr/<file> --write`. The site generates the page of the decision from the ADR, and `robotelos-arc lint` fails when the entry or the section is missing. A design document may explain a decision; it links to the ADR for the decision itself. [robotelos-agent/ROBOTELOS-AGENT-ADRS.md](robotelos-agent/ROBOTELOS-AGENT-ADRS.md) is an index of the older `ADR-MA-*` ids, which stay stable because code and an applied migration cite them.
4. Status of the agent platform lives in one ledger, [robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md](robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md). Measured numbers of models and the delivery path live in [measurement-design.md](measurement-design.md). Other documents cite the row id.
5. Every statement about the implementation names a path, a test or a ledger row, or it is marked as target, proposal or open question. A plan is never evidence.
6. `site/content/docs/` is the public documentation. Where it differs from `docs/`, `docs/` is right until the site is updated.
7. `docs/` is written in English.

## 5. Adding, changing and retiring a document

**Add**

1. Check [../README.md](../README.md) first: if the concept has an authority, extend that document instead of writing a new one.
2. Name: `kebab-case.md` in `docs/architecture/`; `UPPER-CASE.md` in `docs/architecture/robotelos-agent/` (the existing convention of each folder); ADRs `NNNN-title.md` with the next free number.
3. First line under the title: the banner (section 3).
4. Add one row to [../README.md](../README.md) in the table of its area, with the class.
5. No local absolute paths, no branch names as if they were permanent, no session notes. A handoff belongs in the plan or the ledger it concerns.

**Change**

1. Change the banner and the index row together with the content.
2. When a decision changes, write or amend the ADR first; then the documents that explain it.

**Retire**

1. Do not move or rename. Applied migrations and code cite documents by path, and an applied migration cannot be edited (its checksum is checked). The pinned paths are listed in [../README.md](../README.md), "Paths that must not move".
2. Set the banner to `HISTORICAL (superseded by <path>)` and move the row in the index. Keep measured numbers and recorded decisions; they are evidence.
3. Deletion is a separate step: the document is listed with its reason and its inbound references in [robotelos-agent/CLEANUP-MARKED-FOR-DELETION.md](robotelos-agent/CLEANUP-MARKED-FOR-DELETION.md) and removed only after the owner confirms.
