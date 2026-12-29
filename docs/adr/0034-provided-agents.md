# ADR 0034: Provided agents: one account's agent offered to every account

- **Status:** Accepted as direction, 2026-11-27 (owner decision C of that day). Deferred to a later point. The design is OPEN.
- **Implemented:** no. TARGET. Nothing of it is built.
- **Date:** 2026-11-27
- **Scope:** How an agent that one account owns can be used by every account. The first case is the Robotelos Assistant ([ADR 0033](0033-robotelos-assistant-starts-as-a-react-agent.md)).
- **Depends on:** ADR 0023, 0030, 0033.

## In short

**Problem.** The earlier product offered its assistant to every workspace through a publisher account. In Robotelos an agent belongs to one account.

**Options.**

- Build provided agents now
- Accept the direction and defer it

**Decision.** Robotelos will be able to offer one account's agent to every account, but it is deferred. Until then the assistant lives in one account.

## Context

The earlier version offers its assistant to every workspace through a publisher account and a mark on the agent that only a super admin can set (`apps/web/supabase/schemas/29-y-provided-agents.sql` of that repository; from a survey, not checked again for this record). This repository has no such mechanism: an agent belongs to one account, and the data plane admits it only for that account ([ADR 0023](0023-agent-visibility-addressing-and-tenant-isolation.md)).

## Decision

1. The direction is accepted: Robotelos will be able to offer one account's agent to every account.
2. It is deferred. Until it is built, the assistant lives in one account (ADR 0033).

Nothing else is decided.

## Proposed properties

Proposals, not decisions.

- A publisher account publishes the agent and rolls it out.
- Only a platform admin can mark an agent as provided.
- Other accounts can use it and cannot change it.
- It acts with the authority of the person who is chatting (ADR 0030 decision 1).
- The conversation stays in that person's account.

## Open questions

- Who pays for the model and holds its key, and which usage limits apply.
- What another account may read of the definition, the prompts and the skills.
- The relation to the visibility of ADR 0023 (`public`, `internal`) and to ReAct task 16a.
- Rollouts and versions per account.
- The same operations on CLI, MCP tools and web UI.
- Audit.

## Consequences

- No work that depends on this starts before its design is agreed with the owner. The task is MA-ASSIST-06 in [ROBOTELOS-AGENT-TASKS.md](../architecture/robotelos-agent/ROBOTELOS-AGENT-TASKS.md).
- Account isolation is unchanged until a design is accepted.

## Verification

None: nothing is designed in detail or built.
