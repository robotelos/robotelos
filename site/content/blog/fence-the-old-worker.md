---
title: "The old worker is still running"
description: "A stalled worker looks exactly like a dead one. Leases and fencing epochs keep it from acting on a decision that is no longer true."
date: 2026-12-02
author: "Robert Winkler"
params:
  kicker: "Durable execution · part 4"
  mascot: "shield"
  read_next:
    - { label: "Let the model propose and let code decide", url: "blog/models-propose-code-decides/" }
    - { label: "Read the execution model", url: "docs/concepts/execution-model/" }
    - { label: "Start from the first article", url: "blog/outlive-the-process/" }
---

At 6:05 the release in the first article was a clean handover. The old worker stopped, and a new one took over.

Replay the same minute differently. The old worker does not stop. Its machine is overloaded, or its network link is cut, and it simply goes quiet. From the outside a stalled worker and a dead worker look the same.

## The stale decision

The system cannot tell which one it has, so it gives every worker a time limit on its turn. That limit is a **lease**. When the lease runs out, the work goes to a replacement.

Just before it stalled, the old worker made a decision: the table request timed out, so send it again under the same key. At 6:08 your friend calls you back and suggests German food, and you agree. The one-table rule now holds any new booking until Piazza Verde is settled.

At 6:10 the old worker wakes up and carries out its decision. It is working from a view of the evening that stopped being true two minutes ago. If the first request never arrived, the resend books an Italian table you no longer want.

## A number that only goes up

You cannot make stalls impossible, and you cannot make every decision safe to repeat. The practical answer is **fencing**. Each time the work changes hands, the new worker receives a higher number, often called a fencing token or epoch. The store refuses any write that carries an older number.

{{< diagram name="fencing-sequence" caption="The old worker wakes with epoch 1. The database already knows about epoch 2 and refuses the write." >}}

Fencing works because of the first rule in this series: record before acting. The old worker's first step at 6:10 is a write, because it must record "request sent, attempt 2" before it may send anything. That write is refused. The worker learns that its turn is over, and nothing goes out.

## What fencing does not do

I want to be precise about the limits, because this is where people overclaim.

**It narrows the window. It does not close it.** A worker can pass the check, record its attempt and stall again before the request leaves. A request already on its way when the work changes hands cannot be called back. Only the provider can close that gap, by recognizing the key of a duplicate or by accepting a cancellation.

**It governs who may decide, not what counts as evidence.** Suppose the old worker comes back carrying Piazza Verde's genuine receipt for the original request. That receipt still tells the truth about the table. The current worker should check it against the request and use it. Ownership says who may make a new decision. A verified receipt says what happened outside the system.

**A decision is bound to the facts it read.** The old worker decided in an evening where you still wanted Italian food. A decision made on facts that have since changed is made again, even by the current worker. Robotelos' [execution model](/docs/concepts/execution-model/) draws the same line: a decision commit checks the epoch, the progress version and the fact sequence it was based on, while a result from an earlier attempt is still recorded against its own operation.

**It does not prove the restored state is consistent.** A paper I cite in the book, a preprint and not peer reviewed, reports that a correctly restored checkpoint can resume an agent from states that never existed together. In my judgment fencing does not detect that, because it checks who writes, not whether what the writer read belongs together. I count that as an open question.

## The same idea at the version level

The release at 6:05 raises a related problem. Open work can meet a record the new release cannot read safely. If the new code would decide differently at a step the old code recorded, recovery quietly produces a state the old code never had.

There are three honest options. Open work finishes under the version recorded with it. It moves to the new rules through a checked handover that preserves the meaning of the request, your approval and how to verify the result. Or it stays unresolved with a stated reason, for someone to check. The third option beats failing the booking and discarding what the system knows.

The claim query, the epoch check and the tests that freeze and kill engine processes are shown [in code](/blog/outlive-the-process/#how-robotelos-does-it) in the first article.

## What to check in your own agent

- Does every worker turn have a lease, and does every write carry the number it was granted?
- Is the first step of any action a write that a stale worker would lose?
- Do you accept a genuine receipt from a worker whose turn has ended?
- What happens to open work when you ship a release?

Next: why the model should not be the one that decides. [Let the model propose and let code decide](/blog/models-propose-code-decides/).
