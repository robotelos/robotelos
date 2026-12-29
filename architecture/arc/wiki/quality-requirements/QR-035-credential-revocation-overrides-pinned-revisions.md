---
id: QR-035
type: quality-requirement
title: "Compromised credentials cannot remain in use"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [quality-requirement]
dimensions: [secure, safe, reliable]
priority: must
testable: true
---

# Compromised credentials cannot remain in use

**Quality goal / stakeholder benefit.** A tenant administrator must be able to stop use of a compromised key without waiting for agents to finish their canary rollouts or long-running tasks.

**Q42 dimensions.** Secure, Safe, Reliable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** Authorized tenant administrator.
- **Stimulus.** An authorized administrator revokes credential v3, which is pinned by several stable and candidate agent revisions and an ongoing execution.
- **Environment.** Connected and disconnected fleets, including cached credential material and a rollback target that references v3.
- **Response.** Once local revocation is durably applied, the engine denies subsequent resolutions and invalidates affected caches. A rollback to a revoked version is refused. The operator sees which revisions are blocked. Disconnected fleets enforce a bounded offline authorization policy and fail closed when it expires.
- **Measure (acceptance targets).**
  - 0 successful new resolutions of v3 after the local revocation commit, including cache-hit paths.
  - 0 new admissions to rollback targets known to require a revoked or unavailable credential.
  - Measure control-plane revocation commit to local deny enforcement for connected fleets. Separately test that an offline fleet denies use after its configured authorization expiry, including a warm cache and fleet restart. Numerical propagation and expiry bounds must be agreed before using this path for credential-backed production traffic.

**Applies to.** [[FR-120-roll-out-effective-agent-revisions]], [[FR-123-revoke-credentials-without-a-rollout]].
**Related quality scenarios.** [[QR-005-executions-are-pinned-to-an-immutable-release]], [[QR-016-fleet-sync-survives-network-and-pod-faults]].
**Tensions.** Execution continuity and offline availability may be reduced to prevent use of a compromised identity.

> [!note] Revocation is independent of rollout. This does not claim that a request already sent to an external provider can be recalled, or that a disconnected fleet learns of revocation instantly. Provider-side revocation is needed where applicable. These are target measures, not measured results. See [[ISS-002-confirm-effective-revision-and-quality-targets]] for open thresholds and decisions.
