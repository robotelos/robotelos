---
id: QR-005
type: quality-requirement
title: Executions are pinned to an immutable release
status: draft
created: 2026-12-08
updated: 2026-12-29
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [quality-requirement]
dimensions: [reliable, operable]
priority: must
testable: false
---

# Executions are pinned to an immutable release

**Q42 dimensions.** Reliable, Operable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A tenant administrator rolls out or rolls back an agent release.
- **Stimulus.** Runs admitted under the earlier release are still in flight.
- **Environment.** Staged rollout.
- **Response.** Each step of those runs uses exactly one recorded, immutable release. Goals move to the eligible release at their next safe point ([ADR 0063](https://github.com/robotelos/robotelos/blob/main/docs/adr/0063-one-assistant-address-and-the-release-it-follows.md), [ADR 0065](https://github.com/robotelos/robotelos/blob/main/docs/adr/0065-goals-belong-to-an-owner-conversations-are-streams.md) decision 8, not built yet for goals). A rollback changes future admission and those safe points, not a step already started. The environment and the capability versions pinned in a plan stay fixed.
- **Measure.** Proposed: 0 steps run on a release other than their recorded one, and 0 steps mix two releases, during rollout tests.

> [!note] The measure is a draft, proposed by the agent and kept as such by the core maintainer ([[raw/sources/SRC-001-robotelos-prd-2026-12-02]], closing round Q3); set `testable: true` once a test suite checks it. The PRD states the rule without a threshold.

**Applies to.** [[FR-001-manage-agents-and-releases-declaratively]], [[FR-012-publish-an-immutable-release-and-pin-it-to-new-work]]
**Tensions.** None known.
