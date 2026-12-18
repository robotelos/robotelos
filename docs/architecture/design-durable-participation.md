<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Design: durable participation of the assistant in a call

> Status: TARGET (agreed on 2026-12-16, robotelos/robotelos#533 and robotelos/robotelos#534). Slice P1a is built as tables only: migration `db/migrations/20261216200418_participation_store.sql` with its roles, rights and pgTAP tests. The store of slice P1b is built: the Go package `runtime/dataplane/participationstore` claims, renews and releases a call, and reserves, reads, dismisses and closes an activation. It records each create and attach before it is sent, and its result, and it ends an activation after a look at the media server. The command for a new store epoch is built too (`robotelos-migrate rotate-participation-epoch`), so P1b is complete. The renewal of the permission is built in the store and in the record (slice P4a), and `participation.Keep` renews it, or takes the assistant out when the permission ends (slice P4b). No grant is verified yet: the caller gives Keep the function that answers for the authority, and that of the lab program always says yes. Of slice P2 two parts are built. P2a: `voice/participation` writes each step to a record before it acts, asks it for each audio frame, and counts an assistant as gone only after the settle time and a look. P2b-1: the Go package `runtime/participation` is this record on PostgreSQL. It claims a call, renews the lease, answers for each frame from memory and removes what the session does not know. The record in memory stays for tests and labs. P2b-2 is tested: an owner process that is killed or frozen hands its call over. The test is set up to run in the CI integration job; its row in section 7 says what is shown and what is not. Everything else here is not built: slices P3 to P5. No process uses the tables or the PostgreSQL packages yet. Only the lab program `voice/cmd/phone-caller` uses `voice/participation`, with the record in memory. The owner approved the direction on 2026-12-16 ([ADR 0048](../adr/0048-ims-assistant-participation-and-call-control.md#durable-participation-ownership--approved-2026-12-16)). Section 6 says what he agreed to on the same day, and what is still open. Facts about the code were read from `main` at 9de33017.

## 1. Why

Today `voice/participation` keeps everything in memory, also its record. If its process stops, nobody knows that an assistant may still be in a call, and a second process could add another one.

After this work, one process at a time owns the assistant's part in a call. What it wants to do is written down before it asks the media server. If it stops, another process finds the record, closes what is open and cleans up. The people's call is never touched.

Not part of this design: the stateless Application Server, which stores nothing for a call, and moving running speech from one process to another. After a failure the assistant leaves, and a person can invite it again.

## 2. What exists and what we reuse

| Need | Already there | Use here |
| --- | --- | --- |
| One owner with a growing number (epoch) and a lease on the database clock | `robotelos_engine_runs`: the claim in `runtime/dataplane/engine/engine.go` (`RunOnce`), the check at each commit (`commit`). The engine never renews its lease; the turn queue does (`ExtendLease` in `runtime/dataplane/conversations/postgres/store.go`). | Both patterns, own table |
| Intent before the external call, and `UNKNOWN` after an unclear answer | `robotelos_engine_operations` ([ADR 0002](../adr/0002-engine-owned-progression-and-operation-ledger.md)) | Same rules. The table itself needs an engine run, and an assistant in a call has none. |
| A table of its own | [ADR 0026](../adr/0026-persistence-of-task-and-effect.md), decision 6, allows a narrow table for an external resource with its own identity, but only as part of the engine's transaction or built from its ledger. The assistant in a call has no run. [ADR 0048](../adr/0048-ims-assistant-participation-and-call-control.md), which is newer, gives the participation its own state. | A dated note in ADR 0026 names this exception. It is part of slice P1. |
| Consent, scope, receipts, announcement, cleanup | `voice/participation` | Stays. It writes to a record (P2a, built). The one on PostgreSQL is `runtime/participation` (P2b-1, built). |
| Sweep with growing pauses | engine, outbox worker, control-plane reconciler | Same pattern |
| Account isolation, migrations, pgTAP | `db/AGENTS.md` | Followed |
| A request reaches the process that owns a live session | Not found. The data plane sends notifications by a hash of the conversation and forwards no requests. | Section 5, "Other replicas" |

No workflow engine, no lock service, no Redis or etcd.

## 3. What is stored

Two main tables in the engine chain (`db/migrations`), both with the account and row-level security. They follow the engine's split into a run and its operations.

**`robotelos_participation_calls`**: one row for each account, call and generation. It answers who owns the assistant's part in this call.

| Field | Meaning |
| --- | --- |
| account, call, generation | The trusted call identity. The call ID is our own, opaque and never used for a second call. It is no phone number and no SIP Call-ID. The table accepts 16 to 128 letters, digits, `_` and `-`, and not digits only. This catches a mistake. It does not prove that the ID is opaque. |
| owner, epoch, lease_until | The process that owns it (a new random name at each start), a number that only grows, and the end of its lease on the database clock. Every write checks owner **and** epoch. |
| store_epoch | Which life of the database wrote the row. It changes after a restore (section 5, "The database lost something"). The current value is the single row of a small third table, `robotelos_participation_store`. Both roles can only read that table. The command that changes it is `robotelos-migrate rotate-participation-epoch --yes`, because `robotelos-migrate` already has the privileged login (built in P1b). `rotate-epoch` of the control plane is for its own database and stays as it is. |
| authority_revision, event_cursor | The newest membership and consent the owner has applied, and the last call event (robotelos/robotelos#601) |

**`robotelos_participations`**: one row for each activation. It is also the receipt for a repeated request.

| Field | Meaning |
| --- | --- |
| activation ID, request digest | Unique together with account, call and generation. The same request again gets the same answer. The same ID with another content is refused. |
| owner_epoch | The epoch of the call when its owner reserved the activation. It never changes. Only this owner can bring the assistant in. |
| principal, agent, audience, grant, consent revision | What was permitted |
| permission_until | The end of the permission lease (robotelos/robotelos#534). It is not the owner's lease. |
| provider, resource ID | The media server, and the name of the assistant's resource there: a fixed prefix (`rbt-`), the ID of this installation and a random part. Never used twice, in no account. The table checks only the prefix. The ID of the installation is configuration of the controller, which does not start without it (slices P2 and P3). It is not in the database, because a copy of the database must not make a second installation remove the assistants of the first one. |
| state | `reserved`, `active`, `closing`, `ended`: the names of the code. Only the owner writes it. `written_off` is new, and only an operator sets it. |
| wanted | `present` or `absent`. Any replica may set it to `absent`. Nobody can set it back. |
| observed | `none`, `unknown`, `present`, `absent`: what the media server last proved |
| operation, operation_epoch, operation_deadline | The external command that is on its way, who sent it, and when it can no longer be sent |
| settle_after, next_check, checks | When an "absent" counts, and the schedule of the sweep |

**One assistant for each call.** A unique index allows one row that is not `ended` for each account and call. The generation is deliberately not part of it. If the same call gets a new generation while the old assistant is not proven gone, a new one has to wait. This is stricter than one for each generation, and includes it. An activation that can never be ended blocks this one call and no other.

**Two accounts in one call.** Each account has its own row for the call, its own owner and its own open activation. A unique index on the call ID alone would let one account block another. The database does not show one account that the other is there. The look before and after the attach (section 5) still refuses the second assistant, because it sees a resource with our prefix that is not its own.

**What the database refuses.** The tables enforce these rules themselves. A change against one of them is an error. "Now" is always the clock of the database.
- **A new call** needs the current store epoch. It starts with epoch 0 and no owner, or with epoch 1 and an owner.
- **The owner.** The epoch stays or grows by exactly one. A call gets another owner only with a higher epoch, and only when it has no owner or the old lease has ended. The owner can be removed only when no activation is `reserved`, `active` or `closing`. Removing the owner and changing the store epoch also need a call that the caller can see: otherwise "no open activation found" would prove nothing. The authority revision never falls.
- **A new activation** starts as `reserved` and `present`, with nothing observed and no operation.
- **Only a call that somebody owns.** A new activation, the begin of a create or attach, and the state `active` need a call of the current store epoch with an owner whose lease runs. The begin also needs `operation_epoch` equal to the epoch of the call, so an owner that was replaced begins nothing new. Closing, a remove, the wish for absence and the end need none of this, so nothing gets stuck.
- **Only the owner that reserved it.** A new activation carries the epoch of its call in `owner_epoch`, and nobody can change that. The begin of a create or attach, the state `active` and a longer permission need `owner_epoch` equal to the epoch of the call. So after a takeover the new owner can only remove the old activation, whatever it writes into `operation_epoch`. The assistant joins again only as a new activation, with a fresh permission. The owner of the product decided this on 2026-12-16. The same holds when an owner raises its own epoch.
- **The wish and the state.** `wanted` never goes back to `present`. The state only moves forward: `reserved` to `active`, `closing` or `ended`; `active` to `closing`; `closing` to `ended` or `written_off`. An `active` activation has a resource that was seen and a `settle_after`. This does not show that a create or attach was begun, because `settle_after` can be written alone.
- **A create or attach** begins only while the activation is `reserved` and `present`, and only before its own deadline. It needs `observed = unknown` and a `settle_after` that is not before its deadline. A remove is allowed until the activation has ended.
- **No repeated create.** A create begins only when nothing was observed (`none`) and `settle_after` is empty or has passed. An attach begins only for a resource that was seen (`present`). So an unclear create is looked up or removed, never repeated and never attached. An unclear attach is repeated only after a look has shown the resource.
- **The proof.** `observed` becomes `none` again only in the update that finishes a create, as the proof that the create left nothing.
- **The end.** `ended` needs `absent` as the wish, no operation on its way, and `absent` or `none` as the observation. When `settle_after` is set, it must have passed, also with `none`. It never falls and is never removed. Only an activation for which no create or attach was ever begun ends at once.
- **After a restore.** In a call of an older store epoch no create or attach begins, no activation becomes `active`, the permission does not grow, and `ended` needs `absent`: the backup may be older than a create that really happened. A new owner with a higher epoch can still take the call to clean up. The call gets the current store epoch only with a higher epoch and when every activation has ended. Then it goes on.
- **No time without an end.** `lease_until`, `permission_until`, `operation_deadline`, `settle_after` and `next_check` are at most one hour from now when they are set. One hour catches a mistake, such as `infinity`. It is no operating value: the lab values in section 6 are seconds.
- **Two sessions at once.** Before a new activation, the begin of a create or attach, `active` and a longer permission, the table locks the row of the call and reads it after that. A release, a takeover or a new store epoch beside it waits, and then sees the new activation. This works only under the isolation level `READ COMMITTED`, so the tables refuse a write under any other one. It was shown by hand with two sessions. `runtime/dataplane/participationstore` tests it with two connections for a new activation, for the begin of a create, for a longer permission, and for `active` beside a dismissal.

**What the tables do not enforce.** The slices after this one have to do it.
- **Who writes.** The tables see a valid change, not the process that sends it. The store compares owner, epoch and store epoch under the lock, at every write (P1b). The margin before the end of a lease is also a rule of the store. A lease that its own owner shortens ends at once, and another process may take the call over. The store must never do this while a command is on its way (P1b).
- **An owner that renews its own ended lease.** It keeps its epoch when nobody took the call in between. So an activation that it reserved can still come in, after a time without a lease. The store does not allow it (P1b, built): a renewal needs a running lease, and an owner whose lease has ended has to claim the call again. That gives it a new epoch, so it can only clean up what it reserved before.
- **A permission after the owner's lease has ended.** While nobody has taken the call over, `permission_until` can still grow, also for an activation that is closing. The store renews it only while the owner's lease runs, the old permission has not ended, and the activation is wanted and `reserved` or `active` (`RenewPermission`, P4a, built). The statement that writes compares the times, on the clock of the database. The tables compare the store epoch and `owner_epoch` only when the end grows, so the store compares both every time.
- **The order of locks.** It is always the call, then the activation. An update of an activation already holds that row when the table asks for the call. So the store locks the call first in every transaction, and repeats a transaction that the database ended because of a deadlock (error 40P01) (P1b).
- **A new store epoch.** The lock on a call does not order it against a change of `robotelos_participation_store`. The operator changes the store epoch before any controller connects. The waiting time after a restore (section 5) starts with the command: it writes `rotated_at` (P1b, built). It is one statement. A command that begins beside it is stored in the same database, so its own row protects the call.
- **When something was observed.** The tables see when `ended` is written, not when the absence was seen. The sweep has to look again after `settle_after` (P3).
- **How an operator writes `written_off`.** The controller's role cannot. Row-level security is forced, so it also binds an owner of the tables that is no superuser. Slice P3 adds the role or the policy for it.

Not stored: audio, transcripts, RTP data, access tokens, phone numbers.

## 4. The two leases

| | Owner's lease | Permission lease |
| --- | --- | --- |
| Question | Which process may act? | May the assistant hear and speak? |
| Comes from | The database, by an atomic claim | A verified grant, the current membership and the consent of both people |
| Renewed by | The owner | The controller, only after it checked the authority again |
| When it ends | Another process may clean up | Audio closes. The owner may still clean up. |

Audio is open only while both are valid. Renewing one never changes the other: they are two separate operations. The store renews the owner's lease only while it runs (`Renew`, built in P1b). The store renews the permission on its own too (`RenewPermission`, built in P4a): only one that still runs, and only to a later end. The record offers it as `Record.RenewPermission`. Only `participation.Keep` calls it (P4b, built), after a yes of the authority. An activation that nobody keeps has the permission of its request and no longer.

**The owner's own clock.** The owner counts each lease from the moment *before* it sent the request, and closes audio a margin earlier. Its deadline is therefore always before the one in the database. The margin is one value for both leases, and the store subtracts it: `ValidUntil` of the ownership, and the end that a new reservation or a renewal of the permission returns. A permission that is not longer than the margin is refused. It compares both deadlines **for each audio frame**, in and out, with the steady clock and with the wall clock. One that has passed closes the audio for good. The store answers for the owner's lease at one moment (`AudioAllowed`, built) and does not remember: the same name can claim the call again while the lease in the database still runs. The gate in `voice/participation` asks the record for each frame and keeps closed audio closed (P2a, built). It sees only moments with a frame, so a record keeps its "no" for an activation too. The record on PostgreSQL (P2b-1, built) compares the owner's lease, the permission and the epoch, without a lock and without the database. Its loop compares the same at each renewal of the lease, also when no frame comes. A timer is not enough: a suspended process wakes up with a late timer, and a suspended machine can stop the steady clock. No renewal means no audio, also when the database is down.

**A renewal of the permission in the record** (P4a, built). The record on PostgreSQL renews a permission only for an activation whose audio it has never closed, and it checks that before the request and after it. So an answer after the old end, or after a withdrawal, opens nothing, although the database may have the longer permission. Two answers in the wrong order keep the later end. When the store refuses the renewal, the record closes the audio at once and for good, and its loop closes the activation at the next renewal of the lease. After an error of the database, and after a permission that is too short, the old end counts.

**Who renews the permission** (P4b, built). `participation.Keep` starts right after the reservation, because the notice and the attach can take longer than one permission.
- Before each renewal it asks the authority, a function of its caller. A no ends the permission at once. After any other error, or no answer, it asks again until the permission ends. One request has at most 5 s, and a yes that comes later than that does not count. An authority that ignores the end of its request holds neither the closing of the audio nor the removal.
- The session itself checks the consent revision, the people and the end, before the request to the record and after it. An answer after a withdrawal, also one that was taken back, after a change of the people or after the end extends nothing. A final no of the record ends the permission at once.
- The end is the one that the record returned, so the margin is in it. An extension never makes it earlier. A timer ends the permission when no frame comes. Each frame compares the end too, on the steady and on the wall clock, because the timer can be late.
- When the permission ends for any reason, Keep takes the assistant out. It repeats that until the record has confirmed the absence. Until then the state is `closing`, and no other assistant comes in.
- When the context of Keep ends, the audio closes. Keep then has one more limited time for the removal. Without a proof in that time it returns an error, and the assistant can still be in the call.
- A withdrawal of consent does not wait for the next renewal. How long leaving may take is not agreed (QR-030), and nothing here promises it.

## 5. How it works

Built in the store: steps 1, 2, 3 and 5 of the invitation without the check of the authority (only the renewal asks it, P4b), the check of the deadline in step 4, the wish for absence without its notification, giving a call back, and steps 1, 2 and 4 of the takeover for a process that already knows the call (the sweep that finds it is P3). The store sends nothing and asks no media server: its caller does. That caller is `voice/participation` (P2a, built): it takes steps 2 to 5 of the invitation in this order, removes without waiting for the record, and follows the rule for "proven gone". Its `Keep` takes the assistant out by itself when the permission ends (P4b, built). The record on PostgreSQL is built too (`runtime/participation`, P2b-1). No process uses it, and the sweep that finds the calls of a stopped process is P3, so nothing takes over after a crash yet. The rest of this section is not built.

**The record on PostgreSQL** (P2b-1, built). One loop for each owned call renews the lease.
- A failed renewal is repeated until the lease has ended. Then the audio closes for good, and the loop claims the call again, with growing pauses. After a claim everything that was open is only cleaned up. When another process has the call, the record refuses every step.
- A claim under the same name keeps the epoch while the lease in the database still runs, and then it closes nothing in the database. So the record itself refuses to bring in an activation whose audio it has closed, and the loop writes the close until the database has taken it.
- The renewal of the lease does not renew the permission, and the other way round. The loop calls only the first one, and `Keep` of the session the second one.
- The loop closes an activation that is not wanted any more, whose permission has ended, or that the database does not know any more. It tells the session, again at each renewal, until the assistant is proven gone.
- An open activation that the session was not told about is removed by the loop: one of an earlier owner, or a request whose answer was lost. It is removed only when its name has the prefix of this installation and it is on the media server of this process. Another one is not touched. It is reported once as an error, and the call stays blocked.
- When the database does not know an activation any more and nobody has proven that it is gone, the same process starts no other one in this call, does not give the call back, and logs an error. This holds only while that process keeps the call. When the process or the context of its ownership ends, or when the restore lost the claim too and another process is faster, another owner can bring in a second assistant, and it knows nothing of the first one. The first process logs an error when it sees the other owner, and its session can still remove its own assistant. Nobody else does until the sweep of slice P3.

**Invite**
1. Claim the call, or find that another process owns it.
2. In one transaction: lock the call's row, check owner, epoch and lease, the authority and the unique index, and write the activation with `reserved`.
3. Before each external command that can bring the assistant in (create, attach): a transaction locks the call's row, checks owner, epoch, lease and `wanted`, and writes the operation, its deadline and `observed = unknown`. Commit.
4. Send the command. No transaction is open while it runs. The store checks the deadline again after the commit, and it returns no command when the deadline or the lease has passed (built in P1b). A commit can come after the deadline, and then another owner may already have settled the activation. The caller checks once more directly before it sends, and the request ends with the deadline (P2a, built). A pause after that check is covered only by the settle time.
5. Write the result, with the same check of owner and epoch.

If step 3 fails, nothing is sent. If step 4 gives no clear answer, the row stays `unknown`. Nobody repeats the create.

**Look before and after attaching.** Directly before the attach, the owner asks the media server which resources are in this call. If one of them carries our prefix and is not its own, it does not attach and starts the cleanup. It asks again after the attach and opens the audio only when its resource is the only one of ours. No answer means no attach and no audio. Two owners that look at the same moment, which needs a database that lost writes, then see each other at the second look, and both leave. This also works when the database knows nothing about the other one.

**Dismissal and withdrawn consent.** Any replica sets `wanted = absent` and sends a database notification to the owner, which closes the audio at once. If the notification is lost, the owner sees the wish at its next renewal. When the owner itself receives the event, no database is involved. The proposed 100 ms of QR-032 are measured for both ways.

**Other replicas.** A replica that does not own the call answers from the row: the same receipt, or "pending" while the state is changing. Requests are not forwarded; control reaches the owner through the row and the notification.

**Removing needs no permission from the database.** The owner may always close the audio and remove its own resource, also when the database is down or its lease has ended. This can only take the assistant out. It writes the result later. This is an exception from "write the intent first". The owner of the product agreed to it on 2026-12-16 (section 6).

**Giving a call back.** When no activation is open, the owner gives the claim back: no owner and no lease. The epoch stays and only grows. It does the same at a planned stop, after its assistants are out.

**Takeover**
1. The owner's lease has ended on the database clock. A sweep claims the call, and the epoch grows by one.
2. Every open activation becomes `closing`. The new owner never opens audio for an old activation. The tables refuse it, because `owner_epoch` is not the epoch of the call any more.
3. It removes the assistant's resource by its name, and only that.
4. The activation becomes `ended` only under the next rule. In the store these are two steps with a type of their own (`StartLook` and `End`, built in P1b): the owner asks for a look, which it gets only after `settle_after`, and only an owner with a look of its own epoch can end the activation. In a call of an older store epoch the look also waits for the longer one of lease and command deadline plus the settle time, counted from the new store epoch, because the row may not know the last command. An activation without a `settle_after` ends without a look (`EndUnused`, built). Only then can a new invitation, with a fresh grant, start.

**When is an assistant proven gone?** The media servers do not know our epochs. An old process, or a command that is stuck on the way, can still reach them. The number in the database protects only the database. Four things protect the call:

1. **Own names.** An old command can only touch the old resource, never the new one and never the people's.
2. **Closed audio.** The old process refuses each frame after its deadline, and an activation that was closed never opens again. A late resource is silent, and nobody listens to it.
3. **Waiting time.** "Absent" counts only after `settle_after`: the deadline of the last create or attach plus a settle time for the media server. An earlier "absent" proves nothing, because a late create can still follow. Removals do not move this time. An activation for which no create or attach was ever begun closes without a settle time.
4. **Looking again.** The sweep also lists the resources with our installation's prefix on the media server. One that belongs to no open activation and is older than the settle time is removed.

The settle time is a property of each media server and has to be shown by a test that delays commands. A media server for which it cannot be shown needs a gate in front of it that knows the epoch, or it is not qualified.

**The database lost something.** After a restore to an earlier point, or a failover that lost the last writes, a row can be missing or old while its assistant is live.
- The live owner notices it: its renewal finds no row with its name and epoch, or cannot renew. It closes the audio and removes its resource.
- After a restore the operator sets a new store epoch with `robotelos-migrate rotate-participation-epoch --yes` (built). Rows of an older store epoch can only be cleaned up. New invitations start after the longer one of lease and command deadline plus the settle time (built in the store), and after the sweep has listed the media server once (P3, not built).
- The order after a restore: stop all participation controllers, restore, `robotelos-migrate up`, this command, start the controllers. After a failover that can have lost a confirmed write: stop the controllers and make sure that the old primary takes no more writes, this command, start the controllers.
- The limits of the command: the wait counts from the command. It does not cover a controller that still writes to the old database, and not what controllers did on the promoted database before the command. The command does not check whether a controller is connected.
- The command is for the database that the controllers use. In the data chart this is the gateway's database, with the engine and control chains (secret key `owner-url`). The fleet agent's data database has no participation tables. The control database can have them too, but a new epoch there has no effect on calls. Both are called `robotelos` in the charts, so the output also names the server. No chart runs the command, and no running container carries the owner's URL; only the init containers read it.
- The command alone does not make a restore safe for live assistants. That also needs the look before the attach and the sweep that lists the media server (both P3).
- The numbers of the epoch can repeat after a restore, because a call that the backup does not know starts again with 0 or 1. `owner_epoch` and `operation_epoch` alone therefore do not tell an owner of the older life apart. The store compares owner, epoch and store epoch (built in P1b). An owner whose lease still runs when the store epoch changes can renew it, but only to clean up: its audio closes.
- The tables do not know a resource that was made after the backup. The look before the attach and the sweep by prefix find it (both slice P3).
- A failover without a new store epoch must not lose a confirmed write. The operator profile demands a synchronous standby. Without one, every failover counts as a restore.

**A media server that does not answer.** The activation stays in `closing`: no new assistant in this call, and an alarm. When the media server answers again, also after its restart, the rule for "proven gone" applies as always. When it is gone for good, an operator can mark the activation as `written_off`, with the name of the person in an audit record that slice P3 defines. This ends the alarm. It is not `ended`, it is reported apart, and the call stays blocked for an assistant.

**What remains open after these rules:** a command that a media server runs even later than the settle time. Then a silent resource can be in the call until the next sweep, and a copy of the call's audio goes to a port that nobody reads. If that port is used again, `voice/rtp` drops the packets because they come from another address. The tests measure this, and the result belongs in the profile of the media server.

**Who sees stuck work:** the number and the age of activations that are not `ended`, by state, as metrics. The pause between two checks grows to a fixed maximum, and the sweep never gives up.

## 6. Agreed on 2026-12-16, and what is open

The owner agreed to the lab values, the two logins and the removal without a written intent. How long rows stay is open.

**Lab values.** Agreed for the lab, no promises to a customer. An operator profile sets its own.

| Value | Lab | Effect |
| --- | --- | --- |
| Owner's lease, renewal, margin | 6 s, every 2 s, 1 s | When the database is gone, audio closes at most 5 s after the last good renewal. One short write for each active call every 2 s. |
| Permission lease, renewal, margin | 10 s, every 3 s, 1 s | A lost authority service closes audio after at most 9 s. A withdrawal of consent does not wait for this; see section 5. |
| Deadline of one command, settle time | 5 s, 5 s | After a crash a new invitation is possible after about 7 to 10 s when the media server answers: 6 s lease and 1 s sweep, or 10 s after a create or attach that was just on its way. |

The proposed targets of QR-030 to QR-034 stay as they are. The 5 s of QR-030 for a confirmed removal start at the detection of the fault. The settle time can make the proof of absence later than the removal, so both are measured separately.

**Which process holds the database access?** robotelos/robotelos#532 says that one process owns the participation, the media server's client and the voice gateway for a call. Agreed: this process gets two database roles with rights on these tables only, and a login for each. `robotelos_participation` sees one account at a time, as `robotelos_app` does. `robotelos_participation_sweeper` sees all accounts, because it has to find what crashed processes left behind. It reads only these columns, and writes nothing:
- of a call: account, call, generation, owner, epoch, `lease_until`, `store_epoch`,
- of an activation that is not `ended`: account, call, generation, provider, resource ID, state, `settle_after`, `next_check`, `created_at` (for the age in the metric).

It never reads the principal, the agent, the audience or the grant. It needs the resource names of all accounts, or it would take a live assistant of another account for a leftover. If it cannot read them, it removes nothing; the claim itself runs with the first role and one account. No login is a member of both. Neither can read conversations, goals or secrets.

**How long rows stay (open).** A row names a person's account, an agent and a call. Nothing deletes it today, because `db/AGENTS.md` allows no deletion without the owner's decision. Before a pilot with real people, the owner has to set how long these rows stay.

**Removing without a written intent.** The owner's rule is to write the intent before each external media operation. Agreed: one exception, for taking our own assistant out. Otherwise a database outage would keep an assistant in the call longer than needed.

## 7. Order of work

| Slice | Issue | Content | Proof |
| --- | --- | --- | --- |
| P1a (built) | robotelos/robotelos#533 | Migration, roles, policies, the rules of section 3, the note in ADR 0026. Nothing uses the tables yet. | pgTAP for rights, constraints and rules |
| P1b (built) | robotelos/robotelos#533 | Built: claim and takeover, renew, give back, reserve, receipt, the wish for absence, begin and finish an operation, `active`, close, and the end: after a look, or without one when nothing was ever begun. Also built: the command for the store epoch, `robotelos-migrate rotate-participation-epoch`. The whole slice is a store in Go: claim, renew, begin and finish an operation, ask for removal, take over, give back, store epoch with its command. Every transaction locks the call's row first, compares owner, epoch and store epoch under that lock, and is repeated after a deadlock (40P01). The command's instructions say that the operator runs it before any controller connects, and that new assistants wait after it. The renewal compares the store epoch; an owner whose value is old closes the audio and only cleans up. | Go tests on real PostgreSQL: two claimants at once, a stale epoch, an ended lease, another account, a row that went back in time; with two connections: a release, a takeover and a new store epoch beside a new activation or a begin |
| P2a (built) | robotelos/robotelos#533 | `voice/participation` writes through the interface `Record`, never while it holds the lock that each audio frame takes. The record is asked for each frame. `Remove` follows the rule for "proven gone". A record that hangs or fails never holds the assistant in the call: the removal is repeated until the media server has taken it. The name of a resource holds the ID of the installation. The record is in memory. | Tests in virtual time, and `voice/participation/recordtest`: the rules that every record has to pass |
| P2b-1 (built) | robotelos/robotelos#533 | `runtime/participation`: the adapter from `Record` to the store, the loop that renews the owner's lease and sees the wish for absence, and the cleanup of activations that the session does not know: those of an earlier owner, and a request whose answer was lost before a consent was taken back. No process uses it yet. | Tests in virtual time. On real PostgreSQL: `recordtest`, two owners of which the first is cut off from the database, a lost answer, a dismissal by another process, a new store epoch |
| P2b-2 (tested) | robotelos/robotelos#533 | The same with real processes. Test only: `runtime/participation/process_integration_test.go`, no change of production code. The owner is a child process of the test; the next owner runs in the test process and invites for the same call; both talk to a fake media server over HTTP that logs each request on the clock of the test. Lab times as test values: lease 6 s, renewal 2 s, margin 1 s, permission 10 s, command 5 s, settle 5 s. | Shown on PostgreSQL: the child is killed (SIGKILL) after the create is written down and before it is sent, after the create, and while its removal is held open at the media server. Then the next owner never has two of our assistants in the call, removes the old one only by its name, looks for it and creates a new one only after the command time and the settle time counted from the go to the child, touches no resource of a person, and has ended the old activation before it creates the new assistant. The child frozen (SIGSTOP) with no store call open, between the create and the attach, beyond its lease. Its permission is 1 minute, longer than the freeze, so a refusal comes from the takeover and not from an ended permission: after it wakes, while the next owner keeps its lease, its attach is refused, a new reservation is refused and not busy, its audio is closed, and no create or attach of it reaches the media server; a control without the freeze brings its attach through. The attach is refused either by the record in memory (`record.go`: the activation was silenced when the renewal saw the lost lease) or by the store (the owner check of each step), depending on timing; both were seen in runs without a mutation. The new reservation was refused by the store's owner check. The freeze case ran on Linux (golang 1.27.5 linux/amd64 container) and is set up to run in the CI integration job; it is skipped on Windows. Red under a temporary mutation: no cleanup of a leftover; no settle wait in `StartLook`; no busy refusal in `Reserve` and no index `one_open` (it fails on the check that the old activation has ended before the new create). Not shown red: the refusal of the attach after the freeze. Without the silenced check of the record the store refused it (owner check); without that check too, the lease check of `Begin`; without that one too, the state check of `Begin` (the old activation is closing). For `Reserve` the owner check of the store refused. Not shown: two logins (the tests set only a role), a freeze between `Begin` and the send, the discovery of a call whose owner stopped (P3). Limit, not fixed here: a process frozen inside a store transaction holds the lock on the row of its call, and no `idle_in_transaction_session_timeout` is set, so nobody can take the call over for the whole freeze; the test avoids that on purpose. |
| P3 | robotelos/robotelos#533 | Sweep, settlement, the two looks around the attach, `written_off` with the role or policy for the operator, metrics | A media server for tests that delays, loses and doubles commands, and a database that is set back while an assistant is live |
| P4a (built) | robotelos/robotelos#534 | The renewal of the permission in the store, in the interface `Record`, in the record in memory and in `runtime/participation`. | `recordtest` for both records. In virtual time: a lost answer, an answer after the old end, two answers in the wrong order, a claim under the same name; on the real clock, one clock that jumps. On real PostgreSQL: each lease is renewed without the other, an ended lease or permission stays ended; with two connections: beside a dismissal, a takeover and a new store epoch |
| P4b (built) | robotelos/robotelos#534 | `participation.Keep` asks the authority again and renews, and takes the assistant out when the permission ends. The lab program uses it, with an authority that verifies nothing. | In virtual time: an end without a frame, a late timer, a withdrawal, also one that was taken back, and another person while a renewal runs; the authority and the record say no, fail or hang; an authority that ignores its context; a removal beside a create and an attach, and one that fails first; the end of the context, also with a media server that does not answer. The simulation of `voice/participation` renews at random. On the real clock: one clock that jumps. `voice/phonelab`, without a media server: a call longer than three permissions, and an authority that stops answering while the people go on. `runtime/participation` on a store in memory: the same Keep. Not shown: Keep with real PostgreSQL |
| P5 | robotelos/robotelos#622, after the controller of robotelos/robotelos#532 | The same faults with two controller processes and a real media server: Asterisk first, RTPengine in robotelos/robotelos#619 | Decoded audio and the list of resources on the media server, not only rows |
| beside | robotelos/robotelos#532, robotelos/robotelos#601 | Controller, endpoint and grant; call events with cursor and generation | Their own issues |

P1 to P4 need no telephone network. They do not wait for the RTPengine proof, and it does not wait for them. The failover of the stateless Application Server is a separate proof (robotelos/robotelos#614).

Rollback: the feature is off by default. The tables are additive and can stay.
