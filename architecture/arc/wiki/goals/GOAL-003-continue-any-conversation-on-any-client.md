---
id: GOAL-003
type: goal
title: "Consistent interaction state across devices and clients"
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]","[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]","[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-012-goal-readability-and-architecture-review]]"]
related: ["[[QR-008-a-command-is-applied-at-most-once]]","[[QR-009-exactly-one-reply-per-turn]]","[[GOAL-012-seamless-native-multimodal-agent-experiences]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-002-customer-or-represented-party]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "two-client attach scenario passes with identical committed state"
baseline: "not stated"
target: "passes on every main run"
horizon: "first release v0.1.0"
---

# Consistent interaction state across devices and clients

## Objective

- **Purpose.** Authorized clients see the same committed conversation state and can reconnect without missing or repeating work.
- **Advantage.** People switch devices or use several at once without restarting a conversation or answering the same approval twice.
- **Metric.** two-client attach scenario passes with identical committed state.

**Example.** A user starts a booking on a laptop and approves it on a phone. After reconnecting, both show the same recorded decision and progress.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

## Impact

- **Addressed stakeholders:** [[STK-002-customer-or-represented-party]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> This protects synchronized committed state; GOAL-012 covers the wider multimodal experience. Existing target and horizon retained from the owner-confirmed 2026-12-08 baseline.
