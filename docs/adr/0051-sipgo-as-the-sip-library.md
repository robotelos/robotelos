# ADR 0051: sipgo as the SIP library, behind one package

- **Status:** Accepted, 2026-12-15. Decision owner: Robert Winkler. The choice of sipgo (decision 1) was made by the owner in conversation. Decisions 2 to 6 are defaults written by the agent. They were accepted with this document and were not reviewed one by one. Amended 2026-12-16 (owner, robotelos/robotelos#621): tests of the Application Server read and write SIP without sipgo. Amended 2026-12-17 (robotelos/robotelos#731): `voice/softphone` is a second importer of `sipgo/sip`, see "Second importer: the softphone". Amended 2026-12-18 (robotelos/robotelos#731): `voice/softphone` also imports `github.com/wmnsk/milenage` for the AKA calculation, see "AKA in the softphone". Amended 2026-12-18 (robotelos/robotelos#731): the softphone registers itself, see "Registration in the softphone".
- **Implemented:** partly (2026-12-16, robotelos/robotelos#542). The IMS Application Server imports the message package `sipgo/sip` in `ims/isc`. See "First product import".
- **Date:** 2026-12-15
- **Scope:** Which Go library Robotelos uses for SIP, the protocol that sets up and ends phone calls. This ADR covers the first topology of [ADR 0048](0048-ims-assistant-participation-and-call-control.md), where an external mixer connects the two people. It does not cover audio transport or who may add the assistant.
- **Depends on:** [ADR 0008](0008-license-strategy.md), [ADR 0048](0048-ims-assistant-participation-and-call-control.md).
- **Drivers:** robotelos/robotelos#531, [Epic #449](https://github.com/robotelos/robotelos/issues/449).
- **Evidence:** the [signaling study](../architecture/ims-signaling-reuse-study.md), the [signaling spike run 49565686265](https://github.com/robotelos/robotelos/actions/runs/49565686265), and a dependency check in a throwaway checkout on 2026-12-15 (see "Evidence").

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

- **Only the message package is used.** The Application Server forwards each message without memory, so `ims/isc` imports `github.com/emiago/sipgo/sip` and reads the UDP socket itself. The transport, transactions and timers of sipgo stay unused. The consequence "Robotelos does not write its own SIP parsing, transport, transactions and timers" does not hold for the UDP socket of this command. It has not run against an IMS core.
- **sipgo reads, `ims/isc` writes.** With its default header parsers, sipgo changes headers when it writes a parsed message. Seen with v1.7.5: a repeated URI parameter is dropped, a `Record-Route` list is split, compact header names become long, a display name gets quotes, a `Contact` address gets angle brackets, and a `Via` entry with a quoted parameter is damaged or refused. So `ims/isc` lets sipgo find the headers and the body, and writes the received text again (`TestARequestKeepsEveryOtherByte`).
- **Some text is checked without sipgo.** sipgo accepts text that another reader can understand in another way, for example a bare line feed inside a header or a quote inside a `Route` address. `ims/isc` therefore has its own strict checks of the start line, the line ends, the header names and the two `Route` entries it needs (`TestHostileInputsAreNotForwarded`). This is an exception to the consequence that Robotelos does not write its own SIP parsing.
- **Read by Kamailio.** On 2026-12-16 a reviewer gave 20 requests that the Application Server had sent on to Kamailio 5.6.3 in a container, with only its parser and routing, not an IMS core. It read the right next address in all 20. Of 1,430 randomly changed messages, 23 were read differently. In the 15 of them that were looked at, Kamailio could not read the `Route` header, and none named a foreign host. The test is not in the repository.
- **Modules.** `go.mod` got sipgo v1.7.5, `gobwas/ws` v1.5.0 and `gobwas/httphead` v0.1.0. `icholy/digest` is not needed for `sipgo/sip`. No other version changed.
- **The import test** is `internal/architecture/sipgo_import_test.go`. It allows only `sipgo/sip`, and only in `ims/isc`.
- **Checks on 2026-12-16** (decision 6): `scripts/dependency-licenses.ps1` passed for `./...`. `govulncheck` found no vulnerabilities in `cmd/robotelos-ims-as` and `ims/...`. `make check` was run on a Windows machine that other work kept busy. It stopped at the tests: 197 packages passed and 11 failed, 22 tests, nearly all with database or start timeouts and none in the new packages. The same steps passed in CI on Linux for this pull request. Vet and lint passed on their own.

## Second importer: the softphone

Amended 2026-12-17 with robotelos/robotelos#731.

- **`voice/softphone` imports `github.com/emiago/sipgo/sip`.** It is the second package that may. The import test (`internal/architecture/sipgo_import_test.go`) allows `sipgo/sip` in `ims/isc` and `voice/softphone`, and nothing else of sipgo anywhere. `ims/isc` is unchanged.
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
- **Flow.** The first REGISTER has the empty AKA form (`nonce=""`, `response=""`). The phone answers a 401 with RES, or with AUTS and then answers the next challenge with RES. After a wrong MAC it sends one REGISTER with an empty response and stops. One Register sends at most three REGISTERs. An unchallenged 200 to the first REGISTER is refused. A 200 to a de-REGISTER counts as done even when no challenge came. Without a final answer (the context ended or Timer F fired) the outcome is unknown, and the state is `Failed`.
- **Socket.** The registration holds the SIP socket, with its port, from the first Register until Unregister succeeds or `Close`. Calls go out from the registered contact over the Service-Route of the 200.
- **Logging.** The logger handed to sipgo passes only the message and the transaction keys, states and addresses. sipgo logs a datagram it cannot parse whole (`transport_udp.go`, v1.7.5), and a 401 may carry the nonce and, from some cores, CK and IK.
- **Deviations:**
  - No IPsec security association (sec-agree, TS 33.203). A missing Security-Server header is accepted. A P-CSCF that requires sec-agree refuses the phone. This is robotelos/robotelos#739.
  - UDP only. A REGISTER larger than 1,300 bytes is refused before it is sent, like the INVITE.
  - No refresh. The phone does not renew a registration before it expires and sends no keep-alive. After the granted time, Dial fails with `ErrNotRegistered`, while `Registration` still reports `Registered` with the past deadline. Refresh follows in a later pull request of robotelos/robotelos#731.
- **Scope:** tested against a registrar in the test files that reads SIP without sipgo, and against digest values from RFC 2617 and from Python's `hashlib`. It has not run against an IMS core.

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
