---
id: SOL-013
type: solution-strategy
title: "Workload-specific isolation and trusted capability enforcement"
status: draft
created: 2026-12-11
updated: 2026-12-12
sources: ["[[raw/sources/SRC-009-workload-isolation-and-capability-security]]"]
related: ["[[SOL-006-defense-in-depth-for-tenants-identity-and-credentials]]","[[BB-017-execution-providers]]","[[CC-002-the-engine-is-the-credential-broker]]"]
tags: [solution-strategy]
drivers: ["[[FR-107-run-trusted-agent-work-in-shared-pools-without-per-user-workloads]]","[[FR-108-execute-untrusted-code-in-an-on-demand-isolated-environment]]","[[FR-109-authorize-privileged-actions-at-the-trusted-dispatch-boundary]]","[[FR-110-use-third-party-credentials-only-through-trusted-call-adapters]]","[[FR-111-enforce-disclosure-rules-on-data-from-untrusted-sources]]","[[QR-025-hostile-workloads-cannot-cross-isolation-boundaries]]","[[QR-026-idle-logical-agents-consume-no-dedicated-execution-compute]]","[[QR-027-revoked-or-stale-authority-cannot-authorize-new-effects]]","[[QR-028-security-enforcement-preserves-native-interaction-latency]]","[[QR-029-restored-environments-cannot-resurrect-expired-authority-or-duplicate-effects]]"]
decisions: ["[[DR-002-engine-owned-progression-and-a-single-operation-ledger]]","[[DR-014-shared-runtime-pools-no-workload-per-agent]]","[[DR-024-execution-providers-sandboxes-and-webassembly]]","[[DR-039-fine-grained-authorization-extend-the-native-model-no-relati]]","[[DR-025-agent-visibility-addressing-and-tenant-isolation-on-the-data]]"]
state: target
superseded-by:
---

# Workload-specific isolation and trusted capability enforcement

> follows [[arc42]] (section 4). Proposed refinement of existing ADRs; not a new accepted decision.

## Strategy

- Share trusted orchestration and allocate isolated environments only for work that requires them ([[DR-014-shared-runtime-pools-no-workload-per-agent]], [[DR-024-execution-providers-sandboxes-and-webassembly]]). Account/party, logical execution and isolation identity are distinct. Dedicated tenant pools are an optional placement profile.
- The engine and the existing Broker remain the authoritative progression and effect boundary ([[DR-002-engine-owned-progression-and-a-single-operation-ledger]]). Native typed policy and scoped grants are the proposed approach ([[DR-039-fine-grained-authorization-extend-the-native-model-no-relati]]); no new application policy engine or relationship database is assumed. The trusted boundary revalidates exact effects and mediates credentials.
- Preserve authenticated scope and RLS ([[DR-025-agent-visibility-addressing-and-tenant-isolation-on-the-data]], [[CC-001-tenant-isolation-with-row-level-security]]); account filtering is not sufficient for private resources of a foreign principal in the same account. Shared Go workers are trusted components, not security sandboxes.
- Reuse the two abstractions in [[DR-024-execution-providers-sandboxes-and-webassembly]]: execution provider for an Operation; sandbox provider for an isolated environment. Prefer Agent Substrate as the first Kubernetes candidate behind the existing host adapter, conditional on live evidence. Evaluate gVisor/Cloud Hypervisor support, identity, network policy and worker lifecycle; compare E2B or Kubernetes Agent Sandbox only for a demonstrated gap. No mandatory Kubernetes or vendor service for native workloads.
- Keep process snapshots separate from authoritative business state. Stable Operation IDs, fencing and UNKNOWN reconciliation survive loss or restoration of a sandbox ([[CC-003-durable-progress-through-the-operation-ledger]]). Controlled egress and conservative provenance complement, rather than replace, business authorization.

## Ownership and placement

| Responsibility | Owner |
| --- | --- |
| Agent definitions, release pinning, fleet admission and minimum isolation requirements | Robotelos control plane / fleet |
| Goal/task state, dispatch authorization, grants, credentials, Operation ledger | Robotelos trusted data plane / engine |
| Isolated environment allocation, worker placement, suspend/resume and cleanup | Sandbox provider (Agent Substrate candidate) |
| Files and snapshots | Scoped provider workspace; committed artifacts and business evidence remain Robotelos-owned |

Trusted API calls need no sandbox. Arbitrary code needs isolated execution; browser sessions need isolated profiles and controlled egress. Regulated deployments may require dedicated runtime/storage. Placement never grants capability authority.

## Proposed delivery order

1. **P0 — Trust boundaries.** Inventory existing pool, role, RLS and identity implementation, define a scope matrix, reconcile ADRs and close verified cross-principal gaps.
2. **P0 — Mandatory authorization and secret mediation.** Decide open ADR 0035 points and [#333](https://github.com/robotelos/robotelos/issues/333)'s injection boundary, reuse approval waits and the Operation ledger, and test expiry, revocation, retries and denied actions.
3. **P1 — Isolated execution.** Inspect the existing Substrate adapter and lifecycle tests; exercise one bounded operation using the existing seam, then test worker loss, cancellation, snapshot durability, quota and isolation. Record a provider adoption ADR only after live validation.
4. **P2 — Defense in depth.** Extend provenance, disclosure controls and browser isolation as justified, with redacted security telemetry and measured regression gates.

Implementation tracking: [robotelos #389](https://github.com/robotelos/robotelos/issues/389) and its five solution-strategy comments. Reviewable source-code findings, concrete child issues and live benchmarks are prerequisites for claiming delivery.

## Open decisions

- Exact dispatch-time grant/revocation consistency and credential injection path; proposals do not supersede existing accepted ADRs.
- Isolation backend, provider/version and EKS requirements after live PoC; snapshot durability and cost/latency budgets.
- Which workloads need persistent isolated workspaces, dedicated tenant infrastructure or optional richer information-flow enforcement.
