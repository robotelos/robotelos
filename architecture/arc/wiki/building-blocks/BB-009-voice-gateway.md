---
id: BB-009
type: building-block
title: Voice gateway
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [building-block]
parent: "[[CTX-001-robotelos-platform-scope]]"
drivers: []
decisions: []
uses: ["[[BB-002-data-plane]]"]
location: "voice/"
state: current
superseded-by:
---

# Voice gateway

> follows [[arc42]] (section 5, black box)

## Purpose / Responsibility

Connects voice calls (LiveKit, speech providers) to conversations: tells the journal what the person heard, handles barge-in and turn detection. Includes the simulated caller for tests.

## Interfaces

Covered by `uses:`; decisions in robotelos ADR 0038 and ADR 0040.

## Open issues

None.
