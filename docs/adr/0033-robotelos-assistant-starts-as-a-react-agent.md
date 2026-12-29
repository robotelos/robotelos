# ADR 0033: The Robotelos Assistant starts as a `react` agent

- **Status:** Accepted, 2026-11-27 (owner decisions A and B of that day).
- **Implemented:** no. TARGET. Only MA-ASSIST-01 (files and import test) is built. The `react` runtime it needs is not built.
- **Date:** 2026-11-27
- **Scope:** Which assistant is ported first, on which strategy, with which skills. Not who else may use it ([ADR 0034](0034-provided-agents.md)).
- **Depends on:** ADR 0020, 0024, 0029, 0030. Related: ADR 0025 (Proposed), ADR 0028.
- **Changes:** the statement that the built-in assistant follows the Goal Manager, Task Planner and Behavior Tree, in two places: [ROBOTELOS-AGENT-ADRS.md](../architecture/robotelos-agent/ROBOTELOS-AGENT-ADRS.md), the table of owner decisions of 2026-11-22 (section 3, the last row), and [ROBOTELOS-AGENT-PRD.md](../architecture/robotelos-agent/ROBOTELOS-AGENT-PRD.md), section 1 ("The built-in assistant uses it" under `goal_task`). For the first version of the assistant neither holds.
- **Evidence:** a survey of the earlier version repository and of this repository, done before this record; its facts are copied here and were not checked again for this record.

## In short

**Problem.** The earlier product had a data-defined assistant (a prompt, skills and platform tools) and a hand-coded agent service. Robotelos needed a first version of its assistant.

**Options.**

- Port the hand-coded service
- Start with `goal_task`
- Port the data-defined assistant as a `react` agent

**Decision.** The assistant starts as a `react` agent with its prompt, five skills and the platform MCP tools. A `goal_task` version follows later, and the two are compared.

## Context

The earlier version offers every workspace a data-defined assistant, "Robotelos Assistant". It is rows in `apps/web/supabase/seed.sql` of that repository: one system prompt (about 1.4 KB), skills and platform MCP tools. It uses Azure GPT-4, at most 30 steps, temperature 0.2. Read tools run freely; write tools need approval. It forwards the user's token to the MCP server. The repository also holds a hand-coded service under `apps/`, which is legacy.

This repository has built part of an assistant on `goal_task`: capabilities compiled into the engine, one authoring journey and platform reads and writes (ledger rows I14, E14, E15, E16, E17 of [ROBOTELOS-AGENT-PROGRESS.md](../architecture/robotelos-agent/ROBOTELOS-AGENT-PROGRESS.md)).

## Decision

1. **Port the data-defined "Robotelos Assistant" as a `react` agent first:** its system prompt, its skills and the platform MCP tools. The legacy hand-coded agent service is not ported.
2. **A `goal_task` version is a later iteration.** Then the two versions are compared.
3. **The first version has five skills:** `discovery`, `models-and-prompts`, `agent-builder`, `skill-studio`, `platform-ops`.
4. **Flow designer, automation and testing lab are migrated later,** because their features do not exist. *Proposal, not an owner decision (the owner has not objected):* the persona and mock-user MCP tools exist but wait with the testing lab; `discovery` may still list personas and mock users.
5. **`discovery` leaves out** test cases, automations, conversation flows, analytics and resources. *Proposal, not an owner decision (the owner has not objected):* the addition "until those exist".
6. **Until [ADR 0034](0034-provided-agents.md) is built, the assistant lives in one account.**

## What stays

- **[ADR 0020](0020-two-execution-strategies-goal-task-and-react.md) decision 3:** a `react` run uses Skills and MCP tools, never capabilities. The assistant gets no exception.
- **[ADR 0030](0030-built-in-agent-as-platform-customer-and-one-goal-authority.md):** the assistant is a platform customer. It acts with the person's authority and has no privileged path.
- **The `goal_task` assistant work already built** (ledger rows I14, E14, E15 to E17) is kept. It is the base of the later `goal_task` version.
- The comparison of the two versions follows [ADR 0028](0028-measurement-and-the-small-model-benchmark-protocol.md).

## Dependencies

None of these is met today.

| Dependency | State |
|---|---|
| The `react` runtime (row R2 of the [roadmap](../architecture/robotelos-agent/ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md)) | Not built |
| The admission gates of ADR 0020 decision 6: a gate is lifted only when the process behind it can run a `react` release end to end; the fleet agent's gate is the last, and until then a rollout of the assistant is reported `Blocked` | `react` is refused |
| Calling the platform MCP tools with the person's authority ([ADR 0029](0029-delegated-identity-for-engine-calls-to-the-control-api.md), [ADR 0025](0025-delegated-credentials-for-mcp-servers.md)) | OPEN. ADR 0029 covers the engine's calls to the Control API, not tool calls to an MCP server. ADR 0025 is Proposed; today's rule for a `forwardUserToken` server is to fail closed (`needs_live_session`) |
| Approvals in `react` ([ADR 0024](0024-react-on-the-operation-ledger.md); ReAct tasks 20 to 23) | Not built |
| Skills in `react` (ReAct tasks 26 and following) | Not built |

## Survey of the tools

What the skills of the earlier version need, counted against the MCP tools of this repository.

| Skill | Covered | Partly | Missing | First version |
|---|---|---|---|---|
| `discovery` | 9 | 2 | 8 | yes |
| `models-and-prompts` | 8 | 2 | 0 | yes |
| `agent-builder` | 8 | 4 | 3 | yes |
| `skill-studio` | 9 | 0 | 0 | yes |
| `platform-ops` | 12 | 0 | 3 | yes |
| testing lab | 9 | 0 | 10 | later |
| flow designer | 3 | 0 | 7 | later |
| automation | 0 | 0 | 10 | later |

Known gaps:

- No MCP tool lists environments. The Control API has `ListEnvironments`.
- No MCP tool deploys, rolls out or promotes. The Control API has `DeployAgentVersion`, `ApplyAgentRollout` and `RequestPromotion`. The rename of `AgentVersion` to `AgentRelease` (story MA-DECL-33) is pending. *Note (2026-11-27):* the rename is merged; `DeployAgentVersion` is `DeployAgentRelease` now, and the MCP tools are `create_agent_release` and `list_agent_releases`.
- No RPC at all creates or deletes an environment, or serves resources or analytics.
- `list-prompt-versions` works per prompt, and there is no separate tool for personalities.

## Open

Not decided by the owner.

- The model of the assistant, its step limit and its temperature. (The earlier version: Azure GPT-4, 30 steps, 0.2. ADR 0020 decision 7 sets a default of 10 and a cap of 50.)
- Which account holds the assistant.
- How a tool call carries the person's authority (see Dependencies).
- Whether missing tools of the five skills are built before the first version, or the skill text leaves them out. Decision 5 settles this only for the items it names.

No credential is copied from the earlier version.

## Consequences

- The first version of the assistant is not Goal-based. What a Goal gives a person comes with the `goal_task` version.
- The tasks are MA-ASSIST-01 to 06 in [ROBOTELOS-AGENT-TASKS.md](../architecture/robotelos-agent/ROBOTELOS-AGENT-TASKS.md).

## Verification

MA-ASSIST-01 is built (files and import test, `TestTheAssistantFilesImportFromTheCommandLine`). The others are not built.
