<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Design: IMS AS compatibility kit

Status: target, owner-approved direction 2026-12-16; tests and normative mappings remain to be implemented/verified. Epic #449, work packages #618–#623. This is a derived compatibility suite, not the original ETSI ATS or formal certification.

## Scope and topology

Initial role: stateless ISC SIP proxy (no Record-Route, no owned human dialogs) plus separate participation controller; SIPGo remains selected. An external media anchor must be controllable and provide trusted call correlation, membership and lifecycle. Asterisk ARI is the pre-anchored reference fixture; IMS CONF, B2BUA, RTPengine, LiveKit, WebRTC and particular vendors are not mandatory. Do not promise arbitrary mid-call attachment from ISC alone. Evaluate candidate topology and early operator feasibility (#619); reopen ADR 0048 if required. The controller adds/removes only the assistant resource. Reuse voice.Transport, native RTP and participation state, not new voice abstractions. Minimal provider capabilities: resolve trusted opaque call/generation and membership; discover supported attachment, media and event capabilities; reserve/attach/detach assistant-only resource; close media gate; observe/reconcile authoritative call state. Fail closed for AI on uncertainty, preserve human call; distinguish shared anchor failures.

## Profiles and traceability (#620)

| Profile | Scope |
| --- | --- |
| sip-stateless-proxy | RFC 3261 (esp. 16.11), ETSI TS 102 027 parts 1/2; select actual applicable test purposes |
| ims-isc-as-proxy | 3GPP TS 24.229 AS proxy (pin applicable release), TS 23.218 where relevant |
| native-rtp-participation | RFC 3550/3551, RFC 3264 where applicable; fixed PCMU/UDP lab |
| ai-assistant-participation | FR-112–116, lifecycle and durable authorized work |
| ai-security-and-consent | QR-032, shared audience, private companion and revocation |
| ai-failure-isolation | QR-030/034, pacing, overload and cleanup |
| ims-interoperability | actual iFC/ISC and media path on qualified core(s), QR-033 |
| Optional | IMS CONF (TS 24.605 / ETSI TS 186 010), B2BUA, SIPREC, WebRTC/LiveKit only if declared |
| Operator profile | secure ISC and media, charging, agreed capacity and shared-fault recovery |

A PICS/PIXIT-inspired versioned manifest distinguishes role/capability from environment and restricted lab from full/operator profile. Catalog entry: stable ID, standard/version/clause, verified ETSI test-purpose ID if applicable, normative applicability, required/optional, fixture/driver, independent assertions, verdict and evidence. Use official ETSI [IMS suite index](https://ttcn-3.etsi.org/index.php/downloads/publicts/publicts-etsi/26-publicts-ims), [RFC 3261](https://www.rfc-editor.org/rfc/rfc3261), [TS 24.229](https://www.3gpp.org/dynareport/24229.htm). Do not claim a mapping before reading the cited version. No exclusion of applicable mandatory behavior merely because not implemented: report missing/blocked. UDP/PCMU lab is restricted, not full conformance. Implement applicable charging using synthetic identifiers (#616); real provisioning remains pilot-dependent.

## Execution

- #621: independent SIPp and raw Go wire fixtures simulate S-CSCF against product robotelos-ims-as, not relay. No shared sipgo oracle, core, media, Docker, AI, database or TITAN needed for fast path. Cover request/response, Via, Route/return token, Max-Forwards, branch/retransmissions, CANCEL/non-2xx ACK, no Record-Route, OPTIONS, malformed/untrusted inputs, restart/drain, header/extension preservation and applicable charging/transport. Test oracle against faulty responder. Real iFC/default-handling and downstream chaining remain real-core tests (#539/#540/#603).
- #622: reuse Asterisk and native RTP lab. Decode independent A-to-B/B-to-A markers before/during/after assistant removal, assistant input and output, no access before consent or after revocation, wrong peer/call/tenant, idempotency, unsupported offer/protection, lease expiry, lost/stale events and reconciliation, resource cleanup, hold/resume where applicable, repeated AI faults. Human hang-up ends human audio; separately verify authorized work persists. Deterministic speech/agent mocks; actual media. Run declared capabilities for every supported adapter; no new state machine.
- #623: extend existing protocol/protocoltest/telephony and robotelos-e2e / robotelos test telephony. Existing lab remains evidence producer; existing grader is single verdict authority. Reuse PR #487 as appropriate. Do not introduce a separate runner or replace robotelos-load. Versioned case IDs, pass/fail/missing/blocked/N/A with reason; no pass with missing mandatory or unverified provenance. Record fixture, driver, product digests, commit, run, standard/profile/catalog versions; redacted summaries only, no raw SIP, audio or secrets. CLI run/grade options to be designed without breaking existing commands.

## Gates and order

Gate 0 (#618–620) contract, feasibility and applicability; continue unrelated existing work. Gate A native lab (#537); Gate A+ restricted standalone wire suite (#621/#623) in parallel. Gate B (#610) requires both, media/AI suite (#622), real-core ordinary-call and participation criteria and existing fault/load/latency/drain checks. Gate C (#543) same product artifacts on two genuinely independent qualified cores, or explicitly blocked (not passed). Operator pilot (#611–616) requires actual media access, trust, consent, secure signalling/media, charging, capacity, shared faults and rollout. Per PR fast wire checks; relevant PR native media; nightly/release real-core; dedicated host for capacity and pilot. Retain all prior acceptance criteria unless explicitly corrected. No formal certification claim.
