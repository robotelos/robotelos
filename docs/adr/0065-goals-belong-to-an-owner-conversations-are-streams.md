# ADR 0065: Goals belong to an owner; conversations are streams

- **Status:** Proposed, 2026-12-29 (robotelos/robotelos#594). The owner set the principle on 2026-12-29: goals belong to an owner for
  every agent, never to a conversation; a conversation is only an input and output stream, or the agent cannot work on its goals when
  nobody is talking.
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
  - the owner decision D2 of 2026-11-25 (`REACT-STRATEGY-PLAN.md`): waiting runs counted toward a limit of five open runs; there is no
    such limit any more (decision 6);
  - `DESIGN-MULTI-GOAL.md` (several goals "in one conversation", the cap of five), `ROBOTELOS-AGENT-ARCHITECTURE.md` section 12 item 11,
    `design-superseding-capabilities.md` (`MaxOpenGoals`);
  - ADR 0052, open question on the cap: answered by decision 6;
  - ADR 0018 decision 16, for goal runs: the split is stable per owner, not per conversation (decision 8);
  - ADR 0004: goals, runs, standing goals and Operations are kept and erased per owner, not with a conversation's segments (decision 9);
  - DR-003 / SOL-008 (proposed): goal data is colocated by owner, the conversation journal by conversation (decision 8);
  - requirements FR-036 (a repeated request is found per owner across channels), FR-100 (no lock after five stops), FR-127 and FR-128
    (goals with a handle, not "activities"), and SOL-016 (the open question on the cap is closed).
- **Evidence:** the code on `main` at cc753e3a, read on 2026-12-29, not run: `db/migrations/20261113130000_goals_and_engine.sql` and
  `20261219100000_standing_goals.sql` (goals, runs and standing goals carry `account_id` and `conversation_id`, no owner),
  `runtime/dataplane/engine/submit.go` (`MaxOpenGoals = 5`, the count and the lineage lookup by `conversation_id`),
  `engine/standing.go:610` (the same cap for standing goals), `engine/starter.go` (`requireStarter`: only the principal in the request's
  `Origin.Subject` may steer a run), `engine/goalview.go` (`Others`: goals of other principals in the same conversation),
  `db/migrations/20270117100000_assistant_instances.sql` (instance key account, environment, agent, principal).

## Context

Today a goal is found through the conversation it started in. The engine counts, lists and resolves work by `conversation_id` (or the
lineage of its segments). The person who asked appears only inside the run's request (`Origin.Subject`), where `requireStarter` checks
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
- An instance row exists for a personal agent today. For an ordinary agent the owner is the same four values, stored on the goal; it
  needs no primary conversation.

### 2. A principal is a person now, and a group later

The principal of an owner is a verified person today. A group principal, such as a family with roles, is its own issue: until it
exists, the owner of a goal started in a group conversation is the person who asked. When group principals exist, an agent shared with
a group may own goals as that group, and the group's roles say who may steer them.

A turn with no verified principal (a gateway caller with no subject) starts no work that lives on: the engine refuses to admit a goal
without an owner, as it refuses one without an account. Anonymous chat that only answers is unchanged.

### 3. Only the owner instructs

Only the owner's words steer the owner's goals: start, change, pause, resume, stop, and every yes. In a call or a group conversation,
what other participants say is information the agent may use (a friend says "seven is fine"), never an instruction or an approval for
the owner's goals. The existing starter rule (`requireStarter`) becomes an owner rule: the speaker's verified principal must be the
goal's owner. A spoken yes is bound to the owner only.

The agent may answer in a call or a group, and the others hear the answer. That is the owner's choice when they bring the agent in.

### 4. Goals are found by owner, across every conversation

Listing, resolving ("the dinner"), counting and finding a repeated request all read the owner's goals, in every conversation and
channel of that owner. A request that repeats one of the owner's open goals is the same goal whether it came by phone or by app.

### 5. Reports go to where the owner is

A report, a question or a result goes to the origin conversation's head segment while the owner is still a member of it. When the owner
is not (the call ended, the group was left), it goes to the owner's own stream: the primary conversation of a personal assistant (ADR
0063), and for an ordinary agent the owner's direct conversation with it, created if needed. Delivery to devices that are offline is
robotelos/robotelos#595. A report in a conversation with others says only what the owner would say aloud there (decision 7).

### 6. No limit on open goals

`MaxOpenGoals` and the refusal `ErrTooManyGoals` go, for goals and for standing goals. Cost and fairness are bounded where they belong:
the budget of robotelos/robotelos#771 and the background class of robotelos/robotelos#772. A person can have as much open work as their
budget allows.

### 7. Only the owner sees the goals

A goal, its state and its history are visible to its owner only, and to an operator of the account through audited tools. Another
participant of the same conversation sees nothing of it: no state event, no list, no "someone else's work" line (`Others`). In a
conversation with more than the owner, the agent speaks about a goal only in answer to the owner.

### 8. Placement and rollout follow the owner

- **Placement.** Goals, goal events, runs, Operations, standing goals and their slots are colocated by account and owner. The
  conversation journal stays colocated by conversation. A step that reads both reads the owner's shard and appends to the conversation.
  This amends DR-003 / SOL-008 (proposed) for goal data.
- **Rollout.** A goal run's release split is stable per owner (the instance cohort of ADR 0063), so all goals of one owner run on the
  same release. A conversation with exactly one principal uses the same cohort for its chat; a conversation with several keeps today's
  per-conversation split for its chat, while each goal run still follows its owner.

### 9. Retention and erasure are per owner

A goal outlives the segments of the conversations it was discussed in. Segment rollover (ADR 0004) copies nothing of a goal and never
ends one. Goals, runs, standing goals and Operations are kept and erased with their owner: the subject index of ADR 0004 maps the owner's
principal to them, so access, export and erasure find them without walking conversations. An erased owner's open goals are ended first,
by the existing abandon path, so no Operation is left in flight.

### 10. Migration

- A migration adds the owner (environment, agent, principal; the account is already there) to goals, runs and standing goals, and an
  index on account and owner.
- Rows are filled from the run's request: account, agent, `Origin.Subject`, and the environment of the data plane. A standing goal takes
  the owner of the run that made it.
- A row with no subject (work started before subjects were recorded) is left without an owner. It finishes under today's
  per-conversation rules, and nothing new is added to it. Once no such row is open, the old path is removed.
- Row-level security adds the owner check for the application role: the session's principal must match. The engine role keeps its
  account-wide access.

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
- Whether an account operator may see goal state without the owner's consent beyond audited support tools.
