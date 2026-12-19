---
id: FR-113
type: functional-requirement
title: "Authorize and bind a personal agent"
status: draft
created: 2026-12-12
updated: 2026-12-16
sources: ["[[raw/sources/SRC-010-vendor-neutral-ims-assistant-issue-449]]","[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-112-invite-a-personal-agent-into-an-ongoing-call]]"]
building-blocks: ["[[BB-009-voice-gateway]]", "[[BB-002-data-plane]]"]
priority: Should
lane: backbone
order:
goal: ["[[GOAL-006-voice-conversations-as-reliable-as-text]]"]
delivery:
delivery-checked:
---

# Authorize and bind a personal agent

## Story

As a [[STK-002-customer-or-represented-party]] I want only my authorized personal assistant to act on my behalf, so that other callers cannot impersonate me, access my private data or use my capabilities without permission.

**PROBLEM / GOAL**

A caller's presented phone number, a shared conference and mixed speech are not proof of ownership or authorization. The service must distinguish network identity, account/agent access, participation consent and authority to perform actions.

**Success metric(s).**

Zero unauthorized activations or disclosures in the defined negative cases; at most one assistant participation for each logical activation. See [[QR-032-call-audio-and-private-agent-data-remain-authorized]].

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given an authenticated eligible subscriber, a known call membership and an authorized personal agent binding, when participation permissions are satisfied, then resolve the correct account, agent and call and admit the assistant.
- Given unknown or spoofed identity, wrong tenant, unentitled caller, missing consent or a stale activation grant, when activation is attempted, then reject it before audio reaches AI processing.
- Given a valid activation is retried or duplicated concurrently, when requests are reconciled, then return the same logical participation for the same authenticated request. Reject reuse with different request data and keep at most one assistant participation per call. A new invite after dismissal uses a new activation ID.
- Given participation is revoked during an active call, when the service receives the authoritative revocation, then stop admission of new audio, stop assistant output and detach the assistant.
- Given mixed or unattributed speech, when it reaches the voice session, then the service preserves its untrusted origin. Only explicitly allowed shared-speech operations are available on that path. An owner action requires separate authenticated authorization that identifies the intended action. Shared output requires a separate audience decision.

- Given the same call generation is handled by multiple service replicas, when concurrent invitations or retries arrive, then at most one assistant has permission to participate and a duplicate authenticated request refers to the same receipt even after restart. A conflicting request is refused; unresolved prior attachment stays pending rather than admitting a second assistant.
- Given a former controller, expired permission or stale membership/consent event, when it attempts to renew or reopen participation, then it cannot authorize new audio or change the current participation. If current call membership or authorization cannot be verified, refuse new media until fresh authority is established.

**Scope.** Subscriber-to-principal binding and permission enforcement; no implicit grant from call membership, caller ID, speech attribution or consent to participate. Retention/recording permission is separate.

**Shared concierge acceptance.** Given verified operator subscriber-to-principal binding and trusted live call membership, when either eligible participant requests their concierge, resolve the shared definition and that principal's existing logical instance, authorized revision and audience. No per-person definition or caller-ID-only lookup. A grant binds the represented principal, actor, instance, current call generation and consent. Refuse ambiguous, stale or revoked mappings. See [[FR-137-serve-personalized-instances-from-shared-agent-definitions]] and [#647](https://github.com/robotelos/robotelos/issues/647).

## Hierarchy

- **Parent:** [[FR-112-invite-a-personal-agent-into-an-ongoing-call]].
- **Children:** none.

> [!note] Open points
> Use synthetic identities and explicit permissions from both test participants in the first lab. The deployment profile must define the trusted network identity, call correlation, entitlement and observable consent/revocation inputs.

## History

Proposed in [implementation epic #449](https://github.com/robotelos/robotelos/issues/449).
