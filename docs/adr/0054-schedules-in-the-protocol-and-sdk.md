# ADR 0054: A person's schedules in the protocol and the client SDK

- **Status:** Proposed, 2026-12-22. The owner decides items 1 to 7; each has a recommendation.
- **Implemented:** no. Slices below.
- **Date:** 2026-12-22
- **Scope:** How a client app lists and changes the schedules (standing goals, ADR 0052) of the person who uses it, without asking the assistant in words. Not the words path (`schedule.list`, `schedule.pause`, `schedule.resume`, `schedule.end`), which already reaches all of a person's conversations (robotelos/robotelos#597, plan 3.31). Not the control plane: the owner ruled that out (2026-12-22).
- **Answers:** robotelos/robotelos#597, task "create/list/inspect/change/pause/resume/delete responsibilities … through public API/SDK and natural language". The owner chose words plus SDK functions (2026-12-22).
- **Depends on:** [ADR 0052](0052-unattended-work-observations-standing-goals-and-successors.md) (standing goals); the protocol v1 proposal (`docs/architecture/protocol-v1-proposal.md`).
- **Evidence:** the code on `main` on 2026-12-22.

## Context

### What exists

- **The protocol is about conversations.** A client initializes and sends **commands**: `create_conversation`, `submit_message`, `answer_obligation`, `update_participant`, `mark_heard` and `mark_read`. Each command gets a receipt. A client can also **subscribe** to a conversation and read after a cursor. Every command but `create_conversation` runs inside one conversation's transaction. A receipt carries the events a command wrote, not the answer to a question.
- **The protocol server knows no domain.** It lives in its own module (`protocol/`) and talks to a store. The data plane plugs in agents (`Config.Agents`, `Resolve`) and nothing else.
- **Schedules live in the engine's ledger** (`robotelos_standing_goals`, `robotelos_standing_slots`). Row-level security binds them per account.
  - The application role (`robotelos_app`, which the gateway uses) may read them, and may change `status` and `end_reason`.
  - The engine's `ListStandingFor` and `ChangeStanding` hold the rules:
    - who may see and change what;
    - matching by words;
    - idempotency by key;
    - resume without missed rounds;
    - more rounds after the budget is used up.

### What is missing

1. A client app cannot show "what runs for me" as a list with pause and resume buttons. It has to ask the assistant in words.
2. Nothing in the protocol is about the person rather than a conversation.

## Decisions

1. **Two request operations, not commands: `list_schedules` and `change_schedule`.** New. They sit beside `read_after` and `get_receipt`: a request with a body and an answer.
   - `list_schedules` returns the person's schedules.
   - `change_schedule` takes:
     - a schedule id;
     - an action: `pause`, `resume` or `end`;
     - optionally `more_rounds`;
     - a `request_id`.

     It returns the status after the change and what a round under way is doing (`current_round`).
   - Neither writes an event into a conversation. A schedule is not a conversation fact, and a conversation's journal is not where an app reads it.

   *Recommended.*

   *Alternatives:*
   - (a) Commands without a conversation, like `create_conversation`. A receipt cannot carry a list, so listing would still need an operation.
   - (b) The SDK sends words to the assistant and reads its answer. This is slow, uses the model, and an app cannot rely on the words.
2. **The protocol server gets one generic extension point: account-scoped operations.** New. `server.Config.Operations` maps an operation name to a handler `func(ctx, Principal, body json.RawMessage) (any, *protocol.Error)`.
   - The server authenticates, rate-limits, traces and answers. It knows nothing of schedules.
   - The data plane registers `list_schedules` and `change_schedule`.
   - Initialize advertises them as the feature `schedules`, so a client can tell whether a server offers them.

   *Recommended*, because it keeps the protocol module free of the domain, as `Agents` does. *Alternative:* code schedules into the protocol server. The module would then depend on the engine's tables.
3. **What a person sees and may change is what the words path allows, and nothing more.** The same engine functions answer both.
   - A person sees and changes the schedules they set up in any conversation of their account.
   - In a conversation they are in, they also see schedules nobody set up there.
   - They never see what another person set up elsewhere.
   - Another person's schedule stays that person's to change, as their approvals and answers are.

   *Recommended.*
4. **An app names a schedule by an opaque id; a person never has to.** New. `list_schedules` returns `schedule_id` (the standing goal's id), and `change_schedule` takes it. Words stay the way people name schedules in conversation, and people are not shown the id. *Recommended*, because an app needs a stable handle. *Alternative:* words in the SDK too. Then two schedules with similar words would be refused as ambiguous when a person presses a button.
5. **A change is idempotent by the client's `request_id`.** It is stored as the change's key, as the words path stores the call's key. The same `request_id` again returns the result of the first change and changes nothing. *Recommended.*
6. **The gateway changes schedules as `robotelos_app`, within row-level security.** New migration: the application role may also update the columns that a resume and a change of key set. These are `next_slot_at`, `max_slots`, `last_change_key` and `failure_seen_slot`. Row-level security per account stays as it is. *Recommended*, because the rules are the engine's and run in one statement under the row's lock, whoever calls them. *Alternative:* the gateway queues a change for the engine to apply. Then the app would not learn the result in its answer.
7. **No live push of schedule changes yet.** An app lists again when it needs to, for example when the screen opens or after a change. *Recommended*, because a subscription to a person's schedules is a separate step. Until it exists, an app does not show a change made elsewhere until it lists again.

## Slices, in order

Each slice gets a deterministic test on the real composition (gateway, protocol server, PostgreSQL, engine) with scripted models.

1. **Extension point** (decision 2): `Config.Operations`, routing, rate limit, tracing, the feature in initialize, and errors. Conformance tests in `protocol/server`.
2. **The two operations and the SDK** (decisions 1 and 3 to 6):
   - handlers in the data plane on `engine.ListStandingFor` and the change by id;
   - the grant;
   - `Client.ListSchedules` and `Client.ChangeSchedule` in the SDK.

   The end-to-end test covers these cases:
   - two unrelated schedules of one person are listed from an app, and one is paused;
   - another person's schedule cannot be seen or changed;
   - a repeated request changes once;
   - the same schedule then reads as paused in words.

## Consequences

- The protocol gets its first operations that are about a person rather than a conversation. The extension point is generic, so later person-scoped views take the same route, for example open approvals across conversations.
- Two surfaces, words and SDK, share one set of rules in the engine, so they cannot drift apart.
- There is no push, so an app's list can be stale until it lists again (decision 7).

## Open questions

None beyond decisions 1 to 7.
