---
id: DR-047
type: decision-record
title: Widgets generated from capability results, and buttons that act through the conversation
status: draft
created: 2026-12-27
updated: 2026-12-27
sources: ["[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: []
tags: [decision-record, adr-0054]
aliases: ["ADR 0054"]
kind: architecture
decided: 2026-12-22
decision-makers: []
consulted: []
informed: []
drivers: ["[[FR-135-continue-personal-work-across-modalities-and-channels]]", "[[FR-131-manage-ongoing-responsibilities-and-scheduled-work]]", "[[FR-129-receive-durable-agent-initiated-messages]]"]
amends: []
superseded-by: []
---

# Widgets generated from capability results, and buttons that act through the conversation

> follows [[MADR]]. Mirrors robotelos [ADR 0054](https://github.com/robotelos/robotelos/blob/main/docs/adr/0054-widgets-generated-from-capability-results.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Results such as a list of schedules or compared offers reached the person only as words, and the only buttons were approvals and choices.

Details: [ADR 0054](https://github.com/robotelos/robotelos/blob/main/docs/adr/0054-widgets-generated-from-capability-results.md), section "Context".

## Considered Options

- The model generates the user interface
- A fixed widget catalog in code, chosen by each capability's declaration (chosen)
- Buttons that call capabilities directly, outside the conversation

The reasons for and against each are in [ADR 0054](https://github.com/robotelos/robotelos/blob/main/docs/adr/0054-widgets-generated-from-capability-results.md).

## Decision Outcome

Code holds a small catalog of widgets; a capability's owner declares which widget shows its result (`Presents`). A surface comes with the report, a press sends only the surface, revision and action id, and runs as a one-step goal through the same engine. Words stay first: every widget has a plain-text fallback, and anything a button does can be done in words.

- **robotelos status:** Accepted
- **Implemented:** in part (slices 1 to 3; the `facts` widget is not built)

## More Information

Status line of the ADR: Accepted, 2026-12-22. The owner accepted the recommendation of each of items 1 to 8. How it is tested: the plan section the ADR names, in [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]].
