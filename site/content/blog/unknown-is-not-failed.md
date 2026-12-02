---
title: "An unanswered request is not a failed one"
description: "When a reply is lost, the honest status is unknown. How an agent recovers without booking two tables."
date: 2026-12-02
author: "Robert Winkler"
params:
  kicker: "Durable execution · part 2"
  mascot: "lost"
  read_next:
    - { label: "Undo is a new action", url: "blog/undo-is-a-new-action/" }
    - { label: "Read the execution model", url: "docs/concepts/execution-model/" }
    - { label: "Start from the first article", url: "blog/outlive-the-process/" }
---

Your concierge sent the table request to Piazza Verde at 5:58. It is now 6:05, the worker that sent the request is gone, and nothing has come back. Your friend asks whether to meet you at the restaurant.

What should the concierge believe?

Most retry code has two answers: it worked or it failed. This request has a third state that the code usually has no name for. The request went out, and the concierge cannot tell whether the restaurant acted on it. The outcome is **unknown**.

## Two crashes that look the same

Look at what the concierge saved before it called: the request, its operation key T-17 and the fact that it may have been sent. Now take two versions of the evening.

In the first, the worker stopped just before it called the restaurant. The restaurant has no reservation. In the second, the restaurant booked the table and the worker stopped before it saved the receipt.

{{< diagram name="lost-reply" caption="The second version of the evening: the table is booked, and nobody who knows is listening." >}}

The saved records are identical in both. Sending the request again might help in the first case and leaves you with two tables in the second. Nothing in the concierge's own records can tell the cases apart. Only the restaurant knows, which is why the first rule of recovery is to ask about the original request and not to send a new one.

A deadline does not help either. The deadline that passed at 5:59 says something about the concierge's patience. It says nothing about what the restaurant did.

## Four answers, four things to say

I use four outcomes, and each one lets the concierge say something different. The names are from the book. They are not a standard.

{{< diagram name="evidence-to-reply" caption="The reply follows the evidence, not the timer. Only a matching receipt lets the concierge say the table is booked." >}}

- **Applied.** A final receipt arrives and it matches the request you approved. The concierge can say the table is booked, and Maria's message can go out.
- **Pending.** The restaurant says it is working on the request. "Still processing" is true, and the deadline moves.
- **Not applied.** The restaurant closes the request in a way that means no booking was made, and the evidence covers every earlier attempt. Only now may the concierge consider another table.
- **Unknown.** Nothing settles it. "I'm checking whether you have a table" is still an honest answer.

The hard case is the last one. A lookup that finds nothing may mean the request never arrived. It may also mean it arrived and has not reached the system the lookup searches. Treating "nothing found" as "not booked" is the shortest path to two tables. The safer path is to keep checking until a deadline, tell you the table is unconfirmed and book nothing else, and then ask you.

## The key belongs to the request, not to the attempt

To ask about a request, the concierge needs a label that both sides recognize. That is the operation key. Payment services have used this idea for years: the client creates one key per request it means to make once, reuses it on every retry, and the server returns the stored result when it sees the key again.

Two details matter for agents:

- A resend of T-17 is a second attempt under the same key. A new key would tell the restaurant it is a new request.
- A changed request is a new request. If you switch to German food, the German restaurant gets a new key, and the Italian table still has an outcome to settle.

## Whether to resend depends on the provider

A retry loop that eventually succeeds hides the uncertainty. It tells you the last attempt worked, not what the earlier ones did. Whether a resend is safe is a property of the provider's contract, so I write it down as a table and let every retry follow it.

{{< diagram name="resend-decision" caption="After a lost reply, the provider's contract decides whether the concierge resends, looks first or waits." >}}

A lookup counts as reliable only when it is guaranteed to show any request of yours that the provider has accepted, and when its evidence covers every earlier attempt. Without both, "nothing found" belongs in the third row. Even with both, a request still on its way can arrive just after the lookup reported it absent.

The third row costs something real. You may have to change your evening plans while the booking is still unclear. That is the trade-off, and I think it is the right one. A concierge that waits and tells you so is better than one that books twice and says everything is fine.

## What this takes in the engine

None of this needs a clever model. It needs the request recorded before it is sent, an outcome field that can say "unknown", and a recovery step that asks the provider about the original request. In Robotelos an effect whose outcome is not known is recorded as `UNKNOWN`. It resolves only by evidence, and while it is open the execution waits instead of completing. The [execution model](/docs/concepts/execution-model/) describes the states, and the first article shows the [ledger, the reconcile order and the tests](/blog/outlive-the-process/#how-robotelos-does-it) in code.

I won't claim exactly-once effects. The most a sender can do is deliver at least once and make a repeat harmless where it controls the receiver. At a restaurant or a taxi operator, it does not. Only the provider's own contract says what a second request does, which is why the rule above starts with that contract.

The next article is about the other half of recovery: what to do when you have to take something back. [Undo is a new action](/blog/undo-is-a-new-action/).
