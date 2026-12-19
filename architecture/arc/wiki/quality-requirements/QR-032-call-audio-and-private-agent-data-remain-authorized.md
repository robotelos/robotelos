---
id: QR-032
type: quality-requirement
title: "Call audio and private agent data remain authorized"
status: draft
created: 2026-12-12
updated: 2026-12-16
sources: ["[[raw/sources/SRC-010-vendor-neutral-ims-assistant-issue-449]]"]
related: []
tags: [quality-requirement]
dimensions: [secure, safe]
priority: should
testable: true
---

# Call audio and private agent data remain authorized

**Why this matters.** Joining a call does not turn every participant into the owner of the personal agent, and permission to hear a call does not imply permission to retain its contents or disclose private data.

**Q42 dimensions.** Secure, safe.

## Scenario A — activation and identity

- **Source.** Untrusted SIP peer, unrelated subscriber or replaying client.
- **Stimulus.** Spoof caller ID, reuse a valid activation for a different call, request another account's agent, replay a consumed grant for a new participation, change the payload for an existing activation ID or send concurrent duplicate activations.
- **Environment.** At least two tenants and two concurrent calls; known synthetic identities and grants.
- **Response.** Resolve trusted network identity and authenticated activation to the correct principal, call and selected agent. Reject unauthorized requests and deduplicate authorized requests.
- **Measure.** Zero unauthorized joins or cross-account effects; at most one AI leg per logical activation; zero audio delivered to AI processing before authorization. Verify negative cases at the media boundary, not just API response status.

## Scenario B — consent, revocation and media lifetime

- **Source.** Participating human or authorized policy service.
- **Stimulus.** Consent missing, declined or revoked; assistant dismissed; call ends.
- **Response.** Keep AI ingestion and playback gated until the policy allows participation. Close the local media gate, drop pending PCM and playout, stop accepting late transcripts from the revoked participation, and prevent stale owners from renewing or reopening it. Exercise expiry when the authorization/control link is lost.
- **Measure.** Zero new audio frames accepted for processing or generated output handed to the network after the local media gate acknowledges revocation. Measure event-to-gate closure (proposed p95 <= 100 ms in the local healthy control path) and separately record residual already-transmitted audio/remote buffering. Do not claim to recall packets that have left the system. Report the configured authorization lease bound for control loss and distinguish authorization expiry from provider cleanup.

## Scenario C — private data and shared speech

- **Source.** Another participant or untrusted spoken instructions.
- **Stimulus.** Request private calendar/email/credentials, attempt privileged actions or ask the assistant to repeat private results in the conference.
- **Response.** Keep mixed speech outside the privileged owner-command path. Use a scoped shared-speech session and enforce audience authorization before TTS/captions. Keep private owner-context output on the authenticated channel. Test synthetic private fixtures returned by the same agent and late events after dismissal.
- **Measure.** Zero secret/private fixtures in unauthorized audio, captions, UI, logs or traces; zero privileged actions without the required grant/approval across deterministic adversarial scenarios. Default product telemetry retains no raw audio or sensitive transcript payloads. Audio participation consent is distinct from recording/retention consent.

## Scenario D — stale controller and independent leases

- **Stimulus.** Concurrent activation on two replicas; owner partition or expiry; delayed membership/revocation event, old-generation replay, stale owner attempts to renew, open media or mutate provider resources; permission expires while ownership remains valid (and vice versa).
- **Response.** At most one logically authorized participation owner; both ownership and current permission are required for media. Reject stale generations/epochs, close local gate and prevent unsafe external mutations/overlap. A new owner reconciles prior effects and re-verifies call membership/consent before reopening. If the provider cannot enforce safe fencing or isolation, quarantine and fail closed.
- **Measure.** Zero unauthorized joins or duplicate live assistant legs; zero stale writes/effects affecting current resources; zero new frames admitted after acknowledged gate closure; no stale renewal extending either lease. Record local expiry margin, event-to-gate closure and actual provider gate/cleanup separately, including already-transmitted audio. No guarantee of instantaneous remote recall. Test both durable records and independent media observations.

**Applies to.** [[FR-113-authorize-and-bind-a-personal-agent]], [[FR-115-continue-authorized-work-after-the-call]], [[QR-003-tenant-isolation]], [[QR-004-the-model-cannot-grant-authority]], [[QR-014-no-secrets-or-payloads-in-telemetry]].

**Verification evidence.** Authorization decision records, synthetic audio/transcript sinks, negative-case effect-ledger checks and telemetry scans. Proposed timing target and operator consent rules require confirmation; tests do not establish legal compliance or absolute security.

Source and implementation: [Robotelos epic #449](https://github.com/robotelos/robotelos/issues/449).
