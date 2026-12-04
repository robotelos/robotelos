---
title: "Three devices, one conversation: keeping clients in step"
description: "A chat that runs on a phone, a laptop and a terminal drifts apart unless the protocol prevents it. How Robotelos uses one ordered journal, cursors and receipts so retries, reconnects and racing answers stay correct."
date: 2026-12-04
author: "Robert Winkler"
params:
  kicker: "Protocol"
  mascot: "juggle"
  read_next:
    - { label: "Approvals that cannot go stale", url: "blog/approvals-that-cannot-go-stale/" }
    - { label: "Read the delivery specification", url: "docs/specification/delivery/" }
    - { label: "Start from the overview", url: "blog/outlive-the-process/" }
---

You ask an agent for a table on your laptop. The agent asks for approval, and you answer on your phone while a terminal on a server is still open on the same conversation. The train goes into a tunnel in the middle of your tap.

Now three things must hold. All three screens must show the same conversation in the same order. Your tap must count once, even if the phone sends it twice. And the laptop, which tries to answer a moment later, must not overwrite what the phone did. Most chat code gets the first one right on a good day and the other two by accident. This article shows how the Robotelos conversation protocol makes all three follow from a few small rules, and which rules you must follow in your own client. It assumes you have written a client that reads a stream and sends requests, and nothing about Robotelos.

## Start with one source of truth

Drift between clients usually starts when each client, or the server, keeps its own copy of the conversation. Robotelos keeps none. Every change is written once to a journal, as an event with the next position. Each client holds a *view*, which is the journal reduced to what the client needs, plus a *cursor* that says how far it has read. A cursor is three values: which view it belongs to, a rebuild marker that changes if the journal is ever rebuilt (the protocol calls it the epoch, and it is unrelated to the run epoch in the post on stalled workers), and the sequence number of the last event applied.

Two clients that have applied the same positions have the same view. A client that was offline needs no special sync protocol: it asks for what came after its cursor. And nothing a client does can fork history, because a client only proposes a *command*. The server decides, and the decision is an event.

{{< diagram name="fanout" caption="The phone sends a command. Its receipt goes to the phone, and its events go to every subscriber, in journal order." >}}

## Make applying an event safe by construction

Events reach a client as *frames*, each carrying its own cursor. The rule for applying one has only three branches, and the server and the client use the same rule, so a test and a real client see the same state. Take a client whose cursor is at position 46:

1. **A frame at position 46 or lower arrives.** The client already has it. It ignores the frame and changes nothing. Redelivery is harmless, so you never deduplicate by hand.
2. **A frame at position 48 arrives.** Position 47 is missing. The client refuses to apply it and reports a gap. It never shows a conversation with a hole in it.
3. **A frame at position 47 arrives.** This is the only one it applies. A message goes onto the timeline, a changed state such as an open approval replaces the old state, and the cursor moves to 47.

Everything a reconnecting client needs follows from these three lines.

## Reconnect from the cursor

When the link drops, the client subscribes again with the cursor it saved. If the server can still serve that position, it sends the missing frames and then marks the client as caught up. If it cannot, it asks for a *resnapshot* with a reason, and the client discards its view and starts from a fresh snapshot instead of receiving a gap.

{{< diagram name="reconnect-flow" caption="A client that falls behind resumes from its cursor. When the cursor can no longer be served, it subscribes again from a snapshot." >}}

The reasons are explicit. The cursor may be older than the server keeps, the journal may have been rebuilt (a new epoch), or the person may have been removed from the conversation, in which case the stream simply ends for them. A client library does the bookkeeping: after every batch it saves its view, and on a gap or a resnapshot it throws the position away and starts over.

A slow client is handled the same way. Its queue is bounded. When it overflows, the client stops reading and resumes later from its last checkpoint, and the server has kept the events, so nothing is lost. We test this by subscribing a client with a queue of four places, sending twenty messages and the twenty replies to them, and not reading anything. The queue overflows. The client then resubscribes from its checkpoint and reads on. The test checks every position it receives: each must be exactly one more than the one before, so there is no repeat and no gap.

## Make a retry safe with a command identity

Frames are the read side. On the write side, the phone cannot tell whether a tap that timed out was applied. The answer is the same idea as in [a lost reply is not a failed request](/blog/unknown-is-not-failed/), applied at the protocol boundary. Each command carries an identity that the client generates once per intent and keeps. The server stores it with a digest of the command's content.

- Same identity and same content: a retry. The server returns the original receipt and applies nothing twice.
- Same identity and different content: refused as a conflict.

A receipt says what happened (accepted, rejected, conflict or stale) and the positions of the events the command produced. It is stored with the events, so it can be fetched after the client lost the response. A client that wants to know its command landed waits for the matching event to come back through its subscription.

This also makes a race between your own devices harmless. We test it by starting eight separate clients that all send the same command, with the same identity, at the same moment. All eight get the same receipt back, and when the test reads the conversation, the message is in it exactly once.

## When two devices answer the same question

Approvals are where several clients matter most, because an answer has consequences. The question is an event with a version and a digest of exactly what was shown. Any connection of the right person can answer, and the answer names the version and digest its client saw. The server checks the responder, the version, the digest and the expiry, and records the first valid answer once. The other devices receive the answered obligation as a frame, and a second answer from the laptop is refused as stale, after which the laptop's view updates to show what the phone decided. The details are in [approvals that cannot go stale](/blog/approvals-that-cannot-go-stale/). An end-to-end test covers this path: two devices answer, and an answer whose digest was altered is refused as stale.

## Rules your own client must follow

- Generate one command identity per intent, keep it, and retry only with the same content.
- Apply frames in order and treat a gap as an error, not as something to paper over.
- Render from the view. Show your own message as pending until its event returns.
- When the server asks for a resnapshot, discard the view for that conversation before applying the new snapshot.

## What this does not give you

- **Unlimited history.** A cursor can only be resumed while the server keeps that part of the journal. A client that has been away for long gets a snapshot, which costs one full read.
- **A merge of conflicting intent.** The protocol decides which command wins and tells the loser. It does not decide what the person should have meant, so a refused answer is shown to them.
- **Verified for every surface.** The conversation protocol and multi-client synchronization are marked available, and what each surface supports is in [What you can use today](/platform/#maturity).

## Takeaways

- Keep one ordered journal and derive every client's view from it, so there is nothing to reconcile.
- Make "apply a frame" idempotent and gap-checked, and a reconnect becomes "resume from the cursor".
- Give every command an identity and a content digest, so a retry is safe and a conflicting reuse is refused.
- Let the server pick the winner among racing answers, and tell the losers with a receipt.
