---
id: CC-006
type: crosscutting-concept
title: Run-time configuration from the pinned release (R-DYN)
status: draft
created: 2026-12-08
updated: 2026-12-29
sources: ["[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]"]
related: []
tags: [crosscutting-concept]
category: patterns
applies-to: ["[[BB-015-gateway-role]]", "[[BB-016-engine-role]]", "[[BB-014-release-store]]"]
drivers: ["[[QR-005-executions-are-pinned-to-an-immutable-release]]"]
decisions: ["[[DR-025-agent-visibility-addressing-and-tenant-isolation-on-the-data]]"]
state: target
superseded-by:
---

# Run-time configuration from the pinned release (R-DYN)

> follows [[arc42]] (section 8)

- A rollout never needs a redeployment of the gateway or the engine.
- Everything that varies per agent or release is read at run time from the release store.
- What a process cannot run is refused at admission with a named reason, never discovered mid-run.
- Partly met today: the gateway serves released agents in chat; the engine has no release admitter.
