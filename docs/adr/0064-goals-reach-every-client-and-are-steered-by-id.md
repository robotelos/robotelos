# ADR 0064: Every client sees the person's goals and steers one by its id

- **Status:** Proposed, 2026-12-29 (robotelos/robotelos#594). The owner chose, one by one on 2026-12-29: goals reach clients as state
  events in the conversation (decision 1), a goal is steered by a command that names it (decision 3), the timeline is codes that the
  client renders (decision 5), and stopping keeps what was booked (decision 4). He asked that no new term and no new identifier be
  made for this: a goal stays a goal. An independent review (Fable, 2026-12-29) changed the identity, the publication and the status
  rules of the first draft; they wait for the owner's acceptance.
- **Date:** 2026-12-29
- **Scope:** How every client of a person sees the work their assistant does for them, goals and standing goals, with their state, what
  they ask, their results and a timeline, and how the person pauses, resumes or stops one of them without naming it in words.
  - Out of scope: the web console's views (robotelos/robotelos#165, #167, #171), which can show these events later; operator
    diagnostics (model calls, prompts, Operations), which stay with the Execution Explorer; changing a goal's plan, which stays in the
    chat (`REPLAN`, `CHANGE`); the goals of released agents (robotelos/robotelos#1071).
- **Depends on:** [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md) (the engine owns progression),
  [ADR 0004](0004-retention-erasure-and-gdpr.md) (segments with a bounded lifetime), [ADR 0054](0054-widgets-generated-from-capability-results.md) (state events with
  revisions, a command for a button), [ADR 0059](0059-a-graph-of-the-things-capabilities-return.md) (things),
  [ADR 0061](0061-a-booking-that-the-provider-confirms-later.md) (undoing a booking is its own work),
  [ADR 0063](0063-one-assistant-address-and-the-release-it-follows.md) (one assistant, one primary conversation).
- **Evidence:** the code on `main` at cc753e3a, read on 2026-12-29, not run:
  - `runtime/dataplane/engine/goalview.go`: `GoalViews`, the 16 `GoalState` codes, pre-plan questions (`NEEDS_ANSWER`), standing goals
    folded with their latest round, at most 10 ended goals and 3 ended standing goals;
  - `planning.go:321` (a goal's id is derived from its run), `submit.go` (the cap of five counts runs without a goal; an answer to a
    pre-plan question goes on in a new run);
  - `db/migrations/20261219100000_standing_goals.sql` (a standing goal is no goal and never a run; its rounds are runs), `standingmanage.go`
    (`ChangeStanding`: pause, resume, end);
  - `suspend.go`, `abandon.go`, `starter.go` (`SUSPEND`, `RESUME`, `ABANDON` per run; only the starter may steer; `ABANDON` keeps effects);
  - `effects.go` (`goal.undone` on a finished run), `follows_goal_id` (a follow-up goal);
  - `protocol/server/segments.go` (a successor segment gets the conversation event and the members only);
  - `goalagent/progress.go` (progress is an ephemeral frame), `goalagent/press.go` (a widget press is submitted as a new run);
  - `protocol/surface.go` (a surface needs text and a fallback, so it cannot be language-free).

## Context

A person can run several goals at once (five open, plus standing goals). The engine knows exactly how each goes, and the assistant
answers "how is it going?" from `GoalViews`. A client sees only messages, questions and a progress line that is gone after a reconnect.
It cannot show the person's goals, what each waits for or what it did, or a button that stops exactly one. "Stop it" in words is asked
back when several goals could be meant, which is right in a chat and tiresome in a list.

The owner decided on 2026-12-28 that goals are shown in the one conversation of the assistant with a timeline, not as conversations of
their own (ADR 0063 follow-up).

## Decisions

### 1. A goal reaches clients as a state event in the conversation

Every goal and every standing goal of the conversation has one `robotelos.goal` state event. Each change appends a new revision.
Clients receive it live on every device; a reconnect or a new device reads the latest revision of each key; the conversation keeps
every revision (owner's choice).

- **Key.** Work is keyed by its `goal_id`, standing goals by their `standing_id`, with `kind: work | standing`. No new identifier is
  made. A goal's id is derived from its run, so it is known when the request is submitted: the event exists from the first moment, and
  a request that asks a question before it has a plan shows it (it counts toward the five as well). When the answer goes on in a new
  run, its goal keeps the id derived from the run that asked, so the key does not change.
- **Standing goals.** The event of a standing goal holds its own state and next round and, inside it, its latest round (that round's
  goal id, state and asks). A round has no event of its own, so a daily briefing is one entry, not one per day.
- **Follow-up and undo.** When a goal is undone, its event gets a last revision with that state and `followed_by`; the follow-up goal's
  event names it in `follows`.
- **Segments.** When the conversation rolls over (ADR 0004), the open goals and standing goals are published into the new segment, so a
  client of the latest segment sees them. Goals are read across the segments of the conversation (its lineage), not only by the
  segment's id.
- **Who may see it.** In the person's primary conversation only the person and the agent are members. In a group conversation every
  member sees every goal's event, as they see its messages today; a goal that must stay private needs the private-member rule of
  robotelos/robotelos#993.

### 2. The engine's view is published, deduplicated by its content

`robotelos.goal` is a projection of `GoalViews`; nobody writes a second reader of the engine's tables.

- Every cause of a change marks the goal in the same transaction that makes the change: a run's step, a goal event, a recorded command,
  an obligation that is opened or answered, an undo, and a change of a standing goal.
- A publisher computes the projection of each marked goal and appends a revision only when its content differs from the latest one.
  The event id is a digest of the key and the content, and the store appends an event id once, so a retry after a crash adds nothing.
- The revision number is given by the conversation store in the append's transaction (latest plus one), so it only grows, whatever
  order two writers run in.
- A periodic sweep publishes every open goal whose latest revision does not match its projection, so a mark that was lost is caught up
  and nothing is left unpublished.

### 3. A person steers a goal by its id

A client sends `robotelos.control_goal` with the conversation, the goal's key and one action: `pause`, `resume` or `stop` (owner's
choice). It is a command of RoboCoP like `answer_obligation` or `surface_action`: the server checks the sender is a member, stores a
receipt, so sending it twice acts once, and hands it to the goal agent.

- The goal agent writes the engine's command directly: `SUSPEND`, `RESUME` or `ABANDON` for the goal's run, or `ChangeStanding`
  (pause, resume, end) for a standing goal. It starts no run and asks no model, so a person with five open goals can still stop one,
  and the cap does not apply.
- The engine decides, as for the same words in the chat: only the person who asked for the goal may steer it, and only an action the
  goal's current state allows is applied. The command is checked against the current state, not against the revision the client saw,
  which changes with every step. The goal's next revision carries the command's id and its outcome code, so a client learns when an
  action was refused and why.
- "Stop it" in the chat is unchanged: with several candidates the assistant asks which.

### 4. Stopping keeps what was booked

`stop` ends the work as "stop" in the chat does (`ABANDON`): what happened stays and is told truthfully, and an outcome that is not
known is looked up. It does not cancel a booking. Undoing a booking is its own work with its own yes and terms (ADR 0061), asked for in
words or by an action on the thing (ADR 0059) (owner's choice). A stop on a standing goal ends it; its open round is stopped too.

### 5. The timeline is codes, the client renders

Each event carries a short timeline: entries with a code, a time and references (owner's choice). The codes follow from the goal's
states and its Operations: started, asked for values, asked for a yes, answered, step done, step failed, outcome unknown, watching,
waiting until, handed to the person, round made, round skipped, paused, resumed, changed, reached, not reached, stopped, undone, and
refused when a step was not sent. The references are the step's capability, the obligation and the things of ADR 0059.

- **No words from the code and no reasoning.** No sentence and no model call is made for it. Step keys and the texts of asks are
  written by the planner's model and stay out; only capability ids, counts and obligation ids go in. The objective is the goal's
  statement as the planner restated it from the person's words, and is marked as such.
- **Bounded.** An event holds the latest entries of its timeline with a count of those left out; the full sequence is the conversation's
  history of the event. Ended goals keep their last revision; the client shows as many as it wants.

### 6. What a goal's event holds

`kind`, the key, the goal's state and reason as the engine's codes (`GoalState` and the stop reasons, verbatim: no second list of
states), who asked for it (the principal's id, so each client can tell its own goals from another person's), the objective, the steps
done, left and uncertain as counts with their capabilities, the open obligations by id, the results as things, `next` and `until`, the
actions allowed now, the last control command and its outcome, `follows` and `followed_by`, and the timeline.

## Alternatives considered

- **A query command.** Not chosen by the owner: no live updates, and every client would ask again after a reconnect.
- **Steering only in words.** Not chosen: a button on one goal should not need a question back.
- **Buttons as widget surfaces.** Rejected: a surface needs text and a text fallback, which breaks the rule that code holds no words,
  and a press is submitted as a new run, which the cap of five can refuse.
- **One Operation per revision in the goal's run** (the first draft). Rejected by the review: undo, standing goals, recorded commands and
  obligations change a goal outside a run's decision, and it would grow the Operations of every run.
- **A new term and identifier ("activity").** Rejected by the owner: it is the goal.
- **A stop that also cancels bookings.** Not chosen by the owner: a red button would start a cancel that can cost money.
- **Sentences from the narrator.** Not chosen by the owner: a model call per entry and words in the protocol.

## Consequences

- One new state event type and one new command in RoboCoP; clients that do not know them ignore them.
- A change of a goal appends one event to the conversation only when what a client sees changed; the number of open goals is bounded.
- The "how is it going?" answer and the events come from the same view, so chat and list never disagree.
- The ephemeral progress line stays for live feedback; the state event is what survives a reconnect.

## Order of building (robotelos/robotelos#594)

1. The key, the projection and the publisher with marks and the sweep, read only, with the publication into a new segment. This alone
   meets "reconnect yields the same state" and "B's completion does not stop A's updates".
2. `control_goal`.
3. The timeline.

## Verification

- Goal A waits for a yes while goal B completes: both events are right on two devices, and B's completion does not stop A's updates; a
  reconnect gives the same revisions; a pre-plan question is shown and counted.
- A crash between a change and its publication is caught by the sweep; a retry appends nothing; two writers give growing revisions.
- A rollover puts the open goals into the new segment; a standing goal is one event across its rounds; an undo gives `followed_by`.
- `control_goal` on A pauses only A; another member cannot steer it; an action the state does not allow is refused with its code in
  the next revision; with five open goals a stop still works; "stop it" with two candidates is still asked back.
- A stop of a goal that booked something keeps the booking and tells it.
- The events hold no reasoning, prompt, credential, step key or ask text, and no words written by the code.
- Two unrelated use cases (dinner and household repair), E2E scenarios and an evals spec, mutation checks, an independent review.
