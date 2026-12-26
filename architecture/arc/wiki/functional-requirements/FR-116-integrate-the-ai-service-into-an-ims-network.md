---
id: FR-116
type: functional-requirement
title: "Integrate the AI service into an IMS network"
status: draft
created: 2026-12-12
updated: 2026-12-16
sources: ["[[raw/sources/SRC-010-vendor-neutral-ims-assistant-issue-449]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: story
parent: ["[[FR-112-invite-a-personal-agent-into-an-ongoing-call]]"]
building-blocks: []
priority: Should
lane: backbone
order:
goal: ["[[GOAL-006-voice-conversations-as-reliable-as-text]]"]
delivery:
delivery-checked:
---

# Integrate the AI service into an IMS network

## Story

As a [[STK-005-operator]] I want to enable Robotelos as an additional IMS service for eligible subscribers, so that I can offer personal assistants without replacing existing telephone services or buying a particular vendor's AI platform.

**PROBLEM / GOAL**

The AI media leg alone does not provide control of a call that is already in progress. The operator must be able to invoke the AI service through its IMS service chain and establish the authority needed for mid-call activation.

**Success metric(s).**

Mandatory originating and terminating service-invocation, service-chain return and bypass scenarios pass on the supported profiles in [[QR-033-the-same-ai-as-interoperates-with-two-ims-cores]].

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given operator-provisioned subscriber eligibility and a supported IMS profile, when an eligible outgoing or incoming call is established, then the AI service is invoked through the IMS service chain and normal routing and existing subscribed services continue.
- Given an ineligible subscriber, disabled AI service or emergency/bypass profile, when a call is established, then the normal telephone service remains available and no AI media or execution is initiated.
- Given an eligible established call with the necessary network service-control context, when an authorized mid-call activation is received, then resolve the correct live call and initiate the participation workflow of [[FR-112-invite-a-personal-agent-into-an-ongoing-call]].
- Given the call cannot be controlled on the configured profile, when activation is requested, then refuse it explicitly without attempting an uncontrolled topology change.
- Given the optional AS is unavailable at initial invocation, when the S-CSCF applies the configured continuation policy, then the ordinary call completes through the expected service chain within the declared timeout. Verify this separately for each direction.
- Given operator rollback or disablement, when new calls arrive, then apply the configured bypass policy. Route established dialogs to their existing signaling owner until they end or a tested handover completes.

- Given a supported hold, resume, transfer or participant change, when the operator delivers the corresponding signaling event, then preserve the existing telephone service and re-evaluate the assistant's participation permissions before further AI media; unsupported interactions follow the declared profile and do not silently grant access.

- Given ordinary telephone setup with AI inactive, when the AI participation service, its durable store or model providers are unavailable, then no AI-side dependency is needed to forward the call on the declared profile. The configured S-CSCF default handling governs AS failure.
- Given the AS does not own established dialogs in the initial profile, when activation or recovery needs live call context, then the configured trusted network/call owner supplies current identity, generation, membership and lifecycle evidence independently of the AS. If absent or uncertain, refuse or close AI media without changing ordinary telephony.

**Scope.** Additional IMS service and configuration, not a full MMTel TAS; network-specific emergency, supplementary service and failover validation remain prerequisites for production.

## Hierarchy

- **Parent:** [[FR-112-invite-a-personal-agent-into-an-ongoing-call]].
- **Children:** none.

> [!note] Open points
> The profile must name the build, iFC trigger and order, default handling and timeout, supported dialog authority, media-control/codec capabilities, subscriber identity source, supported supplementary-service interactions and routing during disablement. Preserve any required charging correlation without taking over carrier charging. Test originating and terminating cases independently.

## History

Proposed in [implementation epic #449](https://github.com/robotelos/robotelos/issues/449).
