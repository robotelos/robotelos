# ADR 0044: An A2A task call runs in a direct conversation with the addressed agent

- **Status:** Proposed, 2026-12-05. Decision D5 of [a2a-migration-plan.md](../architecture/a2a-migration-plan.md). Needs the owner's answer.
- **Implemented:** no.
- **Date:** 2026-12-05
- **Amended by:** [ADR 0065](0065-goals-belong-to-an-owner-conversations-are-streams.md) (2026-12-29): the task id given outside becomes a handle, not the internal goal id (see also [ADR 0064](0064-every-client-sees-the-persons-goals.md)).
- **Scope:** Where the conversation of a goal comes from when the goal is created by an A2A call that names no conversation. Not the A2A state mapping and not the dependency ([ADR 0043](0043-a2a-go-as-the-a2a-protocol-library.md)).
- **Depends on:** [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md), [ADR 0023](0023-agent-visibility-addressing-and-tenant-isolation.md), [ADR 0026](0026-persistence-of-task-and-effect.md), [ADR 0004](0004-retention-erasure-and-gdpr.md) (Proposed).
- **Evidence:** read on 2026-12-05, not run: `db/migrations/20261113130000_goals_and_engine.sql` (`robotelos_goals.conversation_id text NOT NULL`, no foreign key; the engine's run is one to one with a goal), `db/migrations/20261113120100_conversations.sql`, `runtime/internal/goals/goal.go` (`NewGoal` refuses an empty `ConversationID`), `runtime/internal/engine/types.go` (a provider can name the conversation that caused an operation), `protocol/server/commands.go` (`create_conversation` accepts kind `direct`, with exactly one agent, or `group`).

## In short

**Problem.** An A2A call is one request with one result, while a Robotelos goal needs a conversation to ask a person and to publish its outcome.

**Options.**

- Goals without a conversation
- A new kind of conversation for tasks
- One shared system conversation per account
- An ordinary direct conversation with the addressed agent (chosen)

**Decision.** A call without a `contextId` creates a direct conversation owned by the caller, and its id is returned as the `contextId`. A later call with that id continues it. There is one goal for each A2A task, and a repeated message id is one command. The caller sees only tasks and may ignore the conversation.

## Context

A2A task calls are one request, one result. A Robotelos goal needs a conversation: the column is `NOT NULL` and the goal constructor refuses an empty one. Customer-visible results and obligations (approvals, input) are delivered as conversation events, so a goal without a conversation has nowhere to ask a person or to publish its outcome. An A2A call may carry a `contextId` (to continue earlier work) or none.

The protocol already has a conversation of exactly this shape: kind `direct` has one agent and always answers.

**A2A itself does not need a conversation.** Its unit is the Task. `contextId` is an optional id that groups related messages and tasks; it has no journal, members or ordering. The need comes from Robotelos: the engine's commands (answer, approve, abandon, suspend, replan, in `runtime/internal/engine/answers.go`, `approvals.go`, `abandon.go`, `suspend.go`, `replan.go`) are keyed by `ConversationID` and the `TriggerEventID` of the event that caused them, which is also what makes them idempotent. Making the column nullable would therefore not be one change: those commands would need another idempotency key and another delivery path. Counted by file, `conversation_id` appears in about a dozen engine files (grep, not a dependency analysis).

## Decision

0. **The conversation is an internal carrier for a task-only agent.** The A2A surface does not require it: a caller may send no `contextId`, may ignore the one it gets back, and sees only tasks. Making goals independent of conversations is a separate, larger decision, deferred (see Open questions).
1. **A call without `contextId` creates a conversation of kind `direct`** with the addressed agent, owned by the caller's principal (the account comes from the token, ADR 0023). The conversation id is returned as the A2A `contextId`. No new conversation kind and no protocol change.
2. **A call with a `contextId`** continues that conversation if the principal may use it and the agent matches; otherwise the answer is the same not-found as for an unknown agent. An unknown or foreign `contextId` is never created implicitly.
3. **The A2A message becomes a message event** in that conversation, with a `command_id` derived from the caller and the A2A `messageId`, so a repeated `messageId` is one command (idempotency, `protocol-v1-proposal.md` INV rules). The goal is created from the message through the normal path; the engine and the Operation ledger are unchanged.
4. **An A2A task is observable through MCoP.** A person with access can subscribe to the conversation and see messages, obligations and outcomes. This is the reason to reuse a conversation, and it also means task data is conversation data for retention and erasure (ADR 0004, Proposed).
5. **The origin is recorded as metadata, not as a kind:** the conversation's creation content carries the label that it was opened through A2A and the calling party. The kind stays `direct`.
6. **One goal per A2A task.** The task id is the goal id (or a stable mapping of it); several tasks may share a conversation through `contextId`.
7. **Closing:** when the goal reaches a terminal state, the conversation stays open for follow-ups unless the caller asked for one-shot behaviour. A one-shot marker is not decided here; the `closed` marker of slice 5 is the likely mechanism.

## Consequences

- No migration and no change to goals, runs or the engine. Everything that works for conversations (journal, ordering, obligations, receipts, subscription) works for A2A tasks.
- Each task call costs at least a conversation, a message and a goal. For high-volume one-shot calls this is more rows than a bare goal would need; a measurement is needed before M2 is called done (the benchmark protocol in `docs/architecture/benchmarks.md`).
- Retention follows the conversation, so one-shot task data lives as long as its conversation's retention class. Which class A2A conversations get is open.
- A `direct` conversation lets any later MCoP client continue the task in prose, which a pure task API would not allow; whether to forbid human messages in A2A-origin conversations is open.

## Alternatives considered

- **Make `robotelos_goals.conversation_id` nullable.** Rejected: touches ADR 0002's rule that the conversation holds interaction state, every query that joins goals to conversations and the row-level security that filters by conversation home. Obligations and results would need a second delivery path.
- **A new conversation kind `task`.** Rejected for now: needs a protocol change and a rule for participants, mentions and group behaviour that `direct` already has. Revisit if A2A conversations need different retention or visibility than ordinary direct ones.
- **One shared system conversation per account for all A2A tasks.** Rejected: mixes callers, defeats per-caller access and ordering, and makes the journal a hot row (`head_seq` is updated on every command).

## Open questions

- Decouple the engine's commands from conversations (a work request with its own id, trigger and delivery channel)? Only worth an ADR if the cost measured in M2 (rows per call) or the need for task-only agents without any person-facing channel justifies it.

## Resolved questions

- **Retention class:** the account's default class (`robotelos_account_retention`). No special class for A2A origin now. Revisit after ADR 0004 is accepted; one-shot structured results may then get a shorter class such as `content-30d`.
- **Other writers:** none. Only `group` conversations change participants, so a `direct` conversation holds only the calling principal (possibly a service identity) and the agent. Observers would need an access rule (ADR 0035/0036), not a participant.
- **One-shot marker:** not built. The terminal task state is the marker for A2A callers; the conversation goes idle until retention removes it. Revisit with the `closed` marker of slice 5. A new message on a terminal task's `contextId` starts a new task.
- **`contextId` with an active goal:** a message without `taskId` starts a new goal in parallel (`DESIGN-MULTI-GOAL.md`). A message with `taskId` must name an interrupted task (`INPUT_REQUIRED` or `AUTH_REQUIRED`) and is the answer to its open obligation. A `taskId` that is terminal or running is refused with an A2A error; which one the 1.0 spec names is not yet confirmed and must be checked before M2.
- **Risk to measure in M2:** parallel goals share one conversation journal; check this for high-volume task-only agents.
