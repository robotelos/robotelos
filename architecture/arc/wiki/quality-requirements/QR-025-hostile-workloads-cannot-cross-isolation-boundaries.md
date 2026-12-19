---
id: QR-025
type: quality-requirement
title: "Hostile workloads cannot cross isolation boundaries"
status: draft
created: 2026-12-11
updated: 2026-12-12
sources: ["[[raw/sources/SRC-009-workload-isolation-and-capability-security]]"]
related: ["[[SOL-013-workload-specific-isolation-and-trusted-capability-enforcement]]"]
tags: [quality-requirement]
dimensions: ["secure","safe"]
priority: must
testable: false
---

# Hostile workloads cannot cross isolation boundaries

**Q42 dimensions.** Secure, Safe.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A malicious or faulty customer-supplied program.
- **Stimulus.** Attempts to read host/runtime credentials, another principal's workspace, private endpoints or consume unbounded resources.
- **Environment.** Shared trusted runtime plus an isolated execution provider, including reuse and recovery.
- **Response.** Deny access and enforce resource limits; fail closed if the required boundary is unavailable.
- **Measure.** Proposed: 0 successful prohibited accesses or backend downgrades across the defined adversarial test matrix; all configured CPU/memory/time limits enforced by the provider. This is a bounded test claim, not proof against all escapes.

> [!note] Draft acceptance measure, not a measured result or accepted SLO. Set `testable: true` only after the scenario is verified under the repository's convention.

**Applies to.** [[FR-108-execute-untrusted-code-in-an-on-demand-isolated-environment]], [[FR-110-use-third-party-credentials-only-through-trusted-call-adapters]].
**Tensions.** [[QR-013-one-noisy-principal-does-not-starve-others]]; stronger isolation may increase startup latency.
