# ADR 0064: Every client sees the person's goals; words steer them

- **Status:** Accepted, 2026-12-29 (robotelos/robotelos#594). The owner accepted it on 2026-12-29; points marked "owner's choice
  pending" are updated when answered. The owner decided on 2026-12-29, in this order: goals reach clients as state events in the
  conversation (decision 1); no new term and no new identifier, a goal stays a goal; the timeline is codes the client renders (decision
  4); stopping keeps what was booked (decision 3); then, after a first draft with a steering command, that voice comes first, that no
  separate command may drive the protocol and that the assistant finds the goal from what was said or asks (decision 2); that internal
  identifiers do not reach clients and that a goal keeps one handle on every channel of the person (decision 1); that only the owner
  sees their goals, in no group; and that goals belong to an owner, not a conversation (ADR 0065). Two independent reviews (2026-12-29)
  set the keys, the publication and the status rules.
- **Implemented:** in part (robotelos/robotelos#594 slice 1a, plan section 3.79): the `robotelos.goal` state event under a handle,
  marked in the transaction of every cause and published into the owner's own conversations. A mark is kept per owner, not per goal: the
  publisher computes all of an owner's goals and appends those that differ. When a watch looks again is not in the event, because it
  moves with every look. When a segment is followed by the next one (ADR 0004), the goals are told there too. Not built yet: the
  capabilities and results of a goal, the handles of the goals that follow each other, the timeline (decision 4), and the steering of decisions 2 and 3.
- **Date:** 2026-12-29
- **Scope:** How every client of the owner of goals, on every channel (phone, app chat, app voice, browser), sees the work their
  assistant does for them, goals and standing goals, with their state, what they ask, their results and a timeline; and how the person
  pauses, resumes or stops one of them in words, with a question back when it is not clear which.
  - Out of scope: the web console's views (robotelos/robotelos#165, #167, #171), which can show these events later; operator diagnostics
    (model calls, prompts, Operations), which stay with the Execution Explorer; changing a goal's plan (`REPLAN`, `CHANGE`), which is
    unchanged; the goals of released agents (robotelos/robotelos#1071).
- **Depends on:** [ADR 0065](0065-goals-belong-to-an-owner-conversations-are-streams.md) (goals belong to an owner; who may steer and
  see them), [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md) (the engine owns progression), [ADR
  0004](0004-retention-erasure-and-gdpr.md) (segments with a bounded lifetime), [ADR
  0054](0054-widgets-generated-from-capability-results.md) (state events with revisions), [ADR
  0059](0059-a-graph-of-the-things-capabilities-return.md) (things), [ADR 0061](0061-a-booking-that-the-provider-confirms-later.md)
  (undoing a booking is its own work), [ADR 0063](0063-one-assistant-address-and-the-release-it-follows.md) (one assistant, one
  conversation for every channel of the person).
- **Evidence:** the code on `main` at cc753e3a, read on 2026-12-29, not run:
  - `runtime/dataplane/engine/goalview.go`: `GoalViews`, the 16 `GoalState` codes, pre-plan questions, standing goals folded with their
    latest round, at most 10 ended goals and 3 ended standing goals;
  - `planning.go:321` (a goal's id is derived from its run), `submit.go` (an answer to a pre-plan question goes on in a new run);
  - `db/migrations/20261219100000_standing_goals.sql` (a standing goal is never a run; its rounds are runs), `standingmanage.go`;
  - `runtime/dataplane/goalagent/agent.go` (`resolveWork`: one candidate is taken, several are narrowed by a small model question and
    otherwise asked in words; `cancel` records `ABANDON` at once, `pause` records `SUSPEND` or `RESUME`), `suspend.go`, `abandon.go`,
    `starter.go`;
  - `protocol/obligation.go` (an agent turn can open a choice of two to eight options), `goalagent/bind.go` (a spoken or written answer
    is bound to an open choice);
  - `protocol/server/segments.go` (a successor segment gets the conversation event and the members only); `goalagent/progress.go`
    (progress is an ephemeral frame).

## In short

**Problem.** A person can run many goals at once, but an app or a phone could not show them after a reconnect. Whatever a person can do with a goal must also work in words.

**Options.**

- Commands and buttons that steer a goal
- An event for showing goals, and words to steer them (chosen)

**Decision.** Every goal reaches the owner's own conversation as a state event, on every device. The event is an addition that no
client has to understand: it lets a user interface show the goals beside the conversation and keep them in step. It is only for showing, and it names the goal by a random handle that grants nothing. Goals are steered in words: the assistant finds the goal that is meant, or asks. A button is only another way to say the same.

## Context

A person can run several goals at once, with no limit on their number (ADR 0065), plus standing goals. The engine knows exactly how each
goes, and the assistant answers "how is it going?" from `GoalViews`. A client sees only messages, questions and a progress line that is
gone after a reconnect, so it cannot show the person's goals or what each waits for.

People use their assistant more and more by voice. Whatever a person can do with a goal must work in words on every channel; a screen
may offer the same as a choice to tap, but the protocol is driven by the conversation, not by buttons. Today "stop the dinner" stops at
once, and "stop it" with several candidates is narrowed by a model question and otherwise asked back in free words.

## Decisions

### 1. A goal reaches every client of its owner as a state event, under a handle

Every goal and standing goal of an owner (ADR 0065) has one `robotelos.goal` state event; each change appends a revision. It is
published only into conversations whose one principal is the owner: the primary conversation of a personal assistant (ADR 0063), which
every device and channel of the person shares, or the owner's direct conversation with an ordinary agent. It is never published into a
conversation with other people, a group or a call (owner's choice). A reconnect or a new device reads the latest revision of each key.
The event is for showing; nothing is steered through it, and a client that only speaks ignores it.

- **Handle, not an internal id.** The key of the event is a handle: a random value stored once per owner and internal key, given out
  only to that owner. It is stable for the goal's life, on every channel, in every segment and in every conversation of the owner; it
  cannot be guessed or turned back into an internal id. Only the server maps a handle back, and only for its owner. A handle grants
  nothing: every read and every act is still checked by the owner rule of ADR 0065 and the account's row level security. Run ids, goal
  ids, Operation keys, account ids and step keys never reach a client. Questions and things referred to by an event get handles the same
  way.
- **Internal key.** Work is keyed internally by its `goal_id`, standing goals by their `standing_id`, with `kind: work | standing`. A
  goal's id is derived from its run, so the event exists from the request on, and a request that asks before it has a plan shows that.
  Today an answer run gets a goal id of its own; the answer run's request will carry the id of the run that asked, and its goal keeps
  the id derived from that run, so the handle does not change.
- **Standing goals.** The event of a standing goal holds its own state and next round and, inside it, its latest round's state and asks.
  A round has no event of its own.
- **Follow-up and undo.** When a goal is undone, its event gets a last revision with that state and the handle of the follow-up goal;
  the follow-up's event names the handle it follows.
- **Segments.** Revisions are appended to the head segment of the conversation. Marks and the sweep are keyed by owner, goal and the
  head segment the latest revision is in, so a rollover (ADR 0004) leaves every open goal unpublished in the new head segment and the
  sweep publishes it there; ended goals are published there too while they are among the latest ended goals the view keeps, so the list
  and the chat agree. Goals are read by owner, never by segment or conversation.
- **Name.** The goal's statement, as the planner restated it from the person's words, is its name for people: shown, read aloud and
  offered in a question back. It is data, never a key, and the code writes no words of its own.

### 2. Words steer a goal; the assistant finds it or asks

There is no command to steer a goal (owner's choice, which replaces the first draft's `robotelos.control_goal`). "Pause the price
watch", "go on with it" or "stop the dinner" are said or written in the conversation, on any channel. The assistant finds the goal from
what was said, the conversation's history and the engine's view of the open goals, as it does today.

- **Widgets.** A widget of ADR 0054 may offer the same as a button, for example "pause this schedule". A press does exactly what the
  spoken words do and goes through the same path and the same questions; nothing can be done only by a press.
- **In front of others.** In a call or a group, a question back names only goals that were started in that conversation; the names of
  the owner's other goals are never read out there. Otherwise the assistant asks the owner in their own conversation.

- **One candidate** is taken. **Several**: the assistant asks which, as a choice of the existing protocol (`ChoiceRequest`): its options
  are the names of the candidates. When two names are the same, an option adds what tells them apart (when it started, what it waits
  for), as codes the client renders. With more than eight candidates the assistant first asks in words to narrow them. A screen shows
  them to tap; a voice channel reads them out, and the spoken answer is bound to the choice (`goalagent/bind.go`). Nothing is recorded
  before the person has picked one. The pending steer (the act and the candidates' handles) is stored by the engine with the question,
  so a restart or another channel answers the same question. The small model question that narrows the candidates first stays.
- **Pausing and going on** are applied once the goal is known; both can be undone by saying the other.
- **Stopping** is applied only after the person said yes to stopping that goal, by name: a choice of two options, or a yes in words.
  Every stop asks (owner's choice of 2026-12-29: ask before anything is ended or cancelled). A yes binds only to
  the owner's latest open stop question, while it is open, and only when the owner says it. The server sets the goal's owner as the only
  responder of the choice (a responder field on `ChoiceRequest`; today the responder is the agent participant's owner); a yes from
  anyone else in a call or group is not a yes (ADR 0065).
- **Standing goals** are steered today through the `schedule.*` capabilities, and ending a schedule always asks
  (robotelos/robotelos#874). Whether words steer them through the same path as goals, and whether a stop ends a round already running,
  is the owner's choice on robotelos/robotelos#594 (open on 2026-12-29).
- The engine decides as today, with the owner rule of ADR 0065: only the owner may steer a goal, and only what the goal's state allows
  is applied. A goal of another owner is never a candidate.

### 3. Stopping keeps what was booked

A stop ends the work (`ABANDON`): what happened stays and is told truthfully, and an outcome that is not known is looked up. It does not
cancel a booking. Undoing a booking is its own work with its own yes and terms (ADR 0061) (owner's choice). A stop of a standing goal
ends it; its open round is stopped too.

### 4. The timeline is codes, the client renders

Each event carries a short timeline: entries with a code, a time and references (owner's choice). The codes follow from the goal's
states and its Operations: started, asked for values, asked for a yes, answered, step done, step failed, outcome unknown, watching,
waiting until, handed to the person, round made, round skipped, paused, resumed, changed, reached, not reached, stopped, undone, and
refused when a step was not sent. The references are the step's capability, the handle of the question and the things of ADR 0059.

- No sentence and no model call is made for it. Step keys and the texts of asks are written by the planner's model and stay out; only
  capability ids, counts and handles go in.
- The entries are read from sources that compaction does not remove (goal events, Operations, commands); an entry whose source is gone
  is counted, not invented.
- An event holds the latest entries with a count of those left out; the full sequence is the history of the event.

### 5. What a goal's event holds, and how it is published

`kind`, the handle, the goal's state and reason as the engine's codes (`GoalState` and the stop reasons, verbatim: no second list of
states), the name, the steps done, left and uncertain as counts with their capabilities, the open questions by handle, the results as
things, `next` and `until`, the handles it follows or is followed by, and the timeline.

- It is a projection of `GoalViews`; nobody writes a second reader of the engine's tables.
- Every cause of a change marks the goal, by owner and internal key, in the same transaction that makes it: a run's step, a goal event,
  a recorded command, a question opened or answered, an undo, a change of a standing goal, a release or settlement of an Operation. A
  mark carries a version that every cause raises.
- A publisher takes a mark, computes the projection and appends a revision only when its content differs from the latest revision. The
  event id is a digest of the handle, the previous revision and the content, so a retry appends nothing and a goal that goes back to an
  earlier content still appends. It clears the mark only if its version did not change meanwhile, so a later change is never overwritten
  by an older projection. The store gives the revision number in the append's transaction, so it only grows.
- A periodic sweep publishes every open goal whose latest revision does not match its projection, so nothing is lost.

## Alternatives considered

- **A command that steers a goal by id** (first draft). Withdrawn by the owner: separate commands work only where something is rendered
  and must not drive the protocol; voice must work the same.
- **A query command.** Not chosen by the owner: no live updates.
- **No event: goals only in replies and generated surfaces** (weighed again 2026-12-30). The words and a list surface answer "how is it
  going?" without a new type. Not chosen by the owner: the event lets a user interface keep the list of current goals beside the chat and
  in step on every device. No client has to understand it, and it is removed if it turns out to bring no value.
- **Internal ids on the wire.** Rejected by the owner: they reveal structure.
- **A keyed digest per conversation as the handle** (earlier draft). Rejected: a goal belongs to its owner, not a conversation (ADR
  0065), and the server secret could not be rotated without changing every handle.
- **Logical names as keys.** Rejected: not unique, they change when a goal is restated, and they are words.
- **Buttons as widget surfaces.** Rejected: a surface needs a text fallback, and a press is submitted as a new run.
- **One Operation per revision in the goal's run.** Rejected by the review: undo, standing goals, commands and questions change a goal
  outside a run's decision.
- **A new term ("activity").** Rejected by the owner: it is the goal.
- **A stop that also cancels bookings; sentences from the narrator for the timeline.** Not chosen by the owner.

## Consequences

- One new state event type in RoboCoP and no new command; clients that do not know the event ignore it.
- The question back becomes a choice that both a screen and a voice channel serve; the words of the question are still the narrator's.
- A change of a goal appends an event only when what a client sees changed.
- The "how is it going?" answer and the events come from the same view, so chat and list never disagree.

## Verification

- Goal A waits for a yes while goal B completes: both events are right on two devices and two channels, B's completion does not stop A's
  updates, a reconnect gives the same revisions, a pre-plan question is shown.
- A handle is the same on every channel, in every conversation of the owner and after a rollover, and reveals no internal id; a client
  that sends another owner's handle gets nothing.
- In a group conversation or a call with the owner's assistant no goal event is published, and a yes from another participant stops
  nothing.
- With more than five open goals a new request is accepted.
- A crash between a change and its publication is caught by the sweep; a retry appends nothing; two writers give growing revisions; a
  slow publisher never overwrites a newer revision; a goal that goes back to an earlier state appends a revision.
- "Stop it" with two goals asks a choice; answered by voice and by tap, it stops only the one picked, after the yes the owner decides
  on; "pause the dinner" pauses only the dinner; another person's goal is never offered.
- A stop of a goal that booked something keeps the booking and tells it.
- No event holds reasoning, a prompt, a credential, a step key, an ask text or words written by the code.
- Two unrelated use cases (dinner and household repair), E2E scenarios and an evals spec, mutation checks, an independent review.

