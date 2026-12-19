---
id: FR-115
type: functional-requirement
title: "Continue authorized work after the call"
status: draft
created: 2026-12-12
updated: 2026-12-16
sources: ["[[raw/sources/SRC-010-vendor-neutral-ims-assistant-issue-449]]"]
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

# Continue authorized work after the call

## Story

As a [[STK-002-customer-or-represented-party]] I want work I authorized during a call to continue when I hang up or dismiss the assistant, so that I can receive the result in another authenticated channel without starting over.

**PROBLEM / GOAL**

Call participation is short-lived; an accepted goal or operation may take longer. Ending audio must not implicitly cancel all durable work, repeat an external action or extend a permission that was valid only during the call.

**Success metric(s).**

All cross-channel continuation scenarios preserve authorized goal/effect identities and produce zero duplicated effects under disconnect/reconnect; see [[QR-001-accepted-work-survives-restarts-and-lost-clients]] and [[QR-002-no-duplicated-or-guessed-external-effects]].

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given a goal accepted during a call with authority to continue afterward, when the call ends or the assistant is dismissed, then end its audio/participation while preserving the same durable work and operation identities.
- Given an authenticated permitted client reconnects after the call, when it opens the authorized conversation, then committed progress and pending approvals/results are available without repeating completed effects.
- Given the outstanding action has only call-scoped authority, expired consent or needs additional approval, when a new effect is authorized or dispatched, including a retry after the call, then the engine checks the authority for that operation. An already dispatched effect keeps its operation identity and is reconciled if its outcome is uncertain.
- Given the other caller has no permission to the subscriber's personal conversation, when they attempt to resume it in another channel, then access is refused.

- Given a controller or voice worker crashes during participation, when the assistant media session is safely detached or recovered, then the same accepted work and operation identities remain available; continuation is subject to the original durable authority, not to the lifetime or ownership of the voice worker. A fresh invitation does not repeat completed effects.

**Scope.** Durable work and authorized conversation continuity; does not require restoring live SIP/media sessions after hang-up or retaining call recordings.

## Hierarchy

- **Parent:** [[FR-112-invite-a-personal-agent-into-an-ongoing-call]].
- **Children:** none.

> [!note] Open points
> The first lab exercises one authenticated action eligible to continue after the call and one denied solely because its authority ended with participation.

## History

Proposed in [implementation epic #449](https://github.com/robotelos/robotelos/issues/449).
