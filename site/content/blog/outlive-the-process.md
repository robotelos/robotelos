---
title: "Your AI agent should outlive its process"
description: "What robots, game characters and a dinner booking taught me about building agents people can trust."
date: 2026-11-30
author: "Robert Winkler"
params:
  kicker: "Why Robotelos exists"
  mascot: "restart"
  read_next:
    - { label: "An unanswered request is not a failed one", url: "blog/unknown-is-not-failed/" }
    - { label: "Read the execution model", url: "docs/concepts/execution-model/" }
    - { label: "Run the quickstart", url: "docs/getting-started/quickstart/" }
---

It is a little before six. You are on the phone with a friend, and an AI concierge is on the call.

"Concierge, can you get us a table for two at seven?"

"I'll take care of that."

The call sounds the same as before, but something important has changed. The concierge has agreed to bring about an outcome in the world. From now on it owes you either a table or an honest account of why there isn't one.

I started building Robotelos because of that moment. I have spent more than seventeen years designing distributed systems and cloud services. When I began working on voice and customer-service agents, I kept running into the same problem. The hard part was not getting a good answer from a model. It was everything that happens after the agent has acted.

An agent that books a table for someone deserves the same care as any other system that handles real work. In my view it deserves more, because a person is waiting on the other end of the call.

This article is the short version of that argument. It is the first in a series, and each part takes one idea further. The series draws on my book *Building Reliable and Durable AI Agents*.

## A good answer is not enough once the agent has acted

The concierge sends your approved table request to the restaurant. At 6:05 a new release of the concierge goes live, and the worker that sent the request stops. At 6:06 the restaurant's reply arrives at an address nobody is listening on. You hang up, put your coat on and call back: "Are we all set for seven?"

{{< diagram name="lost-reply" caption="The restaurant booked the table. The reply was lost, and so was the worker that was waiting for it." >}}

The conversation shows that you approved the table and that the concierge tried to book it. It cannot show whether the restaurant created a reservation. A better prompt does not help, because no wording of the question supplies a fact the agent does not have. The obvious fix, sending the request again, might leave you with two tables.

The right answer sounds like this: "Your taxi is booked, and I have the operator's confirmation. I sent the table request you approved, but the restaurant hasn't confirmed it yet. I'm checking before I book anywhere else, and I haven't told Maria."

Giving that answer reliably is a distributed systems problem, not a language problem.

## What robots and game characters already know

Robotics and game AI have long built systems that pursue an outcome while the world around them changes. A warehouse robot carrying your parcel finds its aisle blocked and takes another one. A game character escorting you through a gate that suddenly shuts leads you through a side passage, or waits nearby until the gate opens.

Both keep three things apart: the outcome you want, the route to it, and what has already happened. The route can change. The outcome and the history stay.

{{< diagram name="robotics-analogy" caption="A mission, a route and a control loop. The same split works for an agent." >}}

The techniques behind this are mature. Robot executives select a goal, commit to a plan and monitor it while it runs. Behavior Trees re-check the situation on every tick and fall back to the next option when one fails. Planners such as goal-oriented action planning and hierarchical task networks choose or reuse procedures instead of improvising every step.

These ideas map well onto agents. A Goal Manager can track the table, the taxi and the message to Maria as three separate goals. A planner can reuse a known procedure for replacing a booking. A Behavior Tree can hold Maria's message until the table is confirmed, while the taxi goes ahead because it only needs an address.

## Where the analogy stops

A robot that sets a cup on a table can look through its own camera. A game character can read the game's state. A concierge has no camera inside the restaurant. Only the restaurant's reply tells it that the table exists, and only after the agent has checked where the reply came from, which request it refers to and whether the details match.

The agent also has to wait for a person's consent, sometimes for hours. And it has to keep going after the process running it restarts.

That is what an agent platform has to supply around the clever parts.

## What a replacement worker needs

At 6:05 the replacement worker starts with nothing in memory. It needs three kinds of information, and they change for different reasons.

{{< diagram name="three-records" caption="What you agreed, what was sent and where the work is. One database can hold all three. They still change for different reasons." >}}

What you agreed changes when you change your mind, and only then. Where the machinery is changes constantly, and none of it is your concern unless something goes wrong. Between the two sits a record of every request sent to the outside world: what was asked, under which key, with what outcome and which evidence. Only the engine knows what was sent, so the engine writes it.

When you switch to German food, the goal changes and the time, party size and budget carry over. When the worker restarts, the goal does not change at all, and the other two records must be recovered exactly.

## Five rules I carried into Robotelos

**Record before acting.** Every external action is recorded, together with its approval, before it is sent, under a key that stays the same across attempts. A replacement worker rebuilds from that record instead of asking the model again and hoping for the same plan.

**An unanswered request is unknown, not failed.** When a reply is lost, the outcome is unknown until evidence settles it. Recovery asks the provider what happened to the original request. Sending it again is safe only when the provider recognizes the key. [Part two](/blog/unknown-is-not-failed/) covers this rule.

**Fence off the old worker.** A worker whose turn has ended must not commit anything. Each claim carries an epoch, and a decision commits only if nothing changed underneath it. See [part four](/blog/fence-the-old-worker/).

**Waiting is work.** An approval that arrives tomorrow is part of the job. Every wait is recorded with a way to end, and none of them holds a process.

**Undo is a new action.** Cancelling the taxi does not restore the past. It needs its own permission, its own key and its own evidence, which is why irreversible steps belong at the end of a plan. See [part three](/blog/undo-is-a-new-action/).

## How Robotelos does it

The rules are easy to agree with and easy to get wrong in code, so here is what they look like in the engine. The excerpts are trimmed from the repository: the [migration](https://github.com/robotelos/robotelos/blob/main/db/migrations/20261113130000_goals_and_engine.sql) that creates the tables, the [engine](https://github.com/robotelos/robotelos/blob/main/runtime/internal/engine/engine.go) and its [fault tests](https://github.com/robotelos/robotelos/blob/main/runtime/internal/scenarios/fault_test.go). The engine is PostgreSQL and a few workers. There is no separate workflow system.

The dinner maps onto one *run*: the engine's record of one piece of accepted work. The table booking is a capability called `restaurant.reserve`, the taxi is `taxi.book`, and each call to one of them is an *operation* in a ledger.

### Record before acting: the operation ledger

Every effect gets a row before anything is sent. The state starts as `AUTHORIZED`, which means "intended, not yet sent":

```sql
CREATE TABLE robotelos_engine_operations (
    run_id           text NOT NULL,
    op_key           text NOT NULL,   -- m<k> for a model call, c/<8 hex of the step identity>/<step key> for a capability
    requested_digest text NOT NULL,   -- what was asked; the replay match
    idempotency_key  text NOT NULL,   -- sent to the provider on every attempt
    state            text NOT NULL CHECK (state IN
        ('AUTHORIZED', 'DISPATCHING', 'SUCCEEDED', 'FAILED', 'UNKNOWN')),
    attempt          integer NOT NULL DEFAULT 0,
    dispatch_epoch   bigint  NOT NULL DEFAULT 0,  -- the epoch that last dispatched it
    result           json,
    PRIMARY KEY (run_id, op_key)
);
```

The row is written in the same transaction as the decision that creates it, with `ON CONFLICT DO NOTHING`, so writing the intent twice changes nothing. The idempotency key is the run id and the operation key joined by a slash, and it never changes between attempts. The operation key is derived from what the step does: its key, its capability, the capability's version and a hash of its input. It is not derived from the plan around it. When you say "German instead", a step that stays the same finds its row in the ledger and is not sent again. A step whose input changed is another step with a new key, which is the rule from [part two](/blog/unknown-is-not-failed/).

Sending is two more database writes around one call:

1. A commit, fenced by the epoch, moves the row from `AUTHORIZED` to `DISPATCHING` and counts the attempt. If another worker took the run, this commit fails and nothing is sent.
2. The provider is called with the idempotency key.
3. The result is recorded and the row moves to `SUCCEEDED`, `FAILED` or `UNKNOWN`.

A worker that dies between steps 1 and 3 leaves a row in `DISPATCHING`. That is the signature of "I may have sent it". Nobody has to remember anything, because the row says so.

### Unknown is a state, and a ladder out of it

When a worker with a newer epoch finds an operation in `DISPATCHING`, it does not assume anything. A model call has no effect on the world, so it is simply asked again. A capability call may have taken effect, so the row becomes `UNKNOWN` and the engine reconciles it, in this order:

1. **Ask the provider.** If the provider has a record under the idempotency key, that record is the result, and the row becomes `SUCCEEDED` or `FAILED` from the evidence.
2. **No evidence, and the capability is declared retry-safe.** The row goes back to `AUTHORIZED` and is sent again under the same key.
3. **No evidence, and not retry-safe.** The engine stops the run with the reason `unknown_outcome` and leaves the decision to a person. It does not guess.

Retry safety and the meaning of success are properties of the capability, declared next to its input schema. This is the table booking:

```go
func restaurantReserve() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: "restaurant.reserve", Version: "1",
		InputSchema: /* date, time, party_size, restaurant_name; additionalProperties: false */,
		Outputs:     []string{"status", "reservation_id"},
		RetrySafe:   true,
		Kind:        taskplanner.KindAction,
		Outcome:     &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"confirmed"`)},
	}
}
```

`Outcome` says that the result counts as the promised effect only when `status` equals `"confirmed"`. A reply that is merely well-formed does not release the message to Maria. Adapters that implement the typed outcome interface return evidence instead of a bare error, and the engine is strict about it. Applied evidence wins over a transport error that arrived with it. A malformed or ambiguous outcome never claims success. It becomes `UNKNOWN`.

### Fence off the old worker: epochs, leases and one locked row

A worker claims a run by incrementing its epoch. The lease is judged by the database clock, so workers do not need synchronized clocks. `SKIP LOCKED` lets several workers poll the same table without blocking each other. Simplified:

```sql
UPDATE robotelos_engine_runs
SET epoch = epoch + 1, owner = $1, lease_until = now() + make_interval(secs => $2)
WHERE run_id = (
    SELECT run_id FROM robotelos_engine_runs
    WHERE status = 'RUNNING'
      AND wake_at <= now()
      AND (lease_until IS NULL OR lease_until < now())
    ORDER BY wake_at LIMIT 1
    FOR UPDATE SKIP LOCKED)
RETURNING run_id, epoch;
```

Every write the engine makes goes through one commit function. It locks the run row and compares three numbers with the ones the worker read:

```go
SELECT epoch, progress_version, fact_seq
  FROM robotelos_engine_runs WHERE run_id = $1 FOR UPDATE

if epoch != st.Epoch { return errFenced }   // this worker no longer owns the run
if decision && (progress != st.Progress || facts != st.FactSeq) {
	return errStale                          // the world changed; decide again
}
```

`errFenced` means the worker's turn is over and it walks away. `errStale` means the worker still owns the run, but a fact arrived after it started thinking, so it reads the state again and decides again. This is the difference between **decisions and facts**. A decision is fenced and checked against the facts it was based on. A fact, such as "the restaurant replied", is always recorded, against the attempt that produced it, and it increments `fact_seq`. That is why the genuine receipt carried by an old worker is not thrown away.

### Waiting is work: wake times and approvals

When a worker has nothing left to do, it releases the run and writes `wake_at`. If it recorded facts since its last read, the run wakes at once. Otherwise it wakes when the earliest open wait expires. A wait is a row in `robotelos_engine_waits`, of kind `INPUT` (a question) or `APPROVAL`, with its own expiry. No process sleeps for it. The run can sit in the database for as long as the wait lasts, and any worker can pick it up.

An approval is bound to what the person saw. Its *fingerprint* is the step's identity: the step, its exact input and the version of the capability, and nothing of the plan around it. In the migration's own words, a yes for another fingerprint is no yes. If the taxi fare changes from 18 to 22, the step's input changed, so the old approval no longer speaks for it and the person is asked again. If only something else in the plan was revised, the answered question is not asked a second time. A conversation has at most one open approval at a time, which the schema enforces with a unique index.

### Undo and stop are recorded work

When a person says "forget dinner", the application records an `ABANDON` command, and the engine decides what it means. It stops starting new steps. A result that arrives afterwards is still written to the ledger, because the effect did happen, but it changes no fact of the goal. A run that paused because it could not tell whether an effect happened can then be finished, and the person is told what stayed in place.

### How we test it

The tests do not mock the problem away. They kill processes.

- `TestEngineProcessKilledAfterTheProviderActed` starts an engine as a separate process against a test restaurant, waits until the booking has taken effect, and kills the process with `SIGKILL` before it records the result. Nothing survives in memory, and the row is `DISPATCHING`. A second engine takes the run when the lease expires and resolves it from the provider's evidence. The test asserts that the restaurant has exactly one booking and that it was called exactly once.
- `TestEngineFrozenPastItsLeaseIsFenced` is the stalled worker from [part four](/blog/fence-the-old-worker/). One engine sends the booking and crashes. A second takes over, asks for evidence and freezes at the moment between reading and committing. A third takes the run and finishes it. When the frozen engine wakes with a decision computed under an old epoch, the fence refuses it. The restaurant was called twice (the first epoch, and the retry under the same key) and not three times.
- Hooks named `AfterIntent` and `AfterDispatch` let a test stop the engine between "the intent is committed" and "the provider was called", or between "the provider was called" and "the result is recorded". Those are the two gaps that a recovery design has to survive.

One of these tests needs `SIGSTOP`, so it is skipped on Windows. The engine is still young. [What you can use today](/platform/#maturity) says which parts are ready and which are experimental.

## Durability is not correctness

Durable execution has a limit worth stating plainly. If the concierge heard "eleven" when you said "seven", every mechanism above will faithfully protect a table for eleven. Durability keeps accepted work alive. It cannot make a wrong plan right.

That is why Robotelos separates proposing from acting. A model interprets the request and proposes a plan. Code checks that the dates, times and values come from what you actually said, compiles the plan, and checks permission at the moment of each action. [Part five](/blog/models-propose-code-decides/) explains why.

Use AI where intelligence is needed. Use software where it already knows what to do.

## A hypothesis, not a verdict

I don't assume the structured approach always wins. In a ReAct loop the model chooses each step. It is flexible and needs little up front, and given the same protections (the same approvals, the same records, the same recovery) it may be all a service needs. For a simple domain, a fixed workflow may be enough.

So Robotelos is designed to run both strategies on the same foundation and compare them on the same work: how often each finishes with a verified result, what unintended effects it causes, how it recovers, how fast it is and how much repair it needs. The goal-oriented strategy runs today as an experimental feature. The ReAct strategy comes next. [Part six](/blog/smallest-strategy-that-works/) shows how to choose.

## Where this leads

Robotelos is the platform I wanted when I started: durable execution, goal-oriented orchestration, real-time interaction on every device and declarative operations, in one open foundation you can run yourself.

This article draws on my book *Building Reliable and Durable AI Agents: Goal Managers, Task Planners and Behavior Trees for LLM-Based Multi-Agent Systems*.

## The series

1. Your AI agent should outlive its process (this article)
2. [An unanswered request is not a failed one](/blog/unknown-is-not-failed/)
3. [Undo is a new action](/blog/undo-is-a-new-action/)
4. [The old worker is still running](/blog/fence-the-old-worker/)
5. [Let the model propose and let code decide](/blog/models-propose-code-decides/)
6. [Choose the smallest strategy that works](/blog/smallest-strategy-that-works/)
