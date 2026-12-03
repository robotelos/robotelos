---
title: "Your AI agent should outlive its process"
description: "A dinner booking shows what breaks when an agent acts for you, and the five rules Robotelos follows so that it can still tell you the truth."
date: 2026-11-30
author: "Robert Winkler"
params:
  kicker: "Why Robotelos exists"
  mascot: "restart"
  read_next:
    - { label: "A lost reply is not a failed request", url: "blog/unknown-is-not-failed/" }
    - { label: "Read the execution model", url: "docs/concepts/execution-model/" }
    - { label: "Run the quickstart", url: "docs/getting-started/quickstart/" }
---

It is a little before six. You are on the phone with a friend, and an AI concierge is on the call.

"Concierge, can you get us a table for two at seven?"

"I'll take care of that."

The call sounds the same as before, but something important has changed. The concierge has agreed to bring about an outcome in the world. From now on it owes you either a table or an honest account of why there isn't one.

If you build agents that book, buy, switch or cancel things, this is the problem that decides whether people can trust them. It is not about getting a good answer from a model. It is about what happens after the agent has acted: the restart, the lost reply, the approval that arrives tomorrow. I have spent more than seventeen years designing distributed systems, and this article is the overview of how Robotelos handles it. Each rule below links to a deeper article with the code.

## What goes wrong after the agent has acted

The concierge sends your approved table request to the restaurant. At 6:05 a new release goes live and the worker that sent the request stops. At 6:06 the restaurant's reply arrives at an address nobody is listening on. You hang up, put your coat on and call back: "Are we all set for seven?"

{{< diagram name="lost-reply" caption="The restaurant booked the table. The reply was lost, and so was the worker that was waiting for it." >}}

The conversation shows that you approved the table and that the concierge tried to book it. It cannot show whether the restaurant created a reservation. A better prompt does not help, because no wording of the question supplies a fact the agent does not have. The obvious fix, sending the request again, might leave you with two tables.

The right answer sounds like this: "Your taxi is booked, and I have the operator's confirmation. I sent the table request you approved, but the restaurant hasn't confirmed it yet. I'm checking before I book anywhere else, and I haven't told Maria."

Giving that answer reliably is a distributed systems problem, not a language problem.

## Keep three things apart

Robotics and game AI have long built systems that pursue an outcome while the world changes. A warehouse robot finds its aisle blocked and takes another one. Both fields keep three things apart: the outcome you want, the route to it, and what has already happened. The route can change. The outcome and the history stay.

{{< diagram name="robotics-analogy" caption="A mission, a route and a control loop. The same split works for an agent." >}}

Robotelos uses the same split. A Goal Manager keeps what you want and when it counts as done. A Task Planner turns the goal into steps. A Behavior Tree runs the steps in order and reacts when one fails. Planners and trees are mature techniques, so the interesting part is what an agent platform must add around them.

A robot can look through its own camera to see whether the cup is on the table. A concierge has no camera inside the restaurant. Only the restaurant's reply says that the table exists, and only after the agent has checked which request the reply refers to and whether the details match. The agent also has to wait for a person's consent, sometimes for hours, and keep going after the process running it restarts.

## What a replacement worker needs

At 6:05 the replacement worker starts with nothing in memory. It rebuilds from three kinds of saved information, which change for different reasons.

{{< diagram name="three-records" caption="What you agreed, what was sent and where the work is. One database can hold all three." >}}

What you agreed changes when you change your mind, and only then. Where the machinery is changes constantly. Between them sits a record of every request sent to the outside world: what was asked, under which key, with what outcome. In Robotelos these are goals and their facts, the run, and the operation ledger, all in PostgreSQL. The worker reads them. It never asks the model to make the plan again, because a model may answer differently the second time.

## Five rules

**1. Record before acting.** Every external call is written to the ledger, under a key that never changes between attempts, before it is sent. The intent survives a crash, so a replacement worker knows a request may be in flight.

**2. An unanswered request is unknown, not failed.** The ledger has a state for "sent, outcome not known". Recovery asks the provider what happened to the original request, and resends only when the capability is declared safe to repeat. See [A lost reply is not a failed request](/blog/unknown-is-not-failed/).

**3. Fence off the old worker.** Each claim on a run takes a higher number, the epoch, and a write that carries an older number is refused. See [How to stop a stalled worker from acting on old news](/blog/fence-the-old-worker/).

**4. Waiting is work.** An approval that arrives tomorrow is a recorded wait with an expiry and an exact subject, and no process sleeps for it. See [Approvals that cannot go stale](/blog/approvals-that-cannot-go-stale/).

**5. Put the step nobody can undo last.** Cancelling a taxi does not restore the past, so a plan orders its steps by what can still be taken back, and a step waits for the recorded outcome of the one before. See [Do the step nobody can undo last](/blog/undo-is-a-new-action/).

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

Durable execution keeps accepted work alive. It cannot make a wrong plan right. If the concierge heard "eleven" when you said "seven", every mechanism above will faithfully protect a table for eleven. So Robotelos separates proposing from acting: a model proposes a plan, and code validates it, checks permission and compiles it. See [Let the model propose and let code decide](/blog/models-propose-code-decides/).

## A hypothesis, not a verdict

I don't assume the structured approach always wins. In a ReAct loop the model chooses each step. It is flexible and needs little up front, and with the same approvals, records and recovery it may be all a service needs. Robotelos is built to run both strategies on one foundation and compare them on the same work. How to choose is in [Choose the smallest strategy that works](/blog/smallest-strategy-that-works/).

The goal-oriented strategy and the engine are experimental today. [What you can use today](/platform/#maturity) says which parts are ready. This article draws on my book *Building Reliable and Durable AI Agents*.
