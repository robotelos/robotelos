---
id: QR-027
type: quality-requirement
title: "Revoked or stale authority cannot authorize new effects"
status: draft
created: 2026-12-11
updated: 2026-12-12
sources: ["[[raw/sources/SRC-009-workload-isolation-and-capability-security]]"]
related: ["[[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]"]
tags: [quality-requirement]
dimensions: ["secure","reliable"]
priority: must
testable: false
---

# Revoked or stale authority cannot authorize new effects

**Q42 dimensions.** Secure, Reliable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A principal or administrator revokes authority, or an approval expires.
- **Stimulus.** A delayed, retried, delegated or restored operation attempts a new dispatch.
- **Environment.** Durable execution with policy/approval changes and possible provider response loss.
- **Response.** Revalidate current authority and deny unauthorized new dispatch; preserve UNKNOWN when prior effects may have happened.
- **Measure.** Proposed: 0 unauthorized new dispatches after revocation is committed and visible at the enforcement boundary, or after expiry; 0 duplicate effects from stale leases in the deterministic fault matrix. Document and test the check-to-send race and measured revocation propagation bound.

> [!note] Draft acceptance measure, not a measured result or accepted SLO. Set `testable: true` only after the scenario is verified under the repository's convention.

**Applies to.** [[FR-109-authorize-privileged-actions-at-the-trusted-dispatch-boundary]], [[FR-110-use-third-party-credentials-only-through-trusted-call-adapters]].
**Tensions.** [[QR-002-no-duplicated-or-guessed-external-effects]], [[QR-015-an-approval-request-expires]]; already in-flight external requests cannot always be recalled.
