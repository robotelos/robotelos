---
id: DR-046
type: decision-record
title: Read state per person, shared by their devices, and notifications that are no longer needed
status: draft
created: 2026-12-27
updated: 2026-12-27
sources: ["[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: []
tags: [decision-record, adr-0053]
aliases: ["ADR 0053"]
kind: architecture
decided: 2026-12-22
decision-makers: []
consulted: []
informed: []
drivers: ["[[FR-129-receive-durable-agent-initiated-messages]]", "[[FR-130-receive-and-manage-authorized-offline-notifications]]", "[[FR-127-discover-and-resume-the-primary-assistant-conversation]]"]
amends: []
superseded-by: []
---

# Read state per person, shared by their devices, and notifications that are no longer needed

> follows [[MADR]]. Mirrors robotelos [ADR 0053](https://github.com/robotelos/robotelos/blob/main/docs/adr/0053-read-state-and-stale-notifications.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

A person's phone and laptop each showed everything as new, and a notification held by quiet hours went out even after the person had read the message or answered the question on another device.

Details: [ADR 0053](https://github.com/robotelos/robotelos/blob/main/docs/adr/0053-read-state-and-stale-notifications.md), section "Context".

## Considered Options

- A stored unread counter per member
- Read state as a durable state event per member, unread derived (chosen)
- The agent sees read state and reminds unread questions

The reasons for and against each are in [ADR 0053](https://github.com/robotelos/robotelos/blob/main/docs/adr/0053-read-state-and-stale-notifications.md).

## Decision Outcome

Each member writes only their own read state, `robotelos.read`, which moves forward only and is shared by their devices. A notification for an event the person has read is suppressed (`read`), and one about a question no longer open is suppressed (`stale`). The agent never sees read state, so reading has no side effects.

- **robotelos status:** Accepted
- **Implemented:** in part (slices 1 to 3; stale questions for a missing value follow in robotelos#859)

## More Information

Status line of the ADR: Accepted, 2026-12-22. The owner accepted the recommendation of each of items 1 to 6. How it is tested: the plan section the ADR names, in [[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]].
