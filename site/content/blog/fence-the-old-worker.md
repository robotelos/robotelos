---
title: "How to stop a stalled worker from acting on old news"
description: "A stalled worker looks exactly like a dead one. Epochs and one locked row keep it from sending a decision that is no longer true."
date: 2026-12-02
author: "Robert Winkler"
params:
  kicker: "Durable execution"
  mascot: "shield"
  read_next:
    - { label: "A lost reply is not a failed request", url: "blog/unknown-is-not-failed/" }
    - { label: "Read the execution model", url: "docs/concepts/execution-model/" }
    - { label: "Start from the overview", url: "blog/outlive-the-process/" }
---

A worker is running your agent's booking. It stops responding. Is it dead, or only slow? From the outside you cannot tell. If you hand the work to a replacement and the old worker wakes up later, you now have two workers who both believe the work is theirs.

This article is about that situation: how Robotelos makes sure the old worker cannot send anything, and why a timeout alone does not do it. It assumes you know what a database lease is. Terms from Robotelos are explained as they come: a *run* is the engine's record of one piece of accepted work, and a *worker* is a process that advances runs.

## The stale decision

The system gives every worker a time limit on its turn, a lease. When it runs out, another worker takes the run. Now replay the evening. Just before it stalled, the old worker decided to resend a table request that had timed out. At 6:08 you tell the agent you want German food instead, and a new worker records that. At 6:10 the old worker wakes up and carries out its decision, which was based on an evening that stopped being true two minutes ago. If the first request never arrived, the resend books an Italian table you no longer want.

A lease does not prevent this. The old worker does not know its lease ended, because it is stalled. Checking the clock before sending is not enough either, because it can stall again between the check and the send. The check has to be part of the write.

{{< diagram name="fencing-sequence" caption="The old worker wakes with epoch 1. The database already knows about epoch 2 and refuses the write." >}}

## Epochs: a number that only goes up

Each time a worker claims a run, the run's epoch increases by one, and every write the worker makes must carry the epoch it was given. A write with an older epoch is refused. Robotelos claims runs with one statement. The lease is judged by the database clock, so workers do not need synchronized clocks, and `SKIP LOCKED` lets several workers poll the same table without blocking each other:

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

Read it from the inside out:

- The inner query picks one run that is `RUNNING`, whose wake time has come, and whose lease is empty or already over. The clock is the database's own clock.
- `FOR UPDATE SKIP LOCKED` locks that row, and a worker that finds it locked skips to the next one instead of waiting.
- The outer update raises the epoch by one, records the new owner and sets a new lease end.
- It returns the run and the new epoch, which is the number every later write must carry.

(The real query also claims runs that have a pending command, such as a request to stop.) Every change to a run then goes through one commit step. It locks the run's row and compares three numbers with the ones the worker read when it started. The *progress counter* goes up every time a decision about the run is committed. The *fact counter* goes up every time something that happened outside is recorded, such as a receipt.

1. **The epoch.** If it differs, this worker no longer owns the run. The commit is refused as *fenced*, and the worker walks away.
2. **The progress counter,** for decisions only. If it moved, something else already advanced the run.
3. **The fact counter,** for decisions only. If it moved, a new fact arrived after the worker started thinking. The commit is refused as *stale*.

Because the lock and the comparison happen in one transaction, there is no gap between the check and the write.

## Decisions are fenced, facts are not

Two different refusals come out of that step. *Fenced* means the worker's turn is over, and it walks away. *Stale* means the worker still owns the run, but a fact arrived after it started thinking, so it reads the state again and decides again.

This is the difference between a *decision* and a *fact*. A decision, such as "resend the request", is fenced and checked against the facts it was based on. A fact, such as "the restaurant replied", is always recorded, against the attempt that produced it, and it increases the fact counter. That is why a genuine receipt carried by an old worker is not thrown away. Ownership says who may decide. A verified receipt says what happened outside the system.

Sending is protected too. Before any provider call, the operation moves to `DISPATCHING` in a commit fenced by the epoch. A stale worker's first step at 6:10 is that write, it is refused, and nothing leaves the process.

## How we test it

One test reproduces the evening in these steps:

1. One engine sends the booking and then crashes.
2. A second engine takes over, asks the restaurant for evidence, and is frozen at the moment between reading the answer and committing its decision.
3. A third engine takes the run and finishes it.
4. The frozen engine wakes up holding a decision made under an old epoch and tries to commit it. The database refuses it.
5. The test checks that the restaurant was called twice, once for the first epoch and once for the retry under the same key, and not three times, and that the finished operation stays finished.

A second test freezes a real process with `SIGSTOP`, resumes it later and checks that it changes nothing. That one needs Linux or macOS and is skipped on Windows.

## What fencing does not do

- **It narrows the window and does not close it.** A worker can pass the check, record its attempt and stall again before the request leaves, and a request already on its way cannot be called back. Only the provider can close that gap, by recognizing the key of a duplicate. That is why fencing and [idempotency keys](/blog/unknown-is-not-failed/) go together.
- **It does not prove the restored state is consistent.** Fencing checks who writes. It does not check that what the writer read belongs together. I count that as an open question.
- **It is not an upgrade story.** A new release can meet a run recorded by older code, and that is a separate problem. Robotelos pins the capability versions a plan was admitted against and verifies the plan's digest when it loads it, so a run finishes under the version it was accepted with.

## Takeaways

- Treat a stalled worker as alive until the store says otherwise.
- Put the ownership check inside the write, in the same transaction, not before it.
- Separate decisions, which must be fenced, from facts, which must be kept.
- Test it by freezing and killing processes. A mock cannot show you the gap.

The engine is experimental today. The [execution model](/docs/concepts/execution-model/) describes the guarantees it aims for.
