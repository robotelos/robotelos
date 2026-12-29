---
id: DR-042
type: decision-record
title: "Voice barge-in, heard state (V3b) and turn detection (V3c)"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0038]
aliases: ["ADR 0038"]
kind: architecture
decided: 2026-12-06
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Voice barge-in, heard state (V3b) and turn detection (V3c)

> follows [[MADR]]. Mirrors robotelos [ADR 0038](https://github.com/robotelos/robotelos/blob/main/docs/adr/0038-voice-heard-state-and-turn-detection.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

When a person interrupts the agent on a voice call, the server doesn't know what was heard, so the model still assumes the whole message was said. Turn detection was also open.

Details: [ADR 0038](https://github.com/robotelos/robotelos/blob/main/docs/adr/0038-voice-heard-state-and-turn-detection.md), section "Context".

## Considered Options

- Shorten the committed message
- A separate event that marks what was heard

The reasons for and against each are in [ADR 0038](https://github.com/robotelos/robotelos/blob/main/docs/adr/0038-voice-heard-state-and-turn-detection.md).

## Decision Outcome

The agent message stays unchanged, and a separate `robotelos.heard` event records what the person actually heard. The model's next turn uses that event. Turn detection is decided in the same record.

- **robotelos status:** V3b Accepted, V3c Proposed
- **Implemented:** no

## More Information

Status line of the ADR: V3b Accepted (owner, 2026-12-06 and 2026-12-07); V3c Proposed. On 2026-12-06 the owner approved findings 1 to 4 (M2 `total_ms` and value checks, M7 `question_event_id`, M8 inverted bind rule, M11 with its store reader method), the model note (M11) and the recording limits of ADR 0040. On 2026-12-07 the owner told the agent to follow its recommendations on the four open items: `method` "estimate" (M5), markers only for interrupted or unplayed messages plus every choice question (M6), a spoken re-ask (M10, question 4) and "estimate by rate" instead of "last sentence" (question 1). The details that follow from the approved findings (M3, M4, M9, M12, M13) were written by the agent and were not reviewed one by one in chat. V3c: nothing agreed; questions 2 and 3 are open. Proposed 2026-12-04, amended 2026-12-06 and 2026-12-07.
