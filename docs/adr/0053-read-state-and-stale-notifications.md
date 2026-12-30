# ADR 0053: Read state per person, shared by their devices, and notifications that are no longer needed

- **Status:** Accepted, 2026-12-22. The owner accepted the recommendation of each of items 1 to 6.
- **Implemented:** slices 1 to 3 (robotelos/robotelos#595), slice 3 for approval questions only; questions for a missing value follow in robotelos/robotelos#859. The engine role runs the notifier when `ROBOTELOS_ENGINE_NOTIFY_CHANNELS` names a channel (PR robotelos/robotelos#864); the only kind of channel is a simulated one, real channels are epic robotelos/robotelos#862.
- **Date:** 2026-12-22
- **Scope:** What a person has read in a conversation, how every device of theirs learns it, and which notifications this makes unnecessary. Not the channels, gates and delivery of notifications, which are built (plan 3.17, `runtime/dataplane/notify`). Not read receipts that other channels report through a gateway.
- **Answers:** robotelos/robotelos#595, acceptance "two devices synchronize read state" and "stale or cancelled notification suppressed where possible".
- **Depends on:** the protocol v1 proposal (`docs/architecture/protocol-v1-proposal.md`), which reserves `robotelos.receipt` for receipts that channels report; [ADR 0038](0038-voice-heard-state-and-turn-detection.md), whose heard marker is the model for a per-member state event.
- **Evidence:** the code on `main` on 2026-12-22.

## In short

**Problem.** A person's phone and laptop each showed everything as new, and a notification held by quiet hours went out even after the person had read the message or answered the question on another device.

**Options.**

- A stored unread counter per member
- Read state as a durable state event per member, unread derived (chosen)
- The agent sees read state and reminds unread questions

**Decision.** Each member writes only their own read state, `robotelos.read`, which moves forward only and is shared by their devices. A notification for an event the person has read is suppressed (`read`), and one about a question no longer open is suppressed (`stale`). The agent never sees read state, so reading has no side effects.

## Context

### What exists

- A notification is planned for each message a run reports, per opted-in destination of each person in the conversation (`notify.Plan`, table `robotelos_notifications`, unique per event and destination).
- When it is claimed, it is **suppressed** if somebody listens to the conversation now (`live`), or if a channel of higher priority delivered it (`delivered_elsewhere`). Quiet hours and limits hold it (`notify/gate.go`).
- Retries, crashes, concurrent notifiers, revoked consent and lost provider answers are covered (tests N1 to N9, D1 to D7).

### What is missing

1. **No read state.** Nothing records what a person read. A phone and a laptop of the same person each show everything as new; a person cannot see which messages arrived while they were away.
2. **A notification held by quiet hours or a limit goes out even if the person read the message meanwhile** on another device, as long as that device is not listening at the moment the notification is claimed.
3. **A notification about a question that is no longer open goes out anyway.** An approval asked during the night, held by quiet hours, that the person answered on the laptop or that expired, still reaches the phone in the morning.

## Decisions

1. **Read state is a durable state event in the conversation: `robotelos.read`.** New. A member's client sends the command `robotelos.mark_read` with the latest event it has read. The server writes a state event keyed by the member, with that event and its sequence, so there is one current read state per member and conversation; it only moves forward, and an older or equal mark is accepted and writes nothing. It is named `robotelos.read`, not `robotelos.receipt`, because "receipt" already names the answer to every command. Every device of the member gets it through the normal event stream and the snapshot, so devices agree without a side channel. *Recommended.*
   *Alternatives:* (a) read state per device, kept by each client: no agreement between devices, which is what #595 asks for. (b) a table outside the journal with its own API: a second source of truth and a second sync path for clients.
2. **Only the member writes its own read state.** New. The server sets the sender; a read state for another member cannot be written. An agent never writes one. *Recommended.* *Alternative:* a gateway may write read state for a channel party (WhatsApp read receipts, the reserved `robotelos.receipt`); deferred until a gateway needs it, as the v1 proposal says.
3. **A notification for an event that the person has read is not needed.** New. When a notification is claimed, and again just before it is sent, it is suppressed with reason `read` if the read state of its principal in that conversation covers the event. This covers held notifications (quiet hours, limits, a channel that waits for another) and retries. *Recommended.*
4. **A notification about a question that is no longer open is not needed.** New. A message that asks the person something (an approval, a missing value) is stored with what it asks (`asks_approval`, an open obligation). If that question is answered, withdrawn or expired by the time the notification is claimed, it is suppressed with reason `stale`. The person sees the current state when they come back. A message that tells a result is never stale. *Recommended.* *Alternative:* send it anyway and let the person see that it is closed: one more interruption for nothing, at night.
5. **The agent does not see read state.** New. Read state never reaches the interpreter, planner or narrator, and no run starts or changes because something was read. *Recommended*, so that reading stays private and has no side effects. *Alternative:* "the person has not read my question for two days, remind them": a separate decision, under the delivery gates.
6. **Unread is derived, not stored.** New. A client computes what is unread from its read state and the timeline: messages of others after the event it names. The snapshot carries the member's read state. *Recommended.* *Alternative:* a stored unread counter, which every append would have to change.

## Slices, in order

Each slice gets a deterministic test on the real composition (protocol server, PostgreSQL, engine, notifier) with scripted models.

1. **Read state event** (decisions 1, 2, 6): protocol type and validation, server command, snapshot field, conformance tests; two devices of one person agree after either reads.
2. **Suppress what was read** (decision 3): notifier check at claim and before send; tests with quiet hours, a limit and a retry.
3. **Suppress stale questions** (decision 4): notifier check of the open obligation or approval; tests with an approval answered on another device, one expired, and a result that is still sent.

## Consequences

- A person's devices agree on what is new, with the protocol they already use.
- Fewer notifications reach a person, never more: every new rule only suppresses, and each suppression has a reason in the ledger.
- Clients gain one command to send and one event type to show; old clients ignore it, as they ignore every unknown type.

## Open questions

- Should an agent's message that a person heard by voice (ADR 0038 heard marker, played in full) count as read? Recommended later: yes, the client marks it read after it played.
