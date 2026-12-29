---
id: FR-007
type: functional-requirement
title: Talk to agents by voice
status: draft
created: 2026-12-08
updated: 2026-12-12
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]", "[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]", "[[raw/sources/SRC-010-vendor-neutral-ims-assistant-issue-449]]"]
related: []
tags: [functional-requirement]
stereotype: agile
level: epic
parent: []
building-blocks: ["[[BB-009-voice-gateway]]"]
priority: Should
lane: backbone
order:
goal: ["[[GOAL-006-voice-conversations-as-reliable-as-text]]"]
delivery:
delivery-checked:
---

# Talk to agents by voice

## Story

As a [[STK-002-customer-or-represented-party|customer]] I want **to talk to an agent on a call and be understood correctly, even when I interrupt**, so that **a voice conversation is as reliable as a typed one**.

**PROBLEM / GOAL**

On the phone, people interrupt, pause and talk over the agent. If the platform assumes everything it said was heard, or cuts in at the wrong moment, the conversation goes wrong in ways text never does.

Sources: robotelos voice issues; ADR 0038.

**Success metric(s).**

See [[GOAL-006-voice-conversations-as-reliable-as-text]]: voice gates Q1 to Q6 pass on three consecutive main runs. The stories below carry the testable acceptance criteria.

**Scope.** in: the features and stories below · out: see [[CTX-001-robotelos-platform-scope]].

## Hierarchy

- **Parent:** none (top level).
- **Children:** [[FR-041-the-livekit-tone-and-captions-test-runs-in-ci-instead-of-ski]], [[FR-045-the-pause-cause-of-a-failed-stop-check-is-named-in-the-repor]], [[FR-075-the-gateway-tells-the-journal-what-the-person-heard-when-spe]], [[FR-082-a-barge-in-spec-fails-when-the-journal-does-not-say-what-was]], [[FR-083-a-spoken-answer-given-before-the-question-was-played-is-not]], [[FR-084-a-call-is-recorded-only-when-the-caller-process-and-the-star]], [[FR-087-gate-q6-passes-on-three-consecutive-main-runs-of-the-voice-c]], [[FR-098-a-real-livekit-test-call-keeps-what-the-agent-said]], [[FR-112-invite-a-personal-agent-into-an-ongoing-call]].

> [!note] Open points
> No success metric in the sources.

## History
