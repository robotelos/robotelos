---
id: QR-002
type: quality-requirement
title: No duplicated or guessed external effects
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [quality-requirement]
dimensions: [reliable, safe]
priority: must
testable: false
---

# No duplicated or guessed external effects

**Q42 dimensions.** Reliable, Safe.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A capability call whose outcome is ambiguous (timeout, crash after send).
- **Stimulus.** The engine recovers the run.
- **Environment.** Recovery after a failure.
- **Response.** The effect keeps its idempotency identity, is reconciled, and stays UNKNOWN until reconciled; it is never retried as a fresh create nor reported as a failure.
- **Measure.** Proposed: 0 duplicate effects and 0 UNKNOWN outcomes reported as success or failure in the fault-injection suite.

> [!note] The measure is a draft, proposed by the agent and kept as such by the core maintainer ([[raw/sources/SRC-001-robotelos-prd-2026-12-02]], closing round Q3); set `testable: true` once a test suite checks it. The PRD states the rule without a threshold.

**Applies to.** [[FR-004-execute-work-durably-with-safe-effects]], [[FR-021-reconcile-an-ambiguous-effect-instead-of-retrying-it]], [[FR-030-the-next-fallback-choice-runs-only-after-a-refusal-with-evid]], [[FR-036-a-repeated-request-in-one-conversation-does-not-create-a-sec]]
**Tensions.** [[QR-001-accepted-work-survives-restarts-and-lost-clients]]: an UNKNOWN outcome stops automatic progress until it is reconciled.
