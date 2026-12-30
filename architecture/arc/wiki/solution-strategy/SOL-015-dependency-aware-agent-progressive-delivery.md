---
id: SOL-015
type: solution-strategy
title: "Dependency-aware agent progressive delivery"
status: draft
created: 2026-12-12
updated: 2026-12-29
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]","[[raw/sources/SRC-015-principal-aware-shared-agent-definitions]]"]
related: []
tags: [solution-strategy]
drivers: ["[[GOAL-008-organizations-own-the-entire-agent-lifecycle]]","[[QR-023-effective-revision-reproducibility]]","[[QR-024-dependency-reconciliation-converges-after-faults]]","[[QR-035-credential-revocation-overrides-pinned-revisions]]","[[QR-036-rollout-evidence-is-current-and-sufficient]]","[[QR-037-dependency-updates-do-not-slow-execution-admission]]","[[QR-038-dependency-provenance-is-auditable-without-secret-values]]","[[CON-010-one-logical-agent-rollout-mechanism]]","[[CON-011-logical-agent-delivery-is-kubernetes-independent]]","[[CON-009-credential-values-stay-in-the-fleet-trust-zone]]","[[QR-039-scalable-dependency-updates]]","[[QR-040-confidential-deployment-metadata]]","[[GOAL-017-continuous-evidence-based-agent-improvement]]","[[GOAL-013-infrastructure-and-provider-independence]]","[[GOAL-014-autonomy-remains-under-human-and-organizational-control]]","[[GOAL-015-economical-operation-at-scale]]","[[GOAL-020-operational-transparency-and-safe-intervention]]"]
decisions: ["[[DR-013-separate-control-plane-and-data-plane-databases-with-a-compi]]","[[DR-014-shared-runtime-pools-no-workload-per-agent]]","[[DR-018-agent-rollouts-and-promotions-as-desired-state-resources]]","[[DR-015-fleet-sync-by-watch-manifest-and-observation-and-a-synced-or]]"]
state: target
superseded-by:
---

# Dependency-aware agent progressive delivery

> follows [[arc42]] (section 4). Proposed target; source authority remains the robotelos ADRs pending [[ISS-001-align-agent-delivery-adrs-with-owner-direction]].

## Design in one example

Concierge and Travel share an MCP server; Billing does not. An administrator changes the production URL from binding v4 to v5 and later supplies credential v3 instead of v2. Each eligible consumer gets a candidate for its own environment, without editing its authored agent definition. Stable stays unchanged. After verification and an authorized canary, the administrator promotes the exact tested configuration or restores the previous usable one. A step already started keeps its configuration. Goals move to the eligible one at their next safe point. Not built yet for goals.

Three identities must remain distinct:

| Identity | Meaning | Example |
|---|---|---|
| Agent definition version | Authored instructions, strategy and dependency selectors | Concierge v7 |
| Compiled [[DT-012-release]] | Environment-independent immutable artifact | Release 12, same digest in staging and production |
| Effective agent revision (proposed term) | Artifact plus exact resolved dependency versions for one environment | prod r22 = release 12 + binding v4 + credential v2; prod r23 = same release + binding v5 + credential v3 |

An effective revision is immutable; its dependency lock records exact non-secret version IDs. The [[DT-013-rollout]] generation is mutable delivery intent, not configuration identity. Raising canary weight changes delivery intent, not the identity of r23. Rolling back points a new generation at r22. [Proposed ADR 0046](https://github.com/robotelos/robotelos/blob/8a2e832ae41dc6bee5f94ee9d8574819fe608c37/docs/adr/0046-effective-revisions-for-agent-delivery.md) recommends a dedicated effective revision record.

## Strategy: from change to serving agent

| Step and owner | Mechanism and reason | Requirements realized |
|---|---|---|
| 1. Resource management ([[BB-010-resource-management]]) | Commit a new dependency version and durable change notification in one PostgreSQL transaction; distinguish logical credential updates from routine token renewal or key rewrap. Secret intake remains fleet-local. | [[FR-117-version-and-lock-agent-dependencies]], [[FR-119-generate-candidates-after-dependency-changes]], [[QR-024-dependency-reconciliation-converges-after-faults]], [[QR-040-confidential-deployment-metadata]] |
| 2. Dependency Manager (within resource management and release compiler) | Index declared resource selectors and reverse version edges, traverse direct/transitive consumers and resolve environment overrides. Compare actual effective configurations; report fixed pins separately. Reconcile authoritative state, not event ordering. Recover missed notifications and resume bounded idempotent jobs. | [[FR-118-identify-agents-affected-by-dependency-changes]], [[FR-119-generate-candidates-after-dependency-changes]], [[QR-024-dependency-reconciliation-converges-after-faults]], [[QR-039-scalable-dependency-updates]] |
| 3. Release compiler ([[BB-011-release-compiler]]) | Resolve a consistent dependency snapshot; validate references and compatibility; canonicalize the artifact ID and non-secret lock for a content identity. Persist immutable versions, dependency diff and cause; equal locks within agent/environment deduplicate. Preserve the existing candidate under test; authorize any supersession. | [[FR-117-version-and-lock-agent-dependencies]], [[FR-119-generate-candidates-after-dependency-changes]], [[QR-023-effective-revision-reproducibility]], [[QR-038-dependency-provenance-is-auditable-without-secret-values]], [[QR-040-confidential-deployment-metadata]] |
| 4. Rollout preparation ([[BB-012-rollouts-and-environments]]) | Prepare the effective revision independently of activation. Stage the exact lock in required fleets at zero traffic. Pull it via [[BB-013-fleet-sync]] and require effective revision/generation observations and dependency readiness before authorizing canary admission. Keep final promotion separately gated. | [[FR-120-roll-out-effective-agent-revisions]], [[FR-121-check-dependency-readiness-in-target-fleets]], [[QR-036-rollout-evidence-is-current-and-sufficient]] |
| 5. Fleet-local admission ([[BB-014-release-store]], [[BB-015-gateway-role]], [[BB-016-engine-role]]) | Select the complete stable or candidate revision through the owner's cohort for goal runs and for a chat with exactly one principal, and through the conversation cohort for a chat with several. Persist the conversation and execution selection before effects. Check local revision eligibility on each new-run admission, including runs from a pinned conversation, and at each safe point of a goal ([ADR 0063](https://github.com/robotelos/robotelos/blob/main/docs/adr/0063-one-assistant-address-and-the-release-it-follows.md)). Each step uses the lock of one recorded revision, and a step resumed after a restart uses its original local lock. Gateway and engine enforce current authorization and revocation. | [[FR-120-roll-out-effective-agent-revisions]], [[QR-023-effective-revision-reproducibility]], [[QR-037-dependency-updates-do-not-slow-execution-admission]] |
| 6. Analysis and progression ([[BB-012-rollouts-and-environments]]) | Extend existing Dispatch/Settle/Progress and Evaluation/promotion evidence. Policy identifies required checks and observation window; results bind to candidate, stage, applicable generation, destination, policy and observation scope. Apply the same progression checks to manual and automatic transitions. An authorized abort can stop candidate admissions during an evidence outage. Rollback separately requires readiness and authorization for the exact prior revision. | [[FR-121-check-dependency-readiness-in-target-fleets]], [[FR-122-evaluate-candidates-and-remediate-regressions]], [[QR-036-rollout-evidence-is-current-and-sufficient]] |
| 7. Revocation and retention (resource management, fleet sync, engine) | Preserve signed intake, encrypted values and exact version resolution in the fleet trust zone. Apply monotonic revocation independently, deny new resolves and invalidate caches. Inventory dependencies held by active/candidate, retained rollback and eligible runs; guard deletion against concurrent references and never override revocation or erasure. | [[FR-123-revoke-credentials-without-a-rollout]], [[FR-124-retire-dependencies-with-reference-awareness]], [[QR-035-credential-revocation-overrides-pinned-revisions]], [[QR-040-confidential-deployment-metadata]] |
| 8. Operator interfaces ([[BB-006-web-ui]], [[BB-007-cli]], [[BB-008-mcp-server]]) | Expose authorized impact, revision diff, actor/cause, fleet conditions, evidence, approval and decision history from the same Control API operations. Support update policies without bypassing environment gates. | [[FR-125-inspect-and-control-dependency-updates]], [[QR-038-dependency-provenance-is-auditable-without-secret-values]], [[QR-040-confidential-deployment-metadata]] |

The Dependency Manager and Release Manager are logical responsibilities inside the existing Go Control Plane, not new services or a graph database. Do not query across control/data databases; distribute immutable snapshots through the existing pull protocol. Physical runtime pool reconciliation remains separate, per [[CON-011-logical-agent-delivery-is-kubernetes-independent]].

## Required transition behavior

- **Stage before serving.** Preparing a proposal changes no serving state. Stage the exact candidate at zero traffic, then authorize the canary, preview or immediate transition using that environment's rules. Where the destination requires live evidence, collect it after the required fleets observe the intended split. A new endpoint edit produces another proposal and cannot change the approved candidate.
- **Scope the observation.** Accept readiness only for the current authenticated fleet registration, control epoch, revision, generation and applied split. Revalidate membership and policy at the transition. A delayed pre-restore or replaced-fleet report cannot restore readiness.
- **Separate new admission from resume.** After a fleet applies an abort or rollback that withdraws a revision, a prior conversation pin cannot start another run on that revision. A step already started keeps its immutable pin, and a goal moves to the eligible release at its next safe point, subject to current authorization, dependency availability and revocation. A blocked conversation needs explicit recovery or a new conversation.
- **Prove actual consumption.** Existing connection snapshot coverage stops at projection. The URL slice needs one admitted engine execution that reaches the exact pinned MCP endpoint, through the existing Operation ledger. The accepted [ReAct storage decision](https://github.com/robotelos/robotelos/blob/7c6e2c7b72e4e36247231c32944bbe7c902baaf9/docs/adr/0024-react-on-the-operation-ledger.md#decision) must align with effective-revision storage and exact credential lookup before implementing those parts.
- **Fail closed on unknown references.** Normal hard deletion stays blocked until control and relevant fleet references are closed. Before purge, apply a version-specific retirement fence so an acknowledgment of zero eligible references remains valid under concurrent admission and rollback. An unreachable or unrestored fleet keeps the version retained.

## Quality goals and trade-offs

| Quality goal | Architectural tactic and verification |
|---|---|
| [[QR-023-effective-revision-reproducibility]] | Immutable effective lock and local pins; test exact identity on publish, canary, recovery and rollback. |
| [[QR-024-dependency-reconciliation-converges-after-faults]] | Indexed reverse dependency traversal plus durable level-based work, transactionally committed change hints and idempotent candidates; test crash/restart, missing/duplicate events and overrides. |
| [[QR-035-credential-revocation-overrides-pinned-revisions]] | Fleet-local exact-version resolution, cache invalidation and bounded offline authorization; test revocation on cached and disconnected paths. |
| [[QR-036-rollout-evidence-is-current-and-sufficient]] | Candidate-specific readiness/evaluation, authorization gates and admissibility checks; exercise missing data, outdated results and unhealthy fallback targets. |
| [[QR-037-dependency-updates-do-not-slow-execution-admission]] | Isolate control/data work and use local admission; measure admission and voice latency during fan-out and outage. |
| [[QR-038-dependency-provenance-is-auditable-without-secret-values]] | Persist causal history and reasoned decisions, expose through authorized adapters; verify every tested transition is explainable. |
| [[QR-039-scalable-dependency-updates]] | Indexed traversal, bounded work batches, backpressure and fair processing; measure candidate-generation throughput separately from serving latency and canary duration. |
| [[QR-040-confidential-deployment-metadata]] | Tenant/environment authorization, metadata-only snapshots and redaction; test planted credentials and forbidden graph access. |

Reuse existing [[QR-016-fleet-sync-survives-network-and-pod-faults]], [[QR-019-a-rollout-needs-no-redeployment]], [[QR-003-tenant-isolation]] and [[QR-014-no-secrets-or-payloads-in-telemetry]]. Faster promotion yields to sufficient evidence, background throughput yields to serving latency, offline availability yields to bounded revocation, and audit detail yields to confidentiality. No numerical SLO is asserted here.

## Reuse boundary

| Learn from | Native adaptation | Optional integration (not required for this feature) |
|---|---|---|
| [Flux Source Controller](https://github.com/fluxcd/source-controller) and [Image Automation](https://github.com/fluxcd/image-automation-controller) | Immutable source revision/provenance and dependency-update automation; a source change prepares a candidate rather than activating production | Git/OCI import adapter |
| [Flux Kustomize Controller](https://github.com/fluxcd/kustomize-controller) | Dependency readiness, observed state, inventory and idempotent reconciliation | Kubernetes infrastructure management |
| [Flagger](https://github.com/fluxcd/flagger/blob/main/pkg/controller/scheduler.go) | Detect dependency changes, continuous analysis, failure handling and safe rollback (check previous target) | Physical workload canaries |
| [Argo Rollouts](https://github.com/argoproj/argo-rollouts) | Separate analysis policy from result, explicit steps and pause/abort/progression | Physical runtime pool rollout or external analysis provider |
| [Flux Go libraries](https://github.com/fluxcd/pkg) | Evaluate auth, cache, conditions and SSA individually for suitable boundaries | Infrastructure/federation adapters, subject to security/license/dependency review |

Neither connections nor credentials get their own rollout controllers. The operator does not create Kubernetes resources per logical agent. SOPS and external secret operators may manage platform bootstrap secrets; tenant credential values stay within the fleet trust boundary.

## Delivery sequence

1. Review the ADR and validate migration from existing deployment and conversation pins. Prove a shared URL change through real fleet admission: same artifact, distinct tested lock, canary and exact rollback.
2. Prove fleet-local credential rotation, exact-version readiness and revocation at engine use. Enforce evidence and normal deletion guards in the first applicable slice.
3. Complete typed transitive impact, continuous analysis and safe remediation. Then finish retention, surface parity and separate serving/fan-out benchmarks.

The [implementation plan](https://github.com/robotelos/robotelos/blob/8a2e832ae41dc6bee5f94ee9d8574819fe608c37/docs/architecture/dependency-aware-agent-delivery-plan.md) contains the code review, task list, upgrade path and test traceability. Progress is tracked in [implementation issue 450](https://github.com/robotelos/robotelos/issues/450). [[SOL-007-immutable-releases-delivered-as-desired-state]] records prior architecture. [[ISS-001-align-agent-delivery-adrs-with-owner-direction]] and [[ISS-002-confirm-effective-revision-and-quality-targets]] track outstanding authority and design choices. This strategy is target, not a delivery claim.

## Principal-bound runtime resources (proposed clarification)

The shared concierge requires a distinction between immutable deployment dependencies and personal resource slots resolved under current principal authority. Slot contract, shared provider and deployment binding changes retain AgentRollout. Personal preference and personal authorization changes do not create a deployment revision. Record nonsecret execution context and binding references where needed; revocation wins. [#642](https://github.com/robotelos/robotelos/issues/642) and [#645](https://github.com/robotelos/robotelos/issues/645) must reconcile this with #450 and ADR 0025/0049 before implementation; this draft does not override accepted ADRs. See [[SOL-017-principal-aware-agent-instance-resolution]].
