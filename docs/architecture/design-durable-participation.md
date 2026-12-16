<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Design: durable participation of the assistant in a call

> Status: PROPOSED (2026-12-16, robotelos/robotelos#533 and robotelos/robotelos#534). Nothing here is built. The owner approved the direction on 2026-12-16 ([ADR 0048](../adr/0048-ims-assistant-participation-and-call-control.md#durable-participation-ownership--approved-2026-12-16)). The tables, the settlement rule and the lab values in section 6 are proposals. Facts about the code were read from `main` at 9de33017.

## 1. Why

Today `voice/participation` keeps everything in memory. If its process stops, nobody knows that an assistant may still be in a call, and a second process could add another one.

After this work, one process at a time owns the assistant's part in a call. What it wants to do is written down before it asks the media server. If it stops, another process finds the record, closes what is open and cleans up. The people's call is never touched.

Not part of this design: the stateless Application Server, which stores nothing for a call, and moving running speech from one process to another. After a failure the assistant leaves, and a person can invite it again.

## 2. What exists and what we reuse

| Need | Already there | Use here |
| --- | --- | --- |
| One owner with a growing number (epoch) and a lease on the database clock | `robotelos_engine_runs`: the claim in `runtime/dataplane/engine/engine.go` (`RunOnce`), the check at each commit (`commit`). The engine never renews its lease; the turn queue does (`ExtendLease` in `runtime/dataplane/conversations/postgres/store.go`). | Both patterns, own table |
| Intent before the external call, and `UNKNOWN` after an unclear answer | `robotelos_engine_operations` ([ADR 0002](../adr/0002-engine-owned-progression-and-operation-ledger.md)) | Same rules. The table itself needs an engine run, and an assistant in a call has none. |
| A table of its own | [ADR 0026](../adr/0026-persistence-of-task-and-effect.md), decision 6, allows a narrow table for an external resource with its own identity, but only as part of the engine's transaction or built from its ledger. The assistant in a call has no run. [ADR 0048](../adr/0048-ims-assistant-participation-and-call-control.md), which is newer, gives the participation its own state. | A dated note in ADR 0026 names this exception. It is part of slice P1. |
| Consent, scope, receipts, announcement, cleanup | `voice/participation` | Stays. It gets a store. |
| Sweep with growing pauses | engine, outbox worker, control-plane reconciler | Same pattern |
| Account isolation, migrations, pgTAP | `db/AGENTS.md` | Followed |
| A request reaches the process that owns a live session | Not found. The data plane sends notifications by a hash of the conversation and forwards no requests. | Section 5, "Other replicas" |

No workflow engine, no lock service, no Redis or etcd.

## 3. What is stored

Two main tables in the engine chain (`db/migrations`), both with the account and row-level security. They follow the engine's split into a run and its operations.

**`robotelos_participation_calls`**: one row for each account, call and generation. It answers who owns the assistant's part in this call.

| Field | Meaning |
| --- | --- |
| account, call, generation | The trusted call identity. The call ID is our own, opaque and never used for a second call. It is no phone number and no SIP Call-ID. |
| owner, epoch, lease_until | The process that owns it (a new random name at each start), a number that only grows, and the end of its lease on the database clock. Every write checks owner **and** epoch. |
| store_epoch | Which life of the database wrote the row. It changes after a restore (section 5, "The database lost something"). The current value is the single row of a small third table, `robotelos_participation_store`. |
| authority_revision, event_cursor | The newest membership and consent the owner has applied, and the last call event (robotelos/robotelos#601) |

**`robotelos_participations`**: one row for each activation. It is also the receipt for a repeated request.

| Field | Meaning |
| --- | --- |
| activation ID, request digest | Unique together with account, call and generation. The same request again gets the same answer. The same ID with another content is refused. |
| principal, agent, audience, grant, consent revision | What was permitted |
| permission_until | The end of the permission lease (robotelos/robotelos#534). It is not the owner's lease. |
| provider, resource ID | The media server, and the name of the assistant's resource there: a fixed prefix, the ID of this installation and a random part. Never used twice. |
| state | `reserved`, `active`, `closing`, `ended`: the names of the code. Only the owner writes it. `written_off` is new, and only an operator sets it. |
| wanted | `present` or `absent`. Any replica may set it to `absent`. Nobody can set it back. |
| observed | `none`, `unknown`, `present`, `absent`: what the media server last proved |
| operation, operation_epoch, operation_deadline | The external command that is on its way, who sent it, and when it can no longer be sent |
| settle_after, next_check, checks | When an "absent" counts, and the schedule of the sweep |

**One assistant for each call.** A unique index allows one row that is not `ended` for each account and call. The generation is deliberately not part of it. If the same call gets a new generation while the old assistant is not proven gone, a new one has to wait. This is stricter than one for each generation, and includes it. An activation that can never be ended blocks this one call and no other.

Not stored: audio, transcripts, RTP data, access tokens, phone numbers.

## 4. The two leases

| | Owner's lease | Permission lease |
| --- | --- | --- |
| Question | Which process may act? | May the assistant hear and speak? |
| Comes from | The database, by an atomic claim | A verified grant, the current membership and the consent of both people |
| Renewed by | The owner | The controller, only after it checked the authority again |
| When it ends | Another process may clean up | Audio closes. The owner may still clean up. |

Audio is open only while both are valid. Renewing one never changes the other.

**The owner's own clock.** The owner counts each lease from the moment *before* it sent the request, and closes audio a margin earlier. Its deadline is therefore always before the one in the database. It compares both deadlines **for each audio frame**, in and out, with the steady clock and with the wall clock. One that has passed closes the audio for good. A timer is not enough: a suspended process wakes up with a late timer, and a suspended machine can stop the steady clock. No renewal means no audio, also when the database is down.

## 5. How it works

**Invite**
1. Claim the call, or find that another process owns it.
2. In one transaction: lock the call's row, check owner, epoch and lease, the authority and the unique index, and write the activation with `reserved`.
3. Before each external command that can bring the assistant in (create, attach): a transaction locks the call's row, checks owner, epoch, lease and `wanted`, and writes the operation, its deadline and `observed = unknown`. Commit.
4. Send the command. No transaction is open while it runs.
5. Write the result, with the same check of owner and epoch.

If step 3 fails, nothing is sent. If step 4 gives no clear answer, the row stays `unknown`. Nobody repeats the create.

**Look before and after attaching.** Directly before the attach, the owner asks the media server which resources are in this call. If one of them carries our prefix and is not its own, it does not attach and starts the cleanup. It asks again after the attach and opens the audio only when its resource is the only one of ours. No answer means no attach and no audio. Two owners that look at the same moment, which needs a database that lost writes, then see each other at the second look, and both leave. This also works when the database knows nothing about the other one.

**Dismissal and withdrawn consent.** Any replica sets `wanted = absent` and sends a database notification to the owner, which closes the audio at once. If the notification is lost, the owner sees the wish at its next renewal. When the owner itself receives the event, no database is involved. The proposed 100 ms of QR-032 are measured for both ways.

**Other replicas.** A replica that does not own the call answers from the row: the same receipt, or "pending" while the state is changing. Requests are not forwarded; control reaches the owner through the row and the notification.

**Removing needs no permission from the database.** The owner may always close the audio and remove its own resource, also when the database is down or its lease has ended. This can only take the assistant out. It writes the result later. This is an exception from "write the intent first", and the owner of the product has to agree to it (section 6).

**Giving a call back.** When no activation is open, the owner gives the claim back: no owner and no lease. The epoch stays and only grows. It does the same at a planned stop, after its assistants are out.

**Takeover**
1. The owner's lease has ended on the database clock. A sweep claims the call, and the epoch grows.
2. Every open activation becomes `closing`. The new owner never opens audio for an old activation.
3. It removes the assistant's resource by its name, and only that.
4. The activation becomes `ended` only under the next rule. Only then can a new invitation, with a fresh grant, start.

**When is an assistant proven gone?** The media servers do not know our epochs. An old process, or a command that is stuck on the way, can still reach them. The number in the database protects only the database. Four things protect the call:

1. **Own names.** An old command can only touch the old resource, never the new one and never the people's.
2. **Closed audio.** The old process refuses each frame after its deadline, and an activation that was closed never opens again. A late resource is silent, and nobody listens to it.
3. **Waiting time.** "Absent" counts only after `settle_after`: the deadline of the last create or attach plus a settle time for the media server. An earlier "absent" proves nothing, because a late create can still follow. Removals do not move this time.
4. **Looking again.** The sweep also lists the resources with our installation's prefix on the media server. One that belongs to no open activation and is older than the settle time is removed.

The settle time is a property of each media server and has to be shown by a test that delays commands. A media server for which it cannot be shown needs a gate in front of it that knows the epoch, or it is not qualified.

**The database lost something.** After a restore to an earlier point, or a failover that lost the last writes, a row can be missing or old while its assistant is live.
- The live owner notices it: its renewal finds no row with its name and epoch, or cannot renew. It closes the audio and removes its resource.
- After a restore the operator sets a new store epoch with a command of `robotelos-migrate`, as [db/AGENTS.md](../../db/AGENTS.md) asks for the other chains. Rows of an older store epoch can only be cleaned up. New invitations start after one full lease plus the settle time, and after the sweep has listed the media server once.
- A failover without a new store epoch must not lose a confirmed write. The operator profile demands a synchronous standby. Without one, every failover counts as a restore.

**A media server that does not answer.** The activation stays in `closing`: no new assistant in this call, and an alarm. When the media server answers again, also after its restart, the rule for "proven gone" applies as always. When it is gone for good, an operator can mark the activation as `written_off`, with the name of the person in an audit record that slice P3 defines. This ends the alarm. It is not `ended`, it is reported apart, and the call stays blocked for an assistant.

**What remains open after these rules:** a command that a media server runs even later than the settle time. Then a silent resource can be in the call until the next sweep, and a copy of the call's audio goes to a port that nobody reads. If that port is used again, `voice/rtp` drops the packets because they come from another address. The tests measure this, and the result belongs in the profile of the media server.

**Who sees stuck work:** the number and the age of activations that are not `ended`, by state, as metrics. The pause between two checks grows to a fixed maximum, and the sweep never gives up.

## 6. To be agreed

**Lab values.** Proposals for the lab, no promises to a customer. An operator profile sets its own.

| Value | Proposal | Effect |
| --- | --- | --- |
| Owner's lease, renewal, margin | 6 s, every 2 s, 1 s | When the database is gone, audio closes at most 5 s after the last good renewal. One short write for each active call every 2 s. |
| Permission lease, renewal, margin | 10 s, every 3 s, 1 s | A lost authority service closes audio after at most 9 s. A withdrawal of consent does not wait for this; see section 5. |
| Deadline of one command, settle time | 5 s, 5 s | After a crash a new invitation is possible after about 7 to 10 s when the media server answers: 6 s lease and 1 s sweep, or 10 s after a create or attach that was just on its way. |

The proposed targets of QR-030 to QR-034 stay as they are. The 5 s of QR-030 for a confirmed removal start at the detection of the fault. The settle time can make the proof of absence later than the removal, so both are measured separately.

**Which process holds the database access?** robotelos/robotelos#532 says that one process owns the participation, the media server's client and the voice gateway for a call. Proposal: this process gets two database roles with rights on these tables only. `robotelos_participation` sees one account at a time, as `robotelos_app` does. `robotelos_participation_sweeper` sees all accounts, because it has to find what crashed processes left behind. It reads only which calls have an ended lease and the resource names of activations that are not `ended`, and writes nothing. It needs the names of all accounts, or it would take a live assistant of another account for a leftover. If it cannot read them, it removes nothing; the claim itself runs with the first role and one account. No login is a member of both. Neither can read conversations, goals or secrets.

**How long rows stay.** A row names a person's account, an agent and a call. Nothing deletes it today, because `db/AGENTS.md` allows no deletion without the owner's decision. Before a pilot with real people, the owner has to set how long these rows stay.

**Removing without a written intent.** The owner's rule is to write the intent before each external media operation. Proposal: one exception, for taking our own assistant out. Otherwise a database outage would keep an assistant in the call longer than needed.

## 7. Order of work

| Slice | Issue | Content | Proof |
| --- | --- | --- | --- |
| P1 | robotelos/robotelos#533 | Migration, roles, policies, the note in ADR 0026, and a store in Go: claim, renew, begin and finish an operation, ask for removal, take over, give back, store epoch with its command | pgTAP for rights and constraints. Go tests on real PostgreSQL: two claimants at once, a stale epoch, an ended lease, another account, a row that went back in time |
| P2 | robotelos/robotelos#533 | `voice/participation` writes through the store, never while it holds the lock that each audio frame takes. The deadline is checked for each frame. `Remove` follows the rule for "proven gone"; today it ends at the first "absent". | Stop the process before the create, after the create and during the removal. Suspend it beyond its lease. Tests that expect the old end of `Remove` change, and the pull request names them. |
| P3 | robotelos/robotelos#533 | Sweep, settlement, the two looks around the attach, `written_off`, metrics | A media server for tests that delays, loses and doubles commands, and a database that is set back while an assistant is live |
| P4 | robotelos/robotelos#534 | Permission lease beside the owner's lease | Each ends on its own. A withdrawal races a takeover. The database is cut off. |
| P5 | robotelos/robotelos#622, after the controller of robotelos/robotelos#532 | The same faults with two controller processes and a real media server: Asterisk first, RTPengine in robotelos/robotelos#619 | Decoded audio and the list of resources on the media server, not only rows |
| beside | robotelos/robotelos#532, robotelos/robotelos#601 | Controller, endpoint and grant; call events with cursor and generation | Their own issues |

P1 to P4 need no telephone network. They do not wait for the RTPengine proof, and it does not wait for them. The failover of the stateless Application Server is a separate proof (robotelos/robotelos#614).

Rollback: the feature is off by default. The tables are additive and can stay.
