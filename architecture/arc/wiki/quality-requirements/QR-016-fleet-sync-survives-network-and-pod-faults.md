---
id: QR-016
type: quality-requirement
title: "Fleet sync survives network and pod faults"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]"]
related: []
tags: [quality-requirement]
dimensions: [reliable]
priority: should
testable: true
---

# Fleet sync survives network and pod faults

**Q42 dimensions.** Reliable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** The network between fleet agent and control plane is cut or slowed, or pods are killed.
- **Stimulus.** Chaos Mesh faults during fleet sync.
- **Environment.** Kind cluster with Chaos Mesh (TestChaosFleetSyncSurvivesNetworkAndPodFaults).
- **Response.** The fleet agent converges to the desired state once the fault ends.
- **Measure.** The chaos test passes; the data plane keeps its last release during the fault.

Origin: robotelos fault-injection-strategy.md, tier 3.

**Applies to.** [[FR-008-manage-secrets-and-credentials-safely]], [[FR-006-run-robotelos-self-hosted]]
**Tensions.** None known.
