<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Design: the participation controller

> Status: TARGET (E1 to E5 of section 2 agreed by the owner on 2026-12-21, robotelos/robotelos#532). C1a is built: `robotelos-participation` runs the sweep and the search and exports their metrics; nothing deploys it yet, and no assistant can come in. C1b is built: a dashboard and six alert rules for the metrics (`deploy/dev/grafana`); they notify nobody. C2 is built: the grant, its verifier and the comparison in the store; no process uses them yet. Everything else is open. The statements about the code in sections 1 and 2 describe `main` at 5c85801d, before C1a.

## 1. Why

A person should be able to bring their assistant into a running phone call and send it out again. The parts exist as libraries ([durable participation](design-durable-participation.md)): the record on PostgreSQL, the looks around the attach, the renewal of the permission, the sweep, the search for leftovers, the metrics and the native audio session. Since C1a, `robotelos-participation` runs the sweep, the search and the metrics. No process of the product uses the other parts. Only the lab program (`voice/phonelab`) puts an assistant into a call, with a record in memory and an authority that always says yes.

Missing are one process that joins the parts, and a proof of who may invite.

**What stands in the way.** Nobody issues that proof today: robotelos/robotelos#647 is open and waits for others. So everything except the real issuer is built and tested first, with a test issuer. The endpoint stays off by default and is for the lab only.

## 2. Decisions of the owner

All five were accepted as recommended on 2026-12-21.

### E1. Which process?

**Decided: a process of its own, `cmd/robotelos-participation`.** The voice gateway was the natural candidate, because it runs the voice session. Against it:

- The voice gateway does not start without LiveKit settings and is built with native libraries. The native session (`StartNative`) needs neither.
- Audio and data of customers reach the gateway through LiveKit. It would then also hold two database logins and the control of the media server.
- A fault or a release of one would end the calls of the other.

The voice session is shared as a library, so nothing is written twice.

### E2. How long may the assistant stay without asking the issuer again?

The durable design wants the grant and the consent checked at each renewal, every 3 s. No service can answer yet. **Decided:** the grant carries a hard end, and an operator setting limits it (lab: 10 minutes). A timer takes the assistant out at that moment. Nothing extends it; a new grant brings the assistant in again. This is a temporary deviation from the durable design: until robotelos/robotelos#647 can be asked, a consent can only be taken back by dismissing (E4).

### E3. What may the assistant do in a shared call?

The other person hears everything, and everything that is said reaches the agent as if the inviting person had said it. With an agent that has private tools, the other person could use them. The data plane does not enforce an audience today. **Decided:**

- The controller always starts a new conversation for the call. It never accepts the ID of an existing one, so no private history is in it.
- Only agents on a list of the operator are let in, and only agents with public, reading tools belong on it. An empty list refuses all.
- In the lab, the conversation runs under a configured test account. Later the issuer gives a credential for this one call, which can be renewed. Today's tokens for a conversation last 5 minutes, which is shorter than a stay. No credential is ever in the body of a request.
- Enforcing the audience in the data plane becomes an issue of its own and a condition for any real use. robotelos/robotelos#532 allows this split; its acceptance case moves there by name.

### E4. May the other person send the assistant out?

As the parts are today they can only hang up. **Decided: yes**, with a grant of its own kind that can only dismiss, for either person.

### E5. CLI, MCP and UI

**Decided:** together with the real issuer. Before that nobody outside the lab can get a grant.

## 3. The parts

```
 HTTP endpoint ──> Admission ──> Calls ──> one Visit for each call ──> media server, voice session
   (off by default)    │                        │
             Verifier, Call source      record on PostgreSQL
 Upkeep: sweep, search for leftovers, metrics (always on)
```

| Part | One job | Reuses |
| --- | --- | --- |
| Upkeep | Runs the sweep and the search, exports the metrics, says when the first search is done | `Sweeper`, `Leftovers`, `participationmetrics` |
| Verifier | Turns a signed grant into facts, or refuses | `runtime/internal/domain/participationgrant`; the key handling is `runtime/internal/domain/jwks`, shared with the intake grant |
| Call source | Says for a call: account, generation, room, and which channel is which person | new; see below |
| Admission | Compares grant, call and path. Starts nothing | |
| Visit | The life of one assistant, from the claim of the call to its release | `Session`, `Keep`, `StartNative`, and `Own` through an injected function |
| Calls | Which visits run here, how many may run, the end at shutdown | |
| Room, Notice, Conversations | Audio leg, notice to both people, connection to the agent | taken out of `voice/phonelab` |

**Where the code lives.** The Visit and its ports are in `voice/`, so the lab program uses the same Visit and the order of the steps exists once. `voice/` must not import the database code, so the claim of the call is handed in. The process is a new component in `runtime/`, with a small `main` in `cmd/`.

The verifier is in `runtime/internal/domain`. `rt-participation` may import `rt-domain`, because the controller verifies the grants of the issuer; `rt-domain` imports only `api` and `rt-shared`. The mapping from a grant to the record is in `runtime/participation` (`EntryOf`, `StoreRequest`, `Holds`), with one encoding of the other person.

**Interfaces** exist only where there is a second implementation: at least the real one and one for tests in virtual time.

**The call source is not the media server.** Asterisk gives channel names, but not who they are, and no generation. In the lab, the program that makes the room also writes down who is who. For an operator it is the trusted network integration of robotelos/robotelos#611. The controller asks this source over an authenticated connection that the operator configures; nobody writes into the controller's tables. This is a proposal; its details are to be agreed before C4. No entry is a refusal. The media server is then asked who is in the room: these two people and our own leg are allowed. A missing person, somebody else, or no room is a no. No answer is no answer, and extends nothing.

**Concurrency.** Each visit has one goroutine that owns its state; others send it a wish and never change it. `Keep` and the renewal of the lease run beside it. A visit ends only when the record knows that the assistant is gone. A limit bounds the visits at once; more get "busy", not a queue.

## 4. The grant

A compact JWT signed with ES256. The header has `typ` `robotelos-participation+jwt` and a `kid`. It has exactly one audience, `robotelos-participation:<installation>`, and the configured issuer. So no other token is accepted here, and it is no login anywhere else.

| Claim | Meaning | Needed for |
| --- | --- | --- |
| `jti` | The ID of the grant | both |
| `iat`, `exp` | Issued and end. `exp` is after `iat`, at most 5 minutes | both |
| `nbf` | Not before | optional |
| `sub` | The holder. For an invite the inviting person, for a dismiss either person (E4) | both |
| `purpose` | `invite`, or `dismiss` | both |
| `account` | The account of the call. Canonical lowercase UUID | both |
| `principal`, `other` | The inviting person and the other one. They differ. Never taken from the body or from a caller ID | both |
| `call`, `generation` | Which call. `call` has 16 to 128 letters, digits, `_` and `-`, not only digits; `generation` is above 0. A grant for an earlier call is useless | both |
| `activation` | One invitation. Canonical lowercase UUID | both |
| `agent` | Which agent | invite |
| `audience` | Who hears the assistant in the call | invite |
| `consent_revision` | The consent of both people. 0 or more | invite |
| `stay_until` | Last moment in the call (E2). After `iat`, at most `iat` plus the operator's longest stay | invite |

A record has one account: the other person is in the same account as the inviting person (user decision of 2026-12-27). Text claims have at most 255 characters and no ASCII control characters.

The verifier does not compare `exp`, `nbf` or `stay_until` with now, so a repeat or a dismissal works with an expired grant. It does refuse an `iat` more than the leeway (5 s) in the future. The time check (`InviteUsableAt`: an invite, `exp`, `nbf`, `stay_until` still ahead) runs only when a new reservation is about to be made.

The same token, sent again, gets the same state. A newly issued grant (another `jti`) for a known activation of the call gets a conflict.

The issuer states the consent of both people. How the network proves it is open (robotelos/robotelos#647, robotelos/robotelos#611). The record holds the grant's ID, never the token. The session counts consent revisions from 0 for itself today; it needs a way to start from the verified consent and its revision.

## 5. How it works

**Invite.** `POST /v1/call-participations`, with the grant as bearer token. This order is to be built in C4; today it is a comment in `runtime/participation/grant.go` and the functions that it names.
1. Verify the grant (signature, issuer, type, audience, claims). The activation of the path is that of the grant, and the purpose is invite.
2. Look the activation up in the record under the grant's own account, call and generation: `StoreRequest` with the key of these three, permission 0 and no names, then `Compare`, which checks only the fields of the stored digest. The same request gets its state, another one a conflict (409). This needs no current call, so it works also after the call and after the expiry, and from any replica. Nothing is written.
3. Only when the record does not know it: refuse with 503 until the first search for leftovers is done and while the process stops. Then check the time (`InviteUsableAt`), that the agent is on the operator's list, and the grant's account, call and generation against the current key of the call source (`ForCall` inside `EntryOf`). Up to here nothing was written, and the media server was only read.
4. Claim the call, reserve in the record through `EntryOf`, start `Keep`. The permission is at most what is left until `stay_until`. Answer 202 with the state. The notice is not waited for. If another replica has finished the same activation in the meantime, answer with its state, start nothing and give the call back.
5. Give the notice to both people. Connect to the agent meanwhile, to save time.
6. Create the audio leg, look, attach, look again, open the audio.

When another process holds the call and the record has no row yet, the answer is "pending, repeat". When an older assistant of the call is not proven gone, it is "busy", and this process keeps the call until it is clean.

**The notice.** The lab makes a second leg for it and hears it at its own phones. A real controller has no phones, and after a crash nobody would find that leg. So the notice is a port (`voice.Notice`) that takes the language, and for Asterisk (`asterisk.BridgeNotice`, built) the media server plays it into the room itself, from a sound file that the operator installs for each language. That leaves no leg of ours behind.

- Before it plays, it looks the sound up and requires exactly the language that was asked for. There is no fallback: Asterisk 20.6 falls back to another language by itself and still reports "done" (read in its source). A missing sound or language means no assistant.
- It subscribes its own application to the bridge and registers for the playback before the play request. The one reader of the event stream hands the end of the playback to it (`asterisk.Playbacks`). Not yet shown: that the subscription ends with the bridge, so that a later notice on a new bridge of the same application still gets its events.
- Only "done" within the operator's limit counts. A lost event stream, the limit, another state or an ended context mean no assistant, and the playback is stopped.

Limits: "done" is also what Asterisk reports for a playback that somebody with the ARI login stopped, so it is not proof that the sound ran to its end. A file removed between the look and the playback could make Asterisk fall back, which cannot be told apart. And it is no proof that a person heard the notice. The Asterisk mixer lab has tests for the notice, the refused language, the lost stream and the stopped playback on Asterisk 20.6.0, also that the player is never listed as a member of the room.

Open: where the language comes from in production. It is decided with the Visit in C3b. A standards-based media server (an IMS MRF, for example with the announcements of RFC 4240 or the IVR package of RFC 6231, or RTPengine) would be a further implementation of the same port; this is not yet researched.

**State and dismissal.** `GET` and `DELETE /v1/call-participations/{activation}`, also with an expired grant, because taking out is the safe direction. Both work before the first search is done. The holder has to be one of the two people of the grant; account, call, generation, activation and the inviting person have to match the record, and the other person has to match the stored digest (`Holds`). The grant itself may be another one, because a grant to dismiss (E4) has its own ID. A dismissal closes the audio at once at the owner. On another replica it is a wish in the row, which the owner sees at its next renewal, up to 2 s later. The database notification of the durable design would make this fast; it is **not built** (C5). A dismissal that comes before the reservation finds no row: the answer is "pending, repeat", never success.

**While it runs**, the assistant stays only while the stay has not ended and the two people, and nobody else beside our own leg, are in the room. After a lost answer the audio closes after at most 9 s with the lab values. A hang-up is noticed by asking, within a few seconds, until robotelos/robotelos#601 brings events.

**Shutdown.** Take no more invitations, dismiss all visits, wait for the proof with a limit, give the calls back, then end the upkeep. An assistant is not handed over to another process. What is left after the limit, or after a crash, is taken out by the sweep of another replica or of the restarted process.

**Database.** Two logins, as agreed. At the start the process checks each login like the operator's login is checked today: no superuser, no bypass of row-level security, no member of another role. It also checks the version of the tables, and that both logins see the same database. Built in C1a (`participationstore.ProveLogins`). Every request carries its account, so one process serves several accounts and sees one at a time, except the search.

**Media server.** The process registers its own application at Asterisk, one for each replica, and is not ready to take invitations without that connection. By reading the source of Asterisk 20.6, the leg of a stopped replica stays in the room and can be listed and removed by the others. C1a showed it in a lab on Asterisk 20.6.0 (`TestTheProcessCleansUpOnTheRealAsterisk`), with two legs. The first leg had a row: it stayed in the bridge of the other application after its WebSocket had closed, and the sweep removed it through the name in its row. The second leg was in no bridge and had no row: the search found it by listing and removed it. The test was run locally on Asterisk 20.6.0; it is part of the Asterisk mixer lab job.

## 6. What an operator sets

`ROBOTELOS_PARTICIPATION_*`: two database addresses, the installation ID, address and login of the media server, and the times, without defaults. For the endpoint: the switch (off by default), the issuer and its key address, the list of agents, the longest stay, the number of assistants at once, the audio address and ports of this replica, the speech provider, the address of Robotelos. The switch without one of these stops the start. With the switch off, the process still cleans up and reports.

Logs never contain a grant, a person or what was said.

## 7. Order of work

| Step | Content | Proof |
| --- | --- | --- |
| C1a (built) | The process with the upkeep: sweep, search, database checks, metrics, health. No assistant can come in | Child processes on PostgreSQL and the lab's Asterisk: a leftover of a killed owner is removed and the metrics show it, with one and with two such processes; each wrong login is refused |
| C1b (built) | Dashboard and alerts | The queries match the metrics that the process really exports |
| C2 (built) | The grant: format, verifier, refusals, and the comparison of the whole request in the store. A test issuer only in test code | Unit tests: each wrong field alone is refused, and keys change. Tests on PostgreSQL: the comparison of the whole request |
| C3a-1 (built) | ARI events and bridges in the ARI client, used by the lab program and the mixer lab | The tests of the lab program and of the ARI client; the mixer lab on the real Asterisk |
| C3a-2 (built) | The notice as a port, with the lab's implementation and Asterisk's | The tests of both; the mixer lab on the real Asterisk |
| C3a-3 | The lab program's channels mapped by phone identity, taken from StasisStart. It needs a captured StasisStart from the IMS lab | The spoken lab call stays green |
| C3b | The Visit; room, conversations and call source as ports | At most one assistant in a call in virtual time; every step fails once; the same on PostgreSQL |
| C4 | The endpoint, off by default, and the wiring | The acceptance list of robotelos/robotelos#532 without the audience case, with decoded audio on the real Asterisk; two controllers with the same and with different invitations at once; a dismissal that overtakes its invitation |
| C5 | A dismissal on another replica reaches the owner by a database notification | Both ways measured, also with a lost notification |
| C6 | Helm, off by default | Installed in the local cluster, with its network rules |

C1a and C2 do not depend on each other. Each step is a pull request of its own. After them: robotelos/robotelos#647 (issuer, live question, CLI, MCP, UI), robotelos/robotelos#601 (hang-up events) and P5 of robotelos/robotelos#622.

## 8. What this does not give

- No invitation by a real person before robotelos/robotelos#647, robotelos/robotelos#611 and the enforced audience.
- No voice minutes: native sessions record no usage today. Needed before a pilot.
- No audit of dismissals and refusals. The record says who invited; refusals are only counted. Needed before a pilot.
- A stolen grant that was not used yet can be used once until it expires (minutes). After that it only shows the state or takes the assistant out.
- A dismissal that found no row leaves no trace. The person has to repeat it.
- No proof that a person heard the notice.
- No seamless move of a running assistant to another process.
- No promise about the time to leave: QR-030 is not agreed.
- The accepted limit of the search stays: the right installation ID with the wrong database removes live assistants of that installation.
