---
id: QR-029
type: quality-requirement
title: "Restored environments cannot resurrect expired authority or duplicate effects"
status: draft
created: 2026-12-11
updated: 2026-12-12
sources: ["[[raw/sources/SRC-009-workload-isolation-and-capability-security]]"]
related: ["[[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]"]
tags: [quality-requirement]
dimensions: ["reliable","secure"]
priority: must
testable: false
---

# Restored environments cannot resurrect expired authority or duplicate effects

**Q42 dimensions.** Reliable, Secure.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** An isolated worker fails or a prior environment snapshot is restored.
- **Stimulus.** The restored process presents stale execution state, credentials or effect requests.
- **Environment.** Engine-owned durable state, isolated sandbox provider with optional snapshots, and fault injection.
- **Response.** Use current fenced execution state and current authority; reject stale dispatches, reconcile ambiguous outcomes and recover independently of sandbox memory.
- **Measure.** Proposed: 0 duplicate external writes and 0 stale/revoked-grant dispatches in worker-loss, snapshot-restore and unknown-effect fault cases; 100% of committed Operation records retained in the test. Record snapshot upload durability separately.

> [!note] Draft acceptance measure, not a measured result or accepted SLO. Set `testable: true` only after the scenario is verified under the repository's convention.

**Applies to.** [[FR-108-execute-untrusted-code-in-an-on-demand-isolated-environment]], [[FR-109-authorize-privileged-actions-at-the-trusted-dispatch-boundary]], [[FR-110-use-third-party-credentials-only-through-trusted-call-adapters]].
**Tensions.** [[QR-001-accepted-work-survives-restarts-and-lost-clients]], [[QR-002-no-duplicated-or-guessed-external-effects]].
