---
id: GOAL-006
type: goal
title: "Reliable, low-latency voice interaction"
status: draft
created: 2026-12-08
updated: 2026-12-16
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]","[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]","[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-012-goal-readability-and-architecture-review]]"]
related: ["[[QR-010-voice-turns-answer-quickly]]","[[QR-011-barge-in-stops-the-agent-at-once]]","[[QR-012-speech-is-understood-correctly]]","[[GOAL-012-seamless-native-multimodal-agent-experiences]]","[[QR-030-ai-failure-does-not-end-the-human-call]]","[[QR-031-ims-integration-adds-bounded-latency]]","[[QR-032-call-audio-and-private-agent-data-remain-authorized]]","[[QR-034-telephony-remains-available-under-ai-overload-and-drain]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-002-customer-or-represented-party]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "voice gates Q1 to Q6 on the voice chain"
baseline: "gate Q6 not yet passing three consecutive main runs (issue 213)"
target: "all gates pass on three consecutive main runs"
horizon: "the first release that ships the voice gateway (not v0.1.0)"
---

# Reliable, low-latency voice interaction

## Objective

- **Purpose.** People can speak naturally to an agent, be understood, interrupt a reply and continue reliably when connections or processes fail.
- **Advantage.** Users can choose voice for everyday interactions without giving up the control or continuity of text.
- **Metric.** voice gates Q1 to Q6 on the voice chain.

**Example.** A caller interrupts a spoken booking offer to change the time. The agent stops speaking, records the correction and does not treat an unheard offer as approved.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

**Native telephony extension.** A personal assistant is optional to a human call. If the AI worker or its participation controller fails, the people can keep talking on a healthy telephone path, revoked audio stays closed, and already authorized durable work continues. Measure native participation with the linked IMS quality scenarios: zero unintended human releases or overlapping unauthorized AI participation in the declared fault suite; record media interruption, recovery and latency against the declared profile. Safe cleanup and a fresh authorized invitation are sufficient initially; uninterrupted AI speech after worker loss is not promised. This adds an IMS-specific qualification, not a change to the existing Q1–Q6 metric, baseline, target or release horizon.

## Impact

- **Addressed stakeholders:** [[STK-002-customer-or-represented-party]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> Preserve voice gates Q1–Q6 and the three-consecutive-main-runs target. QR-010, QR-011 and QR-012 explain latency, interruption and speech quality. GOAL-012 covers the wider experience. Existing target and horizon retained from the owner-confirmed 2026-12-08 baseline.
