# ADR 0051: sipgo as the SIP library, behind one package

- **Status:** Accepted, 2026-12-15. Decision owner: Robert Winkler. The choice of sipgo (decision 1) was made by the owner in conversation. Decisions 2 to 6 are defaults written by the agent. They were accepted with this document and were not reviewed one by one. Amended 2026-12-16 (owner, robotelos/robotelos#621): tests of the Application Server read and write SIP without sipgo. Amended 2026-12-17 (robotelos/robotelos#731): `voice/softphone` is a second importer of `sipgo/sip`, see "Second importer: the softphone". Amended 2026-12-18 (robotelos/robotelos#731): `voice/softphone` also imports `github.com/wmnsk/milenage` for the AKA calculation, see "AKA in the softphone". Amended 2026-12-18 (robotelos/robotelos#731): the softphone registers itself, see "Registration in the softphone". Amended 2026-12-18 (robotelos/robotelos#731): the softphone refreshes and recovers its registration, see "Refresh and recovery".
- **Implemented:** partly (2026-12-16, robotelos/robotelos#542). The IMS Application Server imports the message package `sipgo/sip` in `ims/internal/isc`. See "First product import".
- **Date:** 2026-12-15
- **Scope:** Which Go library Robotelos uses for SIP, the protocol that sets up and ends phone calls. This ADR covers the first topology of [ADR 0048](0048-ims-assistant-participation-and-call-control.md), where an external mixer connects the two people. It does not cover audio transport or who may add the assistant.
- **Depends on:** [ADR 0008](0008-license-strategy.md), [ADR 0048](0048-ims-assistant-participation-and-call-control.md).
- **Drivers:** robotelos/robotelos#531, [Epic #449](https://github.com/robotelos/robotelos/issues/449).
- **Evidence:** the [signaling study](../architecture/ims-signaling-reuse-study.md), the [signaling spike run 49565686265](https://github.com/robotelos/robotelos/actions/runs/49565686265), and a dependency check in a throwaway checkout on 2026-12-15 (see "Evidence").

## In short

**Problem.** To take part in calls on an operator's phone network, Robotelos has to speak SIP, which has many rules for timers and repeated messages. A library should own those rules, and Robotelos the call identity and the permissions.

**Options.**

- sipgo (chosen)
- Sippy Go B2BUA

**Decision.** Robotelos uses sipgo in a pinned version, and only one package imports it. The ids and types of SIP do not leave that package.

## Context

Robotelos needs to speak SIP to take part in calls on an operator's IMS network (the phone core of a mobile or fixed operator). SIP has many rules for repeated messages, timers and messages that cross on the way. A library should own these rules. Robotelos should own the call identity, the permissions and the assistant's participation.

The study compared two Go candidates: sipgo and the Sippy Go B2BUA. A B2BUA is a program that sits in the middle of a call and owns both call legs.

## Decision

1. **Use sipgo v1.7.5** (`github.com/emiago/sipgo`) as the SIP library for the first topology.
2. **Pin `github.com/gobwas/ws` to v1.5.0 or later in `go.mod`.** sipgo v1.7.5 itself asks for v1.3.2. That version has the known vulnerability [GO-2026-6940](https://pkg.go.dev/vuln/GO-2026-6940), which v1.5.0 fixes.
3. **One package imports sipgo.** A test in `internal/architecture` fails if another package imports it, like the [test for the A2A library](../../internal/architecture/a2a_import_test.go). The test is added with the first product import (robotelos/robotelos#542). Lab code under `scripts/testdata` is excepted.
4. **Protocol state stays inside that package (the SIP adapter).** SIP Call-IDs, tags, dialog IDs and sipgo types do not leave it. A dialog is the SIP state that two endpoints share for one call leg.
5. **Pin an exact version of sipgo** and read the release notes before each upgrade.
6. **Conditions at the first product import:** run `pwsh scripts/dependency-licenses.ps1` and `make check` again with the real dependency graph, and record the result in this ADR.

## Evidence

### Four hard cases

Both candidates ran the same four SIP test cases in [run 49565686265](https://github.com/robotelos/robotelos/actions/runs/49565686265). The results below were read from the files of that run.

| Case | sipgo | sipgo with ws v1.5.0 | Sippy |
| --- | --- | --- | --- |
| `bye-before-ack`: the hang-up arrives before the caller confirms the answer | passed | passed | failed |
| `cancel-before-answer`: the caller cancels while the phone rings | passed | passed | passed |
| `cancel-late-answer`: the answer arrives after the caller cancelled | passed | passed | failed |
| `forked-success`: two endpoints answer the same call | passed | passed | failed |
| Total | 4 of 4 | 4 of 4 | 1 of 4 |

This was not an equal comparison:

- The sipgo test program contains cleanup code that we wrote: `releaseLateAnswer` and `releaseLosingBranches` in [sipgo-smoke.go](../../scripts/testdata/ims-signaling/sipgo-smoke.go). The product needs its own version of this cleanup.
- Sippy ran as its own example program, without changes. The result does not show what Sippy can do with similar cleanup code.

### Version, licenses and build

- The tested commit `2b7047b9adb8` is identical to the release tag v1.7.5 (2026-12-05).
- A throwaway checkout of `main` at `8f708137` added sipgo v1.7.5 and ws v1.5.0. `go mod tidy` added four lines to `go.mod` and changed no existing module:

| Module | Version | License |
| --- | --- | --- |
| `github.com/emiago/sipgo` | v1.7.5 | BSD-2-Clause |
| `github.com/gobwas/httphead` | v0.1.0 | MIT |
| `github.com/gobwas/ws` | v1.5.0 | MIT |
| `github.com/icholy/digest` | v1.2.0 | MIT |

- The license script passed for `./...` of the product module, including a small probe package that imports sipgo.
- `govulncheck` v1.9.0 found no vulnerabilities. It checked only the probe package, which imports `sipgo` and `sipgo/sip`.
- The build without CGo (no C compiler needed) worked for linux/amd64 and linux/arm64. `go test ./internal/architecture` passed.
- `make check` was not run.

### Maintenance

- One author wrote 540 of the sipgo commits. The next contributor has 10. There were four releases since 2026-11-01.
- One of sipgo's own tests, `TestIntegrationDialog`, fails from time to time with `No ACK received`. It failed in one of the two sipgo jobs in each of the runs [49565686265](https://github.com/robotelos/robotelos/actions/runs/49565686265) and [49565694325](https://github.com/robotelos/robotelos/actions/runs/49565694325), in the second run with ws v1.5.0, the setup chosen here. The workflow reports this test but does not stop on it. One known cause is a hang-up that arrives before the caller's ACK (the message that confirms the answer): sipgo then returns an error, although both call legs still end (see "CANCEL and ACK ordering evidence" in [ADR 0048](0048-ims-assistant-participation-and-call-control.md)).

## First product import

Added 2026-12-16 with robotelos/robotelos#542, the IMS Application Server.

- **Only the message package is used.** The Application Server forwards each message without memory, so `ims/internal/isc` imports `github.com/emiago/sipgo/sip` and reads the UDP socket itself. The transport, transactions and timers of sipgo stay unused. The consequence "Robotelos does not write its own SIP parsing, transport, transactions and timers" does not hold for the UDP socket of this command. It has not run against an IMS core.
- **sipgo reads, `ims/internal/isc` writes.** With its default header parsers, sipgo changes headers when it writes a parsed message. Seen with v1.7.5: a repeated URI parameter is dropped, a `Record-Route` list is split, compact header names become long, a display name gets quotes, a `Contact` address gets angle brackets, and a `Via` entry with a quoted parameter is damaged or refused. So `ims/internal/isc` lets sipgo find the headers and the body, and writes the received text again (`TestARequestKeepsEveryOtherByte`).
- **Some text is checked without sipgo.** sipgo accepts text that another reader can understand in another way, for example a bare line feed inside a header or a quote inside a `Route` address. `ims/internal/isc` therefore has its own strict checks of the start line, the line ends, the header names and the two `Route` entries it needs (`TestHostileInputsAreNotForwarded`). This is an exception to the consequence that Robotelos does not write its own SIP parsing.
- **Read by Kamailio.** On 2026-12-16 a reviewer gave 20 requests that the Application Server had sent on to Kamailio 5.6.3 in a container, with only its parser and routing, not an IMS core. It read the right next address in all 20. Of 1,430 randomly changed messages, 23 were read differently. In the 15 of them that were looked at, Kamailio could not read the `Route` header, and none named a foreign host. The test is not in the repository.
- **Modules.** `go.mod` got sipgo v1.7.5, `gobwas/ws` v1.5.0 and `gobwas/httphead` v0.1.0. `icholy/digest` is not needed for `sipgo/sip`. No other version changed.
- **The import test** is `internal/architecture/sipgo_import_test.go`. It allows only `sipgo/sip`, and only in `ims/internal/isc`.
- **Checks on 2026-12-16** (decision 6): `scripts/dependency-licenses.ps1` passed for `./...`. `govulncheck` found no vulnerabilities in `cmd/robotelos-ims-as` and `ims/...`. `make check` was run on a Windows machine that other work kept busy. It stopped at the tests: 197 packages passed and 11 failed, 22 tests, nearly all with database or start timeouts and none in the new packages. The same steps passed in CI on Linux for this pull request. Vet and lint passed on their own.

## Second importer: the softphone

Amended 2026-12-17 with robotelos/robotelos#731.

- **`voice/softphone` imports `github.com/emiago/sipgo/sip`.** It is the second package that may. The import test (`internal/architecture/sipgo_import_test.go`) allows `sipgo/sip` in `ims/internal/isc` and `voice/softphone`, and nothing else of sipgo anywhere. `ims/internal/isc` is unchanged.
- **The phone uses the transport and the transactions of `sipgo/sip`.** It owns the UDP socket on its bound address and hands it to the transport layer; that socket drops packets from any IP other than the proxy's and does not pass on read errors other than a closed socket, because the read loop of sipgo ends on any error. The transaction layer repeats requests and answers, acknowledges final answers other than 2xx, and keeps the timers. The root package of sipgo and its dialog code stay unused.
- **The phone owns its dialog handling.** It writes INVITE, ACK, CANCEL and BYE itself, with the route of the registration and later the route set of the answer. A 2xx that is repeated gets the same ACK again. A 2xx of another fork gets an ACK and a BYE of its own. A 2xx that crosses the CANCEL opens the dialog, which the phone then ends with a BYE. This is the cleanup that the consequences below ask for when a role owns dialogs.
- **Size.** The transport of sipgo refuses a UDP message larger than 1,300 bytes. The phone checks the INVITE before it sends it and says so.
- **Tests of the phone read SIP without sipgo**, with the parser the phone had before (in the test files), so that a mistake of sipgo is not hidden by sipgo on both sides.
- **Not covered:** TCP, and a hang-up that arrives before the ACK. REGISTER with IMS AKA was added later, see "Registration in the softphone".

### AKA in the softphone

Amended 2026-12-18 with robotelos/robotelos#731.

- **`voice/softphone` imports `github.com/wmnsk/milenage` v1.2.1** (MIT, imports only the standard library) for the AKA calculation of IMS registration (RES, or AUTS on a sequence number that is out of range). The import test (`internal/architecture/softphone_import_test.go`) allows it in `voice/softphone`. This is not a SIP library; it is recorded here because the softphone's allowed imports are recorded here.
- **Scope:** checked against test set 1 of 3GPP TS 35.208 only, and against a reference MILENAGE in the test file. It has not run against an IMS core. REGISTER uses it since the amendment below.

### Registration in the softphone

Amended 2026-12-18 with robotelos/robotelos#731.

- **Over `sipgo/sip`, written by the phone.** A phone with `Config.Subscriber` registers itself. It writes each REGISTER itself (TS 24.229 5.1.1.2, the IMS AKA digest of RFC 3310) and sends it with the transactions of `sipgo/sip` on the phone's own SIP socket, as it does for INVITE. The root package of sipgo, its client and its digest code stay unused. The phone computes the MD5 digest itself, with RES as the password.
- **Flow.** The first REGISTER has the empty AKA form (`nonce=""`, `response=""`). The phone answers a 401 with RES, or with AUTS and then answers the next challenge with RES. After a wrong MAC it sends one REGISTER with an empty response and stops. One exchange sends at most three REGISTERs; a 423 answered once with its Min-Expires starts a second exchange, so one Register sends up to six. An unchallenged 200 to the first REGISTER is refused. A 200 to a de-REGISTER counts as done even when no challenge came. Without a final answer (the context ended or Timer F fired) the outcome is unknown, and the state is `Failed`.
- **Socket.** The registration holds the SIP socket, with its port, from the first Register until Unregister succeeds or `Close`. Calls go out from the registered contact over the Service-Route of the 200.
- **Logging.** The logger handed to sipgo passes only the message and the transaction keys, states and addresses. sipgo logs a datagram it cannot parse whole (`transport_udp.go`, v1.7.5), and a 401 may carry the nonce and, from some cores, CK and IK.
- **Deviations:**
  - No IPsec security association (sec-agree, TS 33.203). A missing Security-Server header is accepted. A P-CSCF that requires sec-agree refuses the phone. This is robotelos/robotelos#739.
  - UDP only. A REGISTER larger than 1,300 bytes is refused before it is sent, like the INVITE.
  - No keep-alive. The phone sends no keep-alive (RFC 6223) and does not follow a NAT mapping (`rport`); see "Refresh and recovery".
- **Scope:** tested against a registrar in the test files that reads SIP without sipgo, and against digest values from RFC 2617 and from Python's `hashlib`. It has not run against an IMS core.

#### Refresh and recovery

Amended 2026-12-18 with robotelos/robotelos#731.

- **Upkeep.** After Register succeeds, one goroutine per registration refreshes it 600 s before it ends when more than 1,200 s were granted, else at half the time granted (TS 24.229 5.1.1.4.1). The refresh is the next REGISTER of the same registration: same Call-ID, Contact user part, From tag and Request-URI (the home domain), `Expires` of `Subscriber.ExpiresSeconds` or 600,000 (or the longer Min-Expires learned from a 423), `Supported: path`, the next CSeq and a new branch. A 200 updates the expiry, the Service-Route and the associated URIs. Unregister and `Close` stop the goroutine and wait for it before the de-REGISTER; a refresh under way ends without an outcome. Dial works during a refresh, and a call is not touched by one.
- **Clocks.** The time since a grant is the longer of the time on the wall clock and on the monotonic clock. A wall clock that jumps forward, for example after the device slept, brings the refresh forward and ends the registration for Dial earlier; a wall clock set back does not extend it. The goroutine reads the clocks again at least once a minute.
- **Outcomes of a refresh.** `Registered` on a 200 that grants time. `Recovering` (sent again after a backoff) on no final answer (Timer F), a REGISTER that could not be sent (any error of starting its transaction; RFC 3261 8.1.3.1 counts a transport error as a 503), 403, 408, 480 and every 5xx. `Failed` at once on everything else: a failed AKA or a wrong MAC, an unchallenged 200, a 200 that grants no time, a challenge that comes again or a third 401, a REGISTER too large for UDP, 400, a 401 after the answer, any other 3xx or 4xx, and 6xx. A 423 is answered once more with its `Min-Expires` when that asks for more than was asked; otherwise it fails. This holds for Register as well as for a refresh (TS 24.229 5.1.1.2.1: the UE "shall" send another REGISTER with at least the `Min-Expires`). The phone keeps that `Min-Expires` and asks for it in every later refresh of the registration, so a refresh costs no 423 again; the next Register asks for `Subscriber.ExpiresSeconds` again. A REGISTER that could not be sent fails Register and Unregister at once with that error, as before; only a refresh retries it. A retry goes out from the same SIP socket, bound at the first Register: a phone whose address changed (another network) keeps failing until the registration is `Failed`. Rebinding is left to a later pull request of robotelos/robotelos#731. The backoff follows RFC 5626 4.5 with a base time of 30 s and a maximum of 1,800 s: a random time between 50 and 100 % of `min(1800, 30 * 2^failures)`, and at least the `Retry-After` of the answer (delta-seconds only, at most 1,800 s; a date, a negative number or anything else is ignored). After five recovery attempts in a row fail, the registration is `Failed`. While `Recovering`, Dial fails with `ErrNotRegistered`, Register with `ErrRegistered`, and the binding of the last grant stays in the network until it expires. `Registration.Err` says why the registration is `Failed` or `Recovering`; it carries no nonce, digest answer, RES or key.
- **Listener.** `Listener.RegistrationChanged` hears of each change from one goroutine of the phone, which the first Register starts and which ends after it has told the final state of Unregister or `Close`. Only the latest state is certain to be told: states between may be skipped while a callback runs. The callback is never called from the upkeep goroutine or under a lock of the phone, so it may call Register, Unregister and `Close`.
- **Deviations:**
  - The refresh carries the empty `Authorization` of the first form, not the last nonce and response (TS 24.229 5.1.1.4.2). Without a security association the S-CSCF takes an unprotected REGISTER as an initial registration and challenges it (TS 24.229 5.4.1.2.1), so the phone answers the challenge as in Register.
  - **Checked in the lab (2026-12-18):** the lab core challenges an unprotected re-REGISTER with a 401 (the refresh goes out with the empty initial form, same Call-ID and Contact, next CSeq) and answers the digest with a 200. The phone still refuses an unchallenged 200 to a refresh, as it does for Register, and the registration is `Failed`; a core that behaves differently needs a decision.
  - Timer F on a refresh keeps the calls that run. TS 24.229 5.1.1.4.1 asks the UE to stop the dialogs of the flow; the phone leaves that to the call, which ends on its own when the far end is gone (media timeout or BYE).
  - The phone has one P-CSCF. It does not mark it unavailable and does not select another one; it retries the same P-CSCF after the backoff.
  - The phone sends no keep-alive. Until it does (a later pull request of robotelos/robotelos#731), a NAT mapping may expire between refreshes. The reg event subscription follows below.

#### Registration event

Amended 2026-12-18 with robotelos/robotelos#731.

- **Subscription.** After each successful Register the upkeep goroutine starts one subscription to the reg event package (RFC 3680) of the default public identity: the first P-Associated-URI of the 200, or the IMPU when that is not a `sip:` or `sips:` URI (TS 24.229 5.1.1.3). The SUBSCRIBE has its own dialog (new Call-ID and From tag), Request-URI, From and To set to that identity, `Event: reg`, `Accept: application/reginfo+xml`, `Expires: 600000`, the Service-Route as Route and the Contact of the registration; like every request it goes to the P-CSCF. It is refreshed 600 s before it ends when more than 1,200 s were granted, else at half the time, counted from the `expires` of the `Subscription-State` of a NOTIFY, else the `Expires` of the 2xx (5.1.1.3). A refresh goes in the dialog: the next CSeq, the tag, the Contact of the 2xx as Request-URI and its Record-Route reversed as Route. A 481 to a SUBSCRIBE starts a new subscription with a new dialog; another failure of a refresh keeps the subscription until its expiry (RFC 6665), checked once the backoff has passed. A registration that the phone makes again after `deactivated` or `probation` starts a new subscription with fresh state; a periodic refresh of the registration does not subscribe again.
- **End by the notifier.** A NOTIFY with `Subscription-State: terminated` ends the subscription. Its `reason` decides, after RFC 6665 4.1.3:
  - `rejected`, `noresource`, `invariant` and a reason the phone does not know: no new subscription. One log line; the registration stays `Registered`.
  - `deactivated` and `timeout`: a new dialog after the backoff of a refresh.
  - `probation`, `giveup` and no reason: a new dialog after the backoff, and at least the `retry-after` in full when one was given (it is not cut to 1,800 s). A `retry-after` above 1,800 s is not waited for by timer: no new subscription.
  - At most three ends in a row are followed by a new subscription. A 2xx alone does not reset that count; a subscription that stayed up for 60 s does. The no-retry mark and the count belong to one subscription: a registration made again starts a new one with fresh state.
  - After a no-retry the phone learns of the registration only at its refresh. A periodic refresh does not subscribe again; only a registration made again after `deactivated` or `probation` does.
- **Failures never fail the registration.** No answer, a SUBSCRIBE that could not be sent, 408, 480, 500, 503 and 504 are tried again after the backoff of a refresh, at most three SUBSCRIBE in a row; every other answer (for example 403, 404, 489, 501) ends the attempts at once. The first failure of a registration is logged as a warning, the others for debugging. The phone then learns of the registration only at its next refresh, as before.
- **NOTIFY.** sipgo hands a request to the transaction layer, which starts a goroutine for it, before the read loop of the phone sees it. So the read loop decides the answer to every NOTIFY in the order of arrival, and the goroutine of the request waits for that verdict and sends it. A NOTIFY is taken only from the IP of the P-CSCF (as all SIP) and only in the dialog of the current subscription (Call-ID, the From tag of the SUBSCRIBE as To tag, the tag of the notifier once known, `Event: reg` without an `id`): another dialog gets 481, another event 489. A NOTIFY that arrives before the 2xx of the SUBSCRIBE is taken and sets the tag of the dialog (RFC 6665 4.4.1). The CSeq must increase: a repeat (same CSeq and branch) gets the same answer and changes nothing, an older or equal CSeq gets 500 (RFC 3261 12.2.2). A reginfo whose `version` is not newer than the last one read changes nothing. A body that is not `application/reginfo+xml` gets 415; one that cannot be read gets 400 and changes nothing.
- **Reading reginfo.** `encoding/xml` in strict mode with only the five entities of XML; a DOCTYPE is skipped, so no declared or external entity is resolved. At most 64 KiB is read (over UDP no SIP message above about 1,300 bytes arrives anyway). The root must be `reginfo` with `state` `full` or `partial` and a `version`. A fuzz test checks that no input panics.
- **What counts.** Only the `<registration>` elements whose `aor` is the default public identity or the IMPU, and in them only the `<contact>` whose URI has the user part of the phone's own Contact (a random token per phone). Several in one NOTIFY: the most severe counts (rejected, then ended, deactivated, probation, shortened).
  - `registered`, `created`, `refreshed` and an `active` contact: nothing changes and no REGISTER is sent.
  - `shortened` of an active contact (5.1.1.5A): the refresh is planned from its `expires` as above, but only when that is earlier than planned; a later value is ignored. `Registration.Expires` is not changed. During the backoff of a `Recovering` registration it does not cut the backoff short: the rest is waited.
  - `deactivated` (5.1.1.7: "start the initial registration procedure"): `Recovering` with a `*NetworkDeregistered`, a REGISTER at once through the path of a refresh, counted like a failed refresh against the five recovery attempts; then a new subscription.
  - `probation`: TS 24.229 5.1.1.7 names only `unregistered`, `rejected` and `deactivated`. The phone takes RFC 3680 4.7.1 and 5.1 (try again after retry-after) and acts as for `deactivated`, after the `retry-after` (at most 1,800 s). Deviations from RFC 3680: the `retry-after` of `probation` is capped at 1,800 s, and `deactivated` and `timeout` wait the 30 to 60 s backoff although the RFC says `deactivated` should retry at once.
  - `rejected` (5.1.1.7: "release all dialogs related to those public user identities"): `Failed` with a `*NetworkDeregistered`, and the call that runs ends with that reason (BYE).
  - `unregistered`, `expired`, any other event of a terminated contact, and a terminated `<registration>` without a contact of the phone: `Failed` with a `*NetworkDeregistered` (`Event` "terminated" for the last two).
  - In both `Failed` cases the phone drops the subscription, waits up to one second until the 200 to the NOTIFY has left, and releases the SIP socket of the registration (a running call keeps it until it ends). Unregister and `Close` then succeed without sending anything; Register binds anew.
- **Own deregistration.** Unregister and `Close` stop the upkeep, which drops the subscription dialog locally before the de-REGISTER; they send no SUBSCRIBE with `Expires: 0`. A NOTIFY that arrives in that dialog while the de-REGISTER is open gets 481 and changes nothing. The SIP socket is released when the 200 to the de-REGISTER arrives, so a NOTIFY after that gets no answer at all.
- **Deviations:**
  - TS 24.229 5.1.1.6.1 keeps the reg event dialog through the de-REGISTER; the phone drops it locally before. The socket is released at the 200 to the de-REGISTER, so the final NOTIFY of the network gets no answer; the network ends the subscription on its own.
  - Only the default public identity and the IMPU count. A NOTIFY about other implicitly registered identities (for example a `tel:` URI) changes nothing.
  - No `Registration.Expires` change on `shortened`, and the version of a partial reginfo is not checked for gaps (RFC 3680 asks to fetch the full state then).
  - **Unverified:** whether the lab core accepts the SUBSCRIBE and sends NOTIFY at all has not been checked. The feature degrades quietly: a refused or unanswered SUBSCRIBE logs one warning and leaves the registration as it is. Tested only against a notifier in the test files that reads SIP without sipgo. The texts of RFC 3680 and RFC 6665 were not at hand while writing this; their clauses are cited from knowledge, those of TS 24.229 v18.6.0 from the text.

### Amendment: keep-alive behind a NAT (robotelos/robotelos#760)

A phone behind a NAT loses its registration when the NAT drops the idle UDP mapping: the next request from the network reaches no one, and a new mapping has another source port, which breaks the registration. The keep-alive keeps the mapping alive and notices when it changed.

- **Spec path (STUN, RFC 6223 and RFC 5626).** Every REGISTER, de-REGISTER included, carries a bare `keep` in its Via (TS 24.229 5.1.1.2.1 and 5.1.1.4.1). When the Via of the 200 carries `keep=N` with N > 0, the phone sends a STUN Binding request from its SIP socket to the P-CSCF at a random interval of 80 to 100 % of N, never above N (RFC 6223 5); `keep=0` means 24 to 29 s. Every 200 negotiates again (RFC 6223 4.2.2): one without a value stops the STUN. Without a negotiated value no STUN is sent (RFC 5626 8). One request is in flight at a time, retransmitted after the RTO of RFC 5389 7.2.1 (500 ms, doubled, 7 sends, 8 s after the last), with its own limit and not Timer F of sipgo. No response, or an error response, is a failure of the flow (RFC 5626 4.4.2). A response counts only when it comes from the address of the P-CSCF and carries the transaction ID of the outstanding request (RFC 5389 7.3). Its XOR-MAPPED-ADDRESS is compared with the `received` and `rport` of the Via of the 200, else with the first address a probe saw; another address is a changed flow. The STUN codec is written by hand (`voice/softphone` may import no STUN library); `FuzzReadStun` checks that no input panics.
- **Non-standard path (OPTIONS, opt-in).** `Config.OptionsKeepAlive` (off by default; `DefaultOptionsKeepAlive` is 25 s) sends a SIP OPTIONS to the P-CSCF from the SIP socket at a random 80 to 100 % of that interval, only when the 200 negotiated no STUN. Any final answer within 4 s counts; its Via `received` and `rport` are compared like the mapped address of STUN. Three probes in a row without an answer are a failure of the flow. `New` refuses it without a Subscriber and with a negative value. It exists because the lab P-CSCF answers neither STUN nor `keep` with a value.
- **Reaction.** A failure of the flow or a changed address makes the upkeep register again as `Recovering` with a `*FlowError` (a fixed reason, no address, no secret). The upkeep counts flow failures in a row: the first registers again at once; each further one waits the backoff of a failed refresh first (a random 50 to 100 % of min(1800 s, 30 s × 2^(n−1)) for the n-th), with no keep-alive during the wait; the sixth (more than the five recovery attempts) makes the registration `Failed` with the `*FlowError`, although the last REGISTER got a 200, unless Unregister or Close has taken over. The count starts again only when a probe of a registration passed: RFC 5626 4.5 counts a flow as successful when the registration succeeded and, with keep-alives in use, at least one later keep-alive response came; a 200 to the REGISTER alone does not reset it, nor does a registration that ran no keep-alive. A REGISTER after a flow failure that fails is counted on from the number of flow failures, like a failed refresh. A flow failure that a due refresh cleared, or that an outcome of the reg event outranked, does not count. In the order of severity it ranks above `shortened` and below everything the network said in a NOTIFY. The keep-alive runs only while `Registered`: it stops before every REGISTER (refresh, registration again, de-REGISTER) and before the socket is released, and starts again after each 200. Stopping waits for its goroutine and clears a failure it reported that the upkeep has not taken, so a stale one never ends a backoff.
- **STUN never reaches sipgo.** The reader of the SIP socket takes every datagram from the IP of the P-CSCF that looks like STUN (first byte below 2, at least 20 bytes, the magic cookie), also when no keep-alive runs, so sipgo never logs one ("failed to parse" at level ERROR before this change).
- **Lab probe (2026-12-18, Compose IMS lab, reported by the owner's session, not repeated here):** the P-CSCF echoes a bare `keep` without a value, ignores STUN and a CRLF keep-alive, answers OPTIONS with 200 in about 3 ms, and puts `received` and `rport` in the Via. Docker Desktop drops an idle UDP mapping of a published port, and a changed source port breaks the registration (measured 2026-12-20, see the lab results below: kept after 70 s, dropped after 110 s). So in the lab only the OPTIONS path keeps the mapping alive.
- **Target of the OPTIONS (lab finding 2026-12-20, reported by the owner's session, not repeated here).** Behind a published Docker UDP port the probe was addressed `OPTIONS sip:127.0.0.1:15760`, the P-CSCF as the phone knows it. The P-CSCF does not take that address as its own, forwards the OPTIONS to the S-CSCF, and a 408 comes back after about 10 s; the 4 s limit counts each probe lost, so after three the phone registered again with a `*FlowError` although the path was fine. An OPTIONS addressed to the P-CSCF's own address got 200 in about 3 ms. So `Config.OptionsKeepAliveTarget` (optional, host or host:port) sets the Request-URI and the To of the probe; the datagrams still go to `Proxy`, the P-CSCF stamps the top Via as before, and the comparison of `received` and `rport` and the 4 s limit are unchanged. Empty means the `Proxy` address, as before. It exists for a P-CSCF reached through an address it does not own (a published port, a NAT, a proxy in front), is not standard, and `New` takes it only with `OptionsKeepAlive` > 0. `New` checks it against an allowlist, since sipgo reads any character as a host: an IPv4 address or a DNS name of letters, digits, dots and hyphens (labels not starting or ending with a hyphen, none empty), with an optional port of 1 to 65535; IPv6, zones, quotes, separators, schemes and non-ASCII are refused.
- **Lab results (2026-12-20, own Compose project, P-CSCF UDP published on 127.0.0.1, fresh subscriber and fresh lab per run, public Milenage test set; run by the owner's session from scratch programs, not part of the repository test suite).** Reachability means a network-to-phone INVITE, through the I-CSCF and straight to the S-CSCF, which the phone answers 488. *With the probe and the target set to the P-CSCF's own address (`172.29.60.21:5060`), 5 minutes:* 13 OPTIONS, all answered 200 by the P-CSCF in under 1 ms and none forwarded; no `*FlowError`, state Registered at 0, 60, 105, 180 and 300 s; reachable (488) at every check; `received`/`rport` constant; no STUN sent. *With the probe on but without the target (first run):* the OPTIONS were forwarded and answered 408 after about 10 s, three lost probes in a row caused `*FlowError` and a new REGISTER, the state flapped through Recovering; the mapping stayed alive only because of the P-CSCF's own traffic and the re-registrations, so this setup does not show a working probe. *Negative control, probe off, no traffic after the registration:* reachable after an idle gap of 70.1 s, unreachable after 110.1 s (INVITEs got 408 and 500, the P-CSCF saw a new source port afterwards); a gap of 74.9 s in an earlier run was still reachable. So the mapping is dropped between about 75 s and 110 s of idle time; the issue text 'about 90 s' is inside that range but was not measured more finely. The phone showed Registered throughout, so a lost mapping is invisible on the phone. Not automated: these runs are not a CI test (unlike the lab tests of #716); the lab's registration-event NOTIFY went to the loopback Contact of the phone in this setup, which is a property of the setup (the phone binds 127.0.0.1) and was not investigated.
- **Unverified:** the STUN path is tested only against a fake P-CSCF in the test files that reads SIP and writes STUN without the phone's code; no real P-CSCF that negotiates `keep` was at hand. The text of RFC 5389 was not at hand; its clauses (message format, RTO, 7.3) and the test vector of RFC 5769 are cited from knowledge, those of RFC 6223, RFC 5626, RFC 3581 and TS 24.229 v18.6.0 from the text.

## Not proven

- Two sides changing the call at the same moment (re-INVITE glare).
- Session timers, which end a call that is no longer alive.
- Call transfer and replacement (REFER and Replaces).
- Recovery of calls after a process restart.
- The TLS profile (encrypted signaling) of an operator.
- Answered calls over ISC, the SIP interface between the IMS core and an Application Server, with dialog code of sipgo. The product's own Application Server has none. On one open-source core it passed calls that end with "busy" (2026-12-16) and answered and cancelled calls (2026-12-17), see [what is tested](../architecture/design-ims-application-server.md#what-is-tested-today). The earlier lab relay used only the message package `sipgo/sip`, not the dialog code of sipgo.
- Behavior under overload, and shutdown without losing running calls.
- Calls forked through a SIP router, and several final answers at the same moment.
- Forked calls before anyone has answered (early forks).
- A hang-up by the person who was called. The lab tested a hang-up by the caller.

## Use in the Application Server

The Application Server (robotelos/robotelos#542) passes calls on without memory (built with robotelos/robotelos#617, tested on one open-source core with busy, answered and cancelled calls), as the owner accepted on 2026-12-16 ([design](../architecture/design-ims-application-server.md#3-decisions-of-the-owner)). It uses only the message package `sipgo/sip` and reads the UDP socket itself. sipgo's transport, transactions and dialogs stay unused there, so the cleanup for late answers and forked calls is not needed in that component.

The independent tests of the [compatibility kit](../architecture/design-ims-as-compatibility-kit.md) read and write SIP with code of their own. A test that used sipgo on both sides would not find a mistake of sipgo.

## Consequences

- Robotelos does not write its own SIP parsing, transport, transactions and timers. Exception: the Application Server reads and writes its UDP socket itself.
- Only if a later role owns dialogs: Robotelos must write and test the cleanup for late answers and forked calls.
- Only if a later role owns dialogs: the SIP adapter must handle the `No ACK received` error when a hang-up arrives before the ACK, and still end both call legs.
- sipgo depends mostly on one person. The exact pin and the single import point limit the cost of a change or a replacement.
- The pin of ws must stay until sipgo itself asks for a fixed version.

## Alternatives considered

- **Sippy Go B2BUA.** Not chosen for the first topology. There the external mixer connects the people, so Robotelos does not need to own both human call legs. Sippy passed one of the four hard cases as its unmodified example. The tested commit needs CGo, and the project has no GitHub releases. If a later decision puts a B2BUA in the call path, both candidates are compared again.
- **Diago and Diagox.** Not allowed. Their license is MPL-2.0, which is not on the list in `scripts/dependency-licenses.ps1`.
- **LiveKit SIP.** Not chosen. The service brings LiveKit room and server parts and Redis-related dependencies, which the native telephony path must not need.
- **Our own SIP stack.** Not chosen. It would repeat a large amount of protocol work that sipgo already does.
