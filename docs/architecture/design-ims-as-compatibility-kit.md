<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Design: the compatibility kit for the IMS Application Server

> Status: TARGET | 2026-12-16 | Built: the grader with run format version 2 (robotelos/robotelos#630), and the first 16 cases of the catalog as tests against the finished program (`ims/compat`, part of robotelos/robotelos#621). They do not write a graded run yet, so no profile has a result. The owner approved the direction on 2026-12-16 ([Epic #449](https://github.com/robotelos/robotelos/issues/449), robotelos/robotelos#618 to robotelos/robotelos#623). The clauses in section 3 were read in the cited versions. The rest of the catalog still has to be mapped.

## Distributed controller recovery profile refinement

Extend applicable robotelos/robotelos#622 media/AI contract cases, not the standalone stateless SIP/ISC wire suite. With two controller replicas and an actual qualified media provider, inject concurrent activation, crash before create, crash after provider success before recording, ambiguous late create/removal, ownership takeover, stale epoch mutations, DB/network partition, independent permission expiry and event replay/resync. Observe durable intent/receipts, independent audio markers, actual provider inventory and provider-side fence or safe generation isolation/settlement. A DB rejection alone does not establish stale provider-command safety. Assert at most one live assistant, zero unintended human releases on healthy human infrastructure, no unauthorized frames admitted after local gate closure, no terminal cleanup without observed absence, no fresh admission while prior effect/access unsettled. Report pending/unreachable provider, fault detection, local gate closure, remote gate/cleanup, takeover and optional reattach separately. No automatic pass for missing evidence or claim of seamless speech migration. Distinguish standalone AS replica failover (robotelos/robotelos#614), controller recovery, IMS core and media provider portability, and shared infrastructure failures (robotelos/robotelos#615). Record versions, lease/profile parameters and fault scope; preserve existing proposed latency/cleanup budgets.

## Native RTP component boundaries (Pion and RTPengine)

The approved native IMS profile retains SIPGo for SIP signalling and the existing Pion-based `voice/rtp` adapter behind `voice.Transport` for assistant-facing RTP/PCM. RTPengine is a candidate external media anchor and processing backend, controlled by a separate scoped Go NG adapter; it is not a replacement for Pion. Human media forwarding, mixing and supported transcoding belong to the external provider. The native transport `voice/rtp` owns assistant audio packet handling, source validation, pacing, encoding/decoding and conversion to the PCM contract of the voice gateway. Reuse Pion RTP; evaluate standalone RTCP, SDP and SRTP packages only for applicable gaps (secure media remains robotelos/robotelos#613). Do not require Pion WebRTC, ICE, DTLS or LiveKit for native RTP unless a declared transport/security profile needs them.

robotelos/robotelos#619 must exercise the actual existing transport end-to-end through RTPengine, not only an experimental relay. robotelos/robotelos#622 verifies decoded independent audio, sequence/timestamp continuity, pacing, source filtering, consent revocation and cleanup; independent SIPp/raw RTP probes must not rely solely on the same transport implementation. Of these, the cases for consent and revocation are in `voice/mediatest` (`RunParticipation`) and run on a simulated mixer and on Asterisk; RTPengine does not run them yet, and the durable store is not part of them. Record codec/transcoding, backend and transport versions, and available RTCP metrics. Separate relay-only latency from transcoding/injection and AI latency. No new in-process media proxy/mixer or parallel voice transport. The [implementation plan](ims-assistant-implementation-plan.md#native-audio-who-does-what) lists the Pion packages and what each is needed for. Keep Asterisk baseline and independent trusted lifecycle; RTPengine promotion remains conditional on PoC and maintained adapter compatibility.

## RTPengine qualification refinement — 2026-12-16

RTPengine is the preferred candidate for future reference media anchoring/participation, not a mandatory dependency. Keep the Asterisk Gate A fixture and current work. robotelos/robotelos#619 must execute a pinned userspace PoC: independently decoded human audio before/during/after attach and detach, continuous assistant audio publication/injection, self-audio exclusion, consent gating, individual stream subscription and selective injection as optional profiles, idempotency, ambiguous control response reconciliation, AI crash, authoritative hang-up, repeated resource cleanup and latency/jitter/CPU measurements. Record exact build/transcoding/codec/privilege and licensing requirements. An explicit trusted signalling/call owner must anchor the human media and attest call identity, generation, membership and lifecycle; RTP timeout is diagnostic, not hang-up. The stateless AS is not that owner. The controller owns assistant resources only and cannot delete the human media session. Reuse robotelos/robotelos#622 contract tests during PoC, no second runner. If mandatory capabilities and lifecycle pass, record the decision and create a production-quality Go NG adapter issue; only promote it after the maintained adapter passes the applicable contract. Otherwise retain Asterisk and record gaps. Gate B can proceed with Asterisk once it passes robotelos/robotelos#622; keep media-provider portability separate from IMS-core portability. Evidence names backend, digest, capability profile, signalling/anchor owner and authoritative event source. No claim of production/operator suitability from the PoC alone.

## 1. What it is

The kit is a versioned list of test cases, taken from the public standards, and the tests that run them. It tells a developer or an operator which rules our [IMS Application Server](design-ims-application-server.md) (AS) and the assistant's audio path meet, which they break and which nobody has checked.

It is our own suite. It is not the original ETSI test suite, not a certification and not proof that a real network accepts the server.

Three rules hold everywhere:

1. **One grader.** The existing evidence package `protocol/protocoltest/telephony` and the commands `robotelos-e2e telephony` and `robotelos test telephony` give every verdict. The labs and tests only produce evidence.
2. **An independent other side.** A protocol test never reads or writes SIP with sipgo, because the AS uses it.
3. **Nothing missing passes.** A mandatory case without evidence, a wrong profile name or an unverified origin is never a pass.

TITAN, LiveKit, WebRTC, an IMS conference service and a B2BUA are not needed.

## 2. The assistant's way into a call

The topology of [ADR 0048](../adr/0048-ims-assistant-participation-and-call-control.md) stays: the AS passes call setups on and leaves the path after the answer. The participation controller is another process. An external media element carries the call and connects the assistant.

That element must be one we may control. The ISC interface alone gives no access to a running call. Call identity, membership and the end of the call come from the media element or from another trusted source in the network. robotelos/robotelos#619 has to show which real setups offer this. If none does, ADR 0048 is opened again.

### The provider contract (robotelos/robotelos#618)

The interfaces belong to their consumer, `voice/participation`. `voice/asterisk` is the first implementation and the reference in the lab, not a requirement for production. No second state machine is built.

| Capability | What exists | What is missing |
| --- | --- | --- |
| Resolve the call: an opaque call ID, its generation and its members | `Scope`, filled by the caller | A resolver with a trusted source. Today the bridge is a plain string. Consent has a revision, the call has no generation. |
| Say what is supported: ways to attach, audio formats, events | nothing | everything |
| Reserve and create the assistant's resource | `Session.Reserve` (local) and `AllocateResource` | a durable record (robotelos/robotelos#533); a named interface instead of a callback |
| Attach | `BridgeAttachment` | the check that it is attached is not part of the interface |
| Remove the assistant only | `ResourceInventory.Remove` | nothing |
| Report that a member left or the call ended | nothing outside tests | everything (robotelos/robotelos#601) |
| Read the current state after a lost event or a restart | `Exists`, used only while removing | a general way to compare states |

**The audio gate is not a capability of the provider.** It stays in `voice/participation`, because it must close when the provider cannot be reached. When identity, membership or state is uncertain, the gate closes and the people keep talking.

If neither the provider nor another trusted source in the network supplies a required capability, the assistant is refused before anything is created.

## 3. Standards and what applies

### Versions

| Document | Version | Used for |
| --- | --- | --- |
| RFC 3261 | June 2002 | SIP. Section 16.11 is the role of the AS. |
| 3GPP TS 24.229 (ETSI TS 124 229) | V19.7.0, 2026-08 | Clause 5.7.4, "AS acting as a SIP proxy". Its text is the same in V18.11.0. |
| 3GPP TS 23.218 (ETSI TS 123 218) | V18.0.0, 2024-05 | Clause 9.1.1.3, the proxy role; 9.1.1.5, the AS that left the path; 9.4.5, charging. |
| ETSI TS 102 027-1 | V4.1.1, 2006-07 | The questionnaire about a SIP implementation (PICS). Table A.77 has a row for stateless proxies. |
| ETSI TS 102 027-2 | V4.1.1, 2006-07 | The test purposes with their official numbers |
| RFC 3264, RFC 3550, RFC 3551 | 2002, 2003, 2003 | Offer and answer, RTP, PCMU. Not mapped yet. |
| ETSI TS 186 010-2, 3GPP TS 24.605 | V4.1.1, 2017-12; not pinned | The IMS conference service. Only for a profile that declares it. |

RFC 5393 changes the loop rules of RFC 3261. It has not been read yet.

No ETSI suite that we found has an IMS AS as the tested side. TS 102 790-2 tests the core. So the ISC cases are our own, taken from clause 5.7.4.

### Which ETSI test purposes apply

The AS declares itself in table A.77 as a proxy with stateless procedures (rows 1.1, 2.1, 3.1 and 4.1) and not with stateful ones or forking (rows 1.2, 1.3, 1.4, 2.2, 3.2 and 4.2). Each purpose of the proxy group is decided by its own status line. Only two things exclude it: the text marks it void, or it asks for a PICS item that the AS does not declare and that the standard marks as optional. An item marked as mandatory is a gap, not a reason to leave the purpose out.

The proxy group has 234 purposes. By this rule 97 are mandatory cases, 13 are recommended, 119 are excluded because they need a stateful or forking proxy or an optional answer code, and 5 are void. For orientation:

| Purposes | Applies? | Reason |
| --- | --- | --- |
| `SIP_CC_PR_MP_RQ_V_…` and `…_I_…`: requests | yes, unless another row says no | They bind every proxy. |
| those that expect forwarding by the request address or to a strict router | yes | The AS refuses them, because it has one fixed next hop (decision D4). That is a deviation, not a reason to leave the purpose out. |
| `SIP_CC_PR_MP_RS_V_…` without a condition, or with A.77/1.1: responses | yes | RFC 3261 section 16.11 |
| `SIP_CC_PR_MP_RS_V_…` with the condition A.77/1.2 or A.77/1.4 | no | stateful or forking proxies only |
| `SIP_CC_PR_TR_…`: transactions and timers, where the condition names a stateful procedure | no | A stateless proxy has no transactions (RFC 3261 section 16.11). |
| `SIP_QC_PR_…`: OPTIONS | yes, except the two about forking | RFC 3261 section 11 |
| those with the condition A.92/1 or A.105/1: HTTP authentication | yes | The standard marks HTTP authentication as mandatory for a proxy. The AS does not have it. |
| `SIP_MG_PR_…`: unusual but valid or invalid messages | yes | RFC 3261 section 19.1.1 and others |

A purpose that binds us and is not met is a deviation (below).

### Known deviations of the product

Found on 2026-12-16 by comparing the code with the text of the standards. A test has shown four of them: `SIP_CC_PR_MP_RQ_V_002`, `_005`, `_006` and `SIP_CC_PR_MP_RS_V_001`. They are the `deviations` in `ims/compat/catalog/catalog.json`, and each test fails when the product behaves in any other way. For the others a test is still missing. The list is not complete: robotelos/robotelos#620 checks every purpose and adds what is missing.

| Rule | What the AS does | Tracked in |
| --- | --- | --- |
| TS 24.229 5.7.4: replace `orig-ioi` in a request, restore it in the response and add `term-ioi` (shall) | passes `P-Charging-Vector` on unchanged | robotelos/robotelos#616 |
| RFC 3261 16.3 item 5: answer 420 to an unknown `Proxy-Require` (MUST), `SIP_CC_PR_MP_RQ_V_003` | passes the request on | robotelos/robotelos#621 |
| RFC 3261 18.2.1: add `received` to the top `Via` when its host is a name or another address than the sender (MUST) | does not add it | robotelos/robotelos#621 |
| RFC 3261 16.3 item 1: answer a malformed request with an error; leave other malformed headers alone | drops it without an answer, on purpose: a second reader could understand it differently | decision needed in robotelos/robotelos#620 |
| RFC 3261 16.5 and 16.6: forward by the request address when there is no `Route`, and to a strict router (MUST), for example `SIP_CC_PR_MP_RQ_V_007`, `_015` and `_017` | answers 500, and drops an ACK without an answer, on purpose: it sends only to the core that asked (decision D4) | decision needed in robotelos/robotelos#620 |
| RFC 3261 16.3 item 3 and 18.2.2: send the 483 for a request with `Max-Forwards` 0 to the sender (MUST), `SIP_CC_PR_MP_RQ_V_002` | sends its own answers to the configured address of the core server (decision D4) | decision needed in robotelos/robotelos#620 |
| RFC 3261 16.11: forward a response to the location in the next `Via` (MUST), `SIP_CC_PR_MP_RS_V_001` | sends it to the configured address of the core server that sent the response (decision D4) | decision needed in robotelos/robotelos#620 |
| RFC 3261 16.4 and 16.6 item 2: remove our own `maddr` and parameters that are not allowed from the request address (MUST), `SIP_CC_PR_MP_RQ_V_004`, `_019`, `_034`, `_052` and `SIP_CC_PR_MP_RQ_I_001` to `_004` | passes the address on unchanged if the routes are right, otherwise as in the row on 16.5 | decision needed in robotelos/robotelos#620 |
| RFC 3261 16.5: answer 404 for a resource of this proxy that does not exist (MUST), `SIP_CC_PR_MP_RQ_V_009`, `_039`, `_057` | does not check this. It answers 500 if the routes are missing or wrong, and passes the request on if they are right. An OPTIONS to its own address gets 200, or 503 while stopping, whatever the user part is | decision needed in robotelos/robotelos#620 |
| RFC 3261 7.1: the SIP version is not case-sensitive, `SIP_MG_PR_I_001` | drops `sip/2.0` without an answer, on purpose | decision needed in robotelos/robotelos#620 |
| RFC 3261 11.2: the 200 to OPTIONS names `Allow`, `Accept`, `Accept-Encoding`, `Accept-Language` and `Supported`, and has a body (recommended), `SIP_QC_PR_V_006` to `_008` | sends none of them | decision needed in robotelos/robotelos#620 |
| TS 102 027-1 tables A.92 and A.105: a proxy supports HTTP authentication and TLS (M) | neither. In an IMS network the core authenticates the subscriber. | TLS: robotelos/robotelos#612. Authentication: decision needed in robotelos/robotelos#620 |
| RFC 3261 18: every SIP element implements UDP and TCP (MUST) | UDP only (decision D4) | TLS: robotelos/robotelos#612. Plain TCP: decision needed in robotelos/robotelos#620 |

The first three are built and tested before Gate B. The others stay visible and block the full profile.

## 4. Profiles

| Profile | What it covers | Built from |
| --- | --- | --- |
| `sip-stateless-proxy` | RFC 3261 for a stateless proxy, with the ETSI purposes above | robotelos/robotelos#621 |
| `ims-isc-as-proxy` | TS 24.229 clause 5.7.4 and what it needs | robotelos/robotelos#621, robotelos/robotelos#616 |
| `native-rtp-participation` | audio in both directions over RTP, PCMU | robotelos/robotelos#622 |
| `ai-assistant-participation` | join, speak, leave; approved work goes on after the call (FR-112 to FR-116) | robotelos/robotelos#622, robotelos/robotelos#537 |
| `ai-security-and-consent` | who may add the assistant, consent, shared and private audience (QR-032) | robotelos/robotelos#622 |
| `ai-failure-isolation` | a fault of the assistant does not end the human call (QR-030, QR-034) | robotelos/robotelos#622, robotelos/robotelos#606 |
| `ims-ordinary-calls` | ordinary calls over a real core with our AS on the way, and also when it fails. Only in the environment `ims-lab`. The [test design](design-ims-test-and-load.md#43-cases-of-ims-ordinary-calls) has the cases | robotelos/robotelos#587 |
| `ims-interoperability` | builds on `ims-ordinary-calls`: real filter rules, ISC and audio path on a qualified core (QR-033) | robotelos/robotelos#539, robotelos/robotelos#540, robotelos/robotelos#603, robotelos/robotelos#610 |

Optional, and graded only if declared: separate audio streams per speaker, selective injection (only one person hears the assistant), IMS conference, B2BUA, SIPREC, LiveKit and WebRTC.

A profile says what is tested. The **environment** says where: `standalone`, `native-lab`, `ims-lab` or `operator`. The two are separate fields.

Every run outside the environment `operator` is graded as **restricted**. The environment decides this, not an option of the command. A restricted verdict lists every known deviation with its clause, its issue and the behavior that was observed. Only exactly that behavior is tolerated; any other failure of the same case fails the verdict. A listed deviation that no longer occurs also fails it, so the list cannot go stale. The same deviation always blocks the full profile and the operator profile.

## 5. Catalog, evidence and verdicts

### Catalog (robotelos/robotelos#620)

The catalog is data in the repository with its own version number. Each case has:

- a stable ID that is never used twice;
- the source: document, version, clause, and the ETSI number if there is one. A source has the state `read` only after somebody has read that version. Anything else is `unverified` and is shown as such;
- the profile, and whether the case is mandatory, recommended or optional;
- when it applies, and the reason if it does not;
- what is asserted, and who observes it.

The version number rises when an existing case changes its meaning or goes away. A new case or a new profile alone keeps the number: no older result says less because of it, and in an older file the new cases are missing, so it cannot pass a profile that requires them.

### Verdicts

| Outcome of a case | Meaning | In a gate |
| --- | --- | --- |
| pass | observed as required | counts |
| fail | observed differently | never passes. Only exception: exactly a listed deviation in a restricted verdict (section 4) |
| open | ran, but the result cannot be explained yet, or there is no rule for it yet | never passes and never fails: the verdict is incomplete |
| missing | no evidence | never passes if mandatory |
| blocked | could not run, with the reason | never passes if mandatory |
| not applicable | the catalog says why | left out |

Apart from that exception, a failed or open case counts against the verdict even if it is only recommended: a failed one makes it `failed`, an open one `incomplete`. If both occur, it is `failed`. Two different results for one case count as failed if one of them is a failure. Otherwise the worse one stays. An incomplete verdict lists its reasons in `incomplete_because`: `open`, `blocked`, `missing` and `unverified`. The test cannot declare a case as not applicable. Only the catalog can. A case whose source nobody has read yet (`unverified`) keeps the profile from passing.

### Evidence (robotelos/robotelos#545, robotelos/robotelos#546, robotelos/robotelos#587)

The SIP lab still writes version 1, and the IMS lab writes version 2. Version 2 (robotelos/robotelos#630) is a type of its own with the case IDs and their outcome, the versions of the catalog and of the fixtures and drivers, the environment, the commit and the digests of the tested programs. The digest checks of pull request 487 are reused. A run in the IMS lab also names the core, its full commit and the digest of the lab sources (`ims_run`). Version 1 files stay readable, but cannot earn a verdict for a profile of this kit. Evidence never contains SIP text, audio or secrets.

## 6. Where the tests run

| Level | What talks to what | Needs | When |
| --- | --- | --- | --- |
| Standalone protocol (robotelos/robotelos#621) | Our own UDP sender and reader plays the core against the finished program `robotelos-ims-as` | nothing but Go | every pull request |
| SIPp in addition | SIPp, for cases where one socket can play both sides of the AS. It cannot easily play a whole core. | SIPp, one pinned version for all labs | in the lab workflow |
| Native audio and assistant (robotelos/robotelos#622) | The existing Asterisk lab with speech and agent stand-ins, real RTP | Asterisk | pull requests that touch it |
| Real core | The existing Kamailio lab | Docker | nightly and before a release |
| Load | `robotelos-load`, with the message templates of the standalone tests (robotelos/robotelos#588) | a dedicated host for numbers | separate |

A simulated core proves nothing about filter rules, about what a core does when the AS fails, or about a second service behind ours. Those cases stay in the real-core lab.

**The kit is tested too.** Every check runs once against a deliberately wrong server: one that changes a message, one that stays silent, one that answers for a different call. A check that does not fail there is not accepted, and these runs cannot write evidence. The grader is tested with missing, renamed and mislabeled evidence.

## 7. Gates and order

| Gate | Closed by |
| --- | --- |
| 0: contract, feasibility, applicable standards | robotelos/robotelos#618, robotelos/robotelos#619, robotelos/robotelos#620. Does not stop other work. |
| A: phone lab | robotelos/robotelos#537 |
| A+: standalone protocol, restricted profile | robotelos/robotelos#621 and robotelos/robotelos#623, in parallel with A |
| B: one real IMS core | robotelos/robotelos#610: A, A+, robotelos/robotelos#622, and the real-core, fault, speed, limit and drain issues |
| C: two independent cores | robotelos/robotelos#543. If no second core can be qualified, the gate is blocked, not passed. |
| Operator pilot | robotelos/robotelos#611 to robotelos/robotelos#616. Full profiles, real identifiers, protected signaling and audio. The first part of #616 comes before Gate B. |

Some issues name each other as a condition. This order resolves that:

1. **Evidence:** robotelos/robotelos#620, then #545, #546, #587, and last #623, which only connects the parts to CI.
2. **Protocol:** robotelos/robotelos#542, then #621 and the first part of #616.
3. **Audio:** robotelos/robotelos#618, then #622 takes the contract tests out of the existing lab. #532, #600 and #601 add their cases to them. #619 reuses them, in parallel with Gate A.
4. **Hang-up:** the native lab needs the hang-up signal for Gate A, before the IMS part of robotelos/robotelos#601. So #601 is done in two steps: first with the native lab, then on the IMS core.
