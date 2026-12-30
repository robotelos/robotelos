# ADR 0065: Goals belong to an owner; conversations are streams

- **Status:** Accepted, 2026-12-29 (robotelos/robotelos#594). The owner accepted it on 2026-12-29; points marked "owner's choice
  pending" are updated when answered. The owner set the principle on 2026-12-29: goals belong to an owner for every agent, never to a
  conversation; a conversation is only an input and output stream, or the agent cannot work on its goals when nobody is talking.
- **Implemented:** in part. Runs, goals and standing goals record their owner (robotelos/robotelos#594 slice 0a, plan section
  3.73). Words find, tell and steer the owner's work in every conversation where the person is alone with the agent, and admission
  takes the owner's lock (slice 0b, plan section 3.74). New goals are admitted at a rate per owner, and any number may be open (plan
  section 3.75). New work without a verified principal is refused (slice 0b, plan section 3.76). The supersede ledger still has the scope of the idempotency key: the two move
  to the owner together, in the issue of the key, because a ledger wider than the key would give a live booking a new key.
- **Date:** 2026-12-29
- **Scope:** Who a goal, a run, a standing goal and an Operation belong to, who may steer them, where their reports go, who sees them,
  and what follows for limits, placement, rollout and retention. For every agent, personal or not.
  - Out of scope: a group principal with roles, such as a family (its own issue); what each client shows of a goal (ADR 0064); the
    memory of an assistant (robotelos/robotelos#596).
- **Depends on:** [ADR 0063](0063-one-assistant-address-and-the-release-it-follows.md) (the instance: account, environment, agent,
  verified principal), [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md) (the engine owns progression),
  [ADR 0052](0052-unattended-work-observations-standing-goals-and-successors.md) (standing goals),
  [ADR 0004](0004-retention-erasure-and-gdpr.md) (segments, retention, erasure).
- **Amends:**
  - ADR 0063: instances exist for every agent, not only personal ones (decision 1), the goals of every agent move to the eligible
    release at safe points (decision 8), and the cleanup that removes an instance when its
    primary conversation expires without a successor keeps it while the owner has open goals (decision 9);
  - the owner decision D2 of 2026-11-25 (`REACT-STRATEGY-PLAN.md`): waiting runs counted toward a limit of five open runs; there is no
    such limit any more (decision 6);
  - `DESIGN-MULTI-GOAL.md` (several goals "in one conversation", the cap of five), `ROBOTELOS-AGENT-ARCHITECTURE.md` section 12 item 11,
    `design-superseding-capabilities.md` (`MaxOpenGoals`);
  - ADR 0052, open question on the cap: answered by decision 6;
  - ADR 0018 decision 16, for goal runs: the split is stable per owner, not per conversation (decision 8);
  - ADR 0004: goals, runs, standing goals and Operations are kept and erased per owner, not with a conversation's segments (decision 9);
  - DR-003 / SOL-008 (proposed): goal data is colocated by owner, the conversation journal by conversation (decision 8);
  - `ROBOTELOS-AGENT-ARCHITECTURE.md` sections 3.2 ("one to one with a run, at most five"), 3.4 (the conversation's pin), 4.3, 5.2
    and 5.3 (release per conversation), for goal runs;
  - ADR 0024 (waiting runs count toward the limit of five), ADR 0044 (Proposed; the task id given outside is the goal id: it becomes a
    handle), ADR 0050 (members of a team conversation see the work; see the open questions);
  - `protocol-v1-proposal.md` (every participant sees every event; an execution id in events; a `request_cancellation` command),
    `conversation-model.md` ("cancel everything" also cancels bookings without asking), `design-cancel-with-approval.md` (several
    matching bookings are refused instead of asked);
  - requirements FR-036 (a repeated request is found per owner across channels), FR-100 (no lock after five stops), FR-127 and FR-128
    (goals with a handle, not "activities"), and SOL-016 (the open question on the cap is closed).
- **Evidence:** the code on `main` at cc753e3a, read on 2026-12-29, not run: `db/migrations/20261113130000_goals_and_engine.sql` and
  `20261219100000_standing_goals.sql` (goals, runs and standing goals carry `account_id` and `conversation_id`, no owner),
  `runtime/dataplane/engine/submit.go` (`MaxOpenGoals = 5`, the count and the lineage lookup by `conversation_id`),
  `engine/standing.go:610` (the same cap for standing goals), `engine/starter.go` (`requireStarter`: only the principal in the request's
  `Origin.Principal` may steer a run), `engine/goalview.go` (`Others`: goals of other principals in the same conversation),
  `db/migrations/20270117100000_assistant_instances.sql` (instance key account, environment, agent, principal).

## In short

**Problem.** A goal was found only through the conversation it started in. A goal set by phone was not found from the app, and work that nobody talked about had no place to report to.

**Options.**

- Keep the conversation as the key and add the owner as a filter
- Give only personal agents an owner
- Make the person alone the owner, without agent and environment
- Make the assistant of one person the owner: account, environment, agent and verified person (chosen)

**Decision.** The owner of a goal is one person's assistant: account, environment, agent and verified person. Only the owner steers and sees the goal, and it is found from every conversation of the owner. Reports go to the conversation where the owner is alone. The number of open goals has no limit; how fast new ones start has one.

## Context

Today a goal is found through the conversation it started in. The engine counts, lists and resolves work by `conversation_id` (or the
lineage of its segments). The person who asked appears only inside the run's request (`Origin.Principal`), where `requireStarter` checks
it. So:

- A goal set on the phone is not found from the app, unless both are the same conversation. For a personal assistant they are (ADR 0063),
  but for any other agent they are not, and even a personal assistant's goal is lost when it is asked about in a call or a group.
- Work that nobody talks about has no home. A standing goal or a goal that waits for the world must report somewhere; today that is the
  conversation it came from, which may have ended or rolled over.
- A conversation can hold at most five open goals, which is a limit on a stream, not on a person.

The owner wants goals to belong to someone: the person (or later the group) the agent works for. A conversation is how words reach the
agent and how its answers come back; it is not where the work lives.

## Decisions

### 1. Every goal has an owner, and the owner is an instance

The owner of a goal, its runs, its standing goal and its Operations is the instance of ADR 0063: account, environment, agent and
verified principal. This holds for every agent, not only personal ones: an ordinary agent's goal belongs to the instance of that agent
for the principal who asked.

- The owner is set once, when the work is admitted, from the verified principal of the turn that asked. It never changes; a goal is not
  handed to someone else.
- The conversation the work started in is kept as its **origin**, for provenance and as the first place to answer. It is not a key: no
  query finds, counts or authorizes work by conversation.
- Every agent gets an instance row for each principal it works for, created on the first admitted goal, as ADR 0063 does for personal
  agents. The row names the owner's **stream**: the primary conversation of a personal agent, and for an ordinary agent one direct
  conversation of the owner with it, chosen when the row is made (the one the first goal came from, if it is direct) and created by
  the protocol server on request when there is none. The engine never writes conversations itself.
- The owner is stored on each row as `owner_environment`, `owner_agent` and `owner_principal` (with the existing `account_id`); the
  name `owner` on runs is already the lease holder. The environment is the data plane's configured environment, the value the gateway
  writes into the instance row, at most 64 characters.
- A run the engine makes itself (a follow-up, an undo, a round of a standing goal, an answer run) copies the owner of the run or
  standing goal it comes from, as it already copies `Origin`.

### 2. A principal is a person now, and a group later

The principal of an owner is a verified person today. A group principal, such as a family with roles, is its own issue: until it
exists, the owner of a goal started in a group conversation is the person who asked. When group principals exist, an agent shared with
a group may own goals as that group, and the group's roles say who may steer them.

A turn with no verified principal (an anonymous caller, such as a reservation line without sign-in) starts no goal (owner's choice,
2026-12-29): the engine refuses to admit work without an owner, as it refuses work without an account, and the agent says so in words.
Answering questions is unchanged.

### 3. Only the owner instructs

Only the owner's words steer the owner's goals: start, change, pause, resume, stop, and every yes. In a call or a group conversation,
what other participants say is information the agent may use (a friend says "seven is fine"), never an instruction or an approval for
the owner's goals. The existing starter rule (`requireStarter`) becomes an owner rule: the speaker's verified principal must be the
goal's owner. A spoken yes is bound to the owner only. Each utterance is attributed to a participant by the server, from that
participant's own line or sign-in, never by the model; an utterance that cannot be attributed with certainty (several people at one
loudspeaker) is no instruction, and the agent asks for an important yes in the owner's own app. Mixed audio of several people is
untrusted input (ADR 0048): a yes heard in it triggers nothing.

The agent may answer in a call or a group, and the others hear the answer. That is the owner's choice when they bring the agent in.

### 4. Goals are found by owner, across every conversation

Listing, resolving ("the dinner"), counting and finding a repeated request all read the owner's goals, in every conversation and
channel of that owner. A request that repeats one of the owner's open goals is the same goal whether it came by phone or by app.

- The advisory lock that serializes admission (today `goals/<conversation>`) becomes `goals/<account>/<owner>`, in `submit` and in
  the admission of a standing goal's round, so two channels at once cannot start the same goal twice.
- The supersede ledger and its lock are scoped by owner, so a booking made by phone is replaced, not doubled, by a change asked in the
  app.
- The idempotency key sent to a provider does not change in this ADR's first slices: it keeps today's scope. Moving it to the owner is
  its own issue, and only with a lookup first: a new run that repeats an Operation an earlier run of the same owner already sent
  reuses that Operation's key, so no provider ever sees a second key for the same booking.

### 5. Reports go to where the owner is

A report, a question or a result goes to the owner's stream (decision 1), the conversation where only the owner is. There is one
exception, for a goal the owner started in a conversation with others: in a call, its questions and its result go into the call while
the call lasts and the owner is in it ("the table for two at seven is booked"); in a group chat, which never ends, only the answer to
the owner's own message goes there. Everything else (a result after the call, a later report, any goal started elsewhere) goes to the
owner's stream only, so "your appointment is confirmed" never appears in a group.

The target conversation is decided once, when the report's Operation is authorized, and stored in its input; a retry posts to the same
conversation, and the head segment is found by following its successors. A membership change after that point never makes a second
post. Delivery to devices that are offline is robotelos/robotelos#595.

### 6. No limit on open goals

`MaxOpenGoals` and the refusal `ErrTooManyGoals` go, for goals and for the rounds of standing goals, with the narrator's work-limit
message. A person can have as much open work as their budget allows.

- The budget today is per run (a bound on model calls), not per owner, so one message could start hundreds of goals. Admission is
  therefore limited by rate, not by count: how many goals one turn may start, and how many one owner may start in a short window, as
  settings of the agent release. A refused admission is told in words (owner's choice, 2026-12-29).
- The limit of standing goals per owner (`MaxStandings`, `ErrStandingFull`) stays until a budget per owner exists
  (robotelos/robotelos#771), then goes. The slot decision `SKIPPED_FULL` / `STANDING_FULL` belonged to the limit of open work per
  conversation and is no longer made.
- Fairness between interactive and background work is robotelos/robotelos#772.

### 7. Only the owner sees the goals

A goal, its state and its history are visible to its owner only. An operator of the account sees it only with the owner's consent,
through audited tools. Another participant of the same conversation sees nothing of it: no state event, no list, no "someone else's
work" line (`Others`). In a conversation with more than the owner, the agent speaks about a goal only in answer to the owner.

One exception until group principals exist (robotelos/robotelos#1076): for an agent shared by a team, the members of the team
conversation see the work in that conversation as ADR 0050 decided (owner's choice, 2026-12-29). Steering stays with the owner. A
personal assistant has no such exception.

### 8. Placement and rollout follow the owner

- **Placement.** Goals, goal events, runs, Operations, standing goals and their slots are colocated by account and owner. The
  conversation journal stays colocated by conversation. A step that reads both reads the owner's shard and appends to the conversation.
  This amends DR-003 / SOL-008 (proposed) for goal data.
- **Rollout.** A goal run's release split is stable per owner (the instance cohort of ADR 0063), so all goals of one owner run on the
  same release. The admitter takes the owner instead of the conversation. A run records its release when it is admitted and its answer
  and revision runs carry it on, so one request is never read under one release and planned under another. Goals and standing goals of
  every agent then move to the eligible release at safe points, as ADR 0063 decision 1 says for personal agents (owner's choice,
  2026-12-29: the reasons, bug and security fixes, hold for every agent whose work runs long); a short conversation of an ordinary agent
  may finish on its release. A conversation with exactly one principal uses the owner's cohort for its chat; a conversation with several
  keeps today's per-conversation split for its chat.

### 9. Retention and erasure are per owner

A goal outlives the segments of the conversations it was discussed in. Segment rollover (ADR 0004) copies nothing of a goal and never
ends one.

- **Retention.** An open goal is kept while it is open. An ended goal, its runs, events, Operations and commands are kept for a
  retention period after it ended, set per environment like the segment lifetime of ADR 0004, then purged by a job.
- **Access and erasure.** ADR 0004's subject index gains the owner principal and names the kinds of rows it covers (goals, runs,
  standing goals, Operations), so access, export and erasure find them without walking conversations.
- The instance row and its stream stay while the owner has open goals; when the stream's conversation expires without a successor,
  the next report makes a new stream conversation instead of losing the report.
- Erasure per owner is its own issue: it depends on the subject index of ADR 0004, which is not built yet.
- An erased owner's open goals are ended first by the abandon path. An Operation whose outcome is unknown is looked up first; the
  erasure waits for that lookup, so nothing is left in flight and nothing is sent again.

### 10. Migration

- A migration adds the owner columns to runs, goals, standing goals, standing slots, goal events, Operations, waits and commands, and
  an index on account and owner.
- Runs are filled from their request: account, agent, `Origin.Principal`, and the data plane's environment. Goals through the run that
  made them (`runs.goal_id`), standing goals from the run that made them, and the other tables from their run, goal or standing goal.
  The fallback owner `conversation/<id>` that standing goals use today goes.
- A row with no subject (work started before subjects were recorded) is left without an owner. It finishes under today's
  per-conversation rules, and nothing new is added to it. Once no such row is open, the old path is removed.
- Row-level security adds the owner check for the application role on every table above. The application sets `robotelos.principal` per
  transaction from the verified sender, as it sets `robotelos.account_id`. The policy is `owner_principal = robotelos.principal`, or,
  for a row with no owner, today's rule. The engine role keeps its account-wide access; operator access, with the owner's consent, goes
  through a separate, audited role.

## Consequences

- A goal set on any channel is found, steered and reported on every channel of its owner, for every agent.
- Standing goals and goals that wait for the world have a place to report even when no conversation is open.
- A person brings their assistant into a call; the friend is heard, but cannot book or cancel anything.
- The cap of five goes. A runaway is stopped by budget and background class, not by a count per stream.
- Every query of the engine and the goal agent that uses `conversation_id` to find work changes to the owner. That is the main cost.
- Two stores to read in one step when they sit on different shards, once the data plane is sharded.

## Alternatives considered

- **Keep the conversation as the key, add the owner as a filter.** Cheaper, but a goal stays lost when it is asked about from another
  conversation, and work without a conversation has no home. Rejected.
- **Owner only for personal agents; ordinary agents keep the conversation.** The first draft of this ADR. The owner rejected it: an
  agent shared by a family, or any agent with standing goals, needs the same home.
- **Owner as a bare principal, without agent and environment.** Then two agents of the same person would see each other's goals, and
  staging would see production. Rejected; ADR 0063 already made the instance the identity.

## Open questions

- Who may steer a goal of a group principal, and how roles are recorded: the group principal issue.
