---
# Import adaptation (2026-12-19): restored the missing `sources:` key so the pinned source references remain typed metadata.
id: GOAL-012
type: goal
title: "Seamless multimodal interaction across channels"
status: draft
created: 2026-12-15
updated: 2026-12-29
sources: ["[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]","[[raw/sources/SRC-012-goal-readability-and-architecture-review]]","[[raw/sources/SRC-016-carrier-multimedia-communications]]"]
related: ["[[GOAL-003-continue-any-conversation-on-any-client]]","[[GOAL-006-voice-conversations-as-reliable-as-text]]","[[FR-002-converse-with-agents-from-any-client]]","[[FR-065-expose-execution-artifacts-and-evidence-in-a-secure-workspac]]","[[FR-112-invite-a-personal-agent-into-an-ongoing-call]]"]
tags: [goal]
stereotype: objective
beneficiary: ["[[STK-002-customer-or-represented-party]]","[[STK-003-agent-builder]]","[[STK-006-integrator]]"]
short-title:
parent: ["[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
metric: "Percentage of reference multimodal scenarios preserving authorized state and completing the expected handover and interaction"
baseline:
target:
horizon:
---

# Seamless multimodal interaction across channels

## Objective

- **Purpose.** People can use text, real-time voice, files and interactive generative UI with the same authorized work and progress. Everything works in plain words, also on a phone call with no screen ([PRD invariant 11](https://github.com/robotelos/robotelos/blob/main/docs/PRD.md)). Generative UI means interface elements such as forms and approval cards produced for the interaction, and it supports the conversation. Qualified multimedia profiles extend this to video, screensharing, data and authorized human participants without requiring a phone number for web access. See [[GOAL-023-programmable-carrier-multimedia-access]] and [[GOAL-024-reliable-external-human-handover]].
- **Advantage.** People choose the most useful modality without re-entering context, and builders reuse the platform's interaction infrastructure.
- **Metric.** Percentage of reference multimodal scenarios preserving authorized state and completing the expected handover and interaction.

**Example.** Start a dinner request in a phone call, upload a menu on a laptop and approve the booking on a mobile card. The same goal continues when all clients disconnect.

**Parent.** [[GOAL-001-durable-recoverable-agents-that-people-talk-to]].

## Impact

- **Addressed stakeholders:** [[STK-002-customer-or-represented-party]], [[STK-003-agent-builder]], [[STK-006-integrator]].
- **Served by:** projected from the FRs that name this goal.

> [!note] Open points
> Define supported client capabilities, file and UI handling, fallback and concurrent-client scenarios. GOAL-003 protects state synchronization; GOAL-006 protects voice quality. Baseline, target and horizon remain open.
