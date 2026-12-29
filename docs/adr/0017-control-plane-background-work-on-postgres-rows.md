# ADR 0017: Control plane background work stays on PostgreSQL rows: no River, no DBOS

- **Status:** Accepted, 2026-11-18. Drafted by an architecture review (not published) that compared River, DBOS, the Kubernetes work queue and the existing reconciler. Built so far: per-event isolation with backoff and parking, a progress deadline, outbox retention (`reconcile`) and the NOTIFY wake-up of the reconciler (`outbox_events` notifies per statement; `Worker.Run` listens and keeps its tick as the backstop; a deployment reached the fleet revision in 22 ms against an hour-long tick).
- **Implemented:** partly (2026-11-25), as the status line above lists. Verified by existence: `runtime/controlplane/internal/reconcile`. "The PRD (§13, §18)" below means `docs/architecture/hybrid-control-plane-prd.md`.
- **Date:** 2026-11-18
- **Scope:** How the control plane runs reconciliation, background jobs and long-lived workflows (promotion with approval, canary steps, rollback). Not the engine's execution model (ADR 0002). Not the Kubernetes operator, which keeps controller-runtime.
- **Depends on:** ADR 0002, 0013, 0015, 0018. `docs/architecture/queues-and-schedulers.md`.
- **Evidence:** shallow-clone source reads of riverqueue/river `1f19003` (v0.51.2) and dbos-inc/dbos-transact-golang `de9ba0c` (v1.9.0), client-go `71f6edb` and controller-runtime `aa5ca99`, with file and line references in the review document. Repository code: `runtime/controlplane/internal/reconcile/reconcile.go`, `deploy/advance.go`, `deploy/deploy.go`, `deploy/promotion.go`.

## In short

**Problem.** The PRD left open how the control plane runs background work such as rollouts and promotions. It already had an outbox, level-based reconcilers and locks.

**Options.**

- River for jobs
- DBOS for jobs and workflows
- River plus DBOS
- A workflow per rollout
- Rows in the control database advanced by reconcilers

**Decision.** Background work is rows in the control database, advanced by level-based reconcilers that are safe to repeat and to run in several replicas. Long-lived workflows are explicit state rows. No job framework is added.

## Context

The PRD (§13, §18) leaves "River vs a small outbox-driven worker" open. The product owner's initial preference was DBOS for finite jobs and workflows, plus the Kubernetes workqueue for continuous local reconciliation, provided the source review showed this to be simpler.

The control plane already has:

- An outbox written in the same transaction as every desired-state change.
- A level-based reconciler (`Dispatch`, `Settle`, `Progress`) with `SKIP LOCKED`.
- An advisory lock per agent and environment, plus a generation compare-and-set.
- Promotions and canary steps as explicit state machines in rows. Waits are expressed as a due time (`step_started_at` plus pause) or as a state (`awaiting_approval`).

The source review found:

1. **River** offers transactional insert (`InsertTx`) and good retries. Its license is MPL-2.0, which `scripts/dependency-licenses.ps1` refuses. Global and partitioned concurrency appear to be Pro-only. Completion is not fenced by attempt.
2. **DBOS** offers transactional enqueue only when the application's tables live in DBOS's system database. In the open-source edition:
   - It recovers PENDING workflows only for the same executor ID (default `"local"`), with no lease.
   - It pins workflows to the binary's version hash.
   - It holds a waiting workflow (sleep, receive) in memory. Database-backed suspension and automatic version upgrade are Enterprise features.
3. **client-go workqueue** gives correct per-key deduplication in memory and is already used, through controller-runtime, in the operator.
4. The existing reconciler lacks per-item retry, backoff and poison isolation, a dispatcher wake-up, health-gated canary steps and a progress deadline.

## Decision

1. **Background work is rows in the control database, advanced by level-based reconcilers.** A reconciler pass reads current rows, writes its effect and its handled mark in one transaction, and is safe to repeat and to run in several replicas (`SKIP LOCKED`, advisory locks per target, generation compare-and-set).
2. **Long-lived workflows are explicit state machines on the resource they change**, not workflow instances:
   - A promotion is `promotion_requests.state`.
   - A canary is `agent_rollouts.current_step` with `step_started_at`.
   - A wait is a state or a due time that a reconciler scans for. No workflow runs per deployed agent.
   - A reconciler that changes spec does so only along steps a person declared, under the same lock and compare-and-set as the API.
3. **River is not used.** Reason: the license policy, a second job model and schema, and no RLS fit. Revisit only if the license policy changes, with a recorded reason.
4. **DBOS is not used in the control plane.** Reason: the transactional-enqueue constraint, executor ID and version semantics in the open-source edition, and in-memory waits. Revisit for a multi-step workflow with non-database side effects that must not repeat (for example an evaluation run against model providers). That revisit runs on the data database with an explicit `ApplicationVersion` and per-replica `ExecutorID`, in its own ADR.
5. **The client-go workqueue stays inside the operator** (controller-runtime). The platform module does not import it. The fleet agent remains one level-based loop over one snapshot.
6. **A generic `control_jobs` table** (`kind`, `account_id`, `payload`, `run_at`, `status`, `lease_until`, `attempts`, `last_error`), claimed with `SKIP LOCKED`, is added **when the first finite background job is built** (retention, artifact garbage collection). It is not added before. Compile and snapshot stay synchronous and on demand.
7. **Required hardening of the reconciler**, each change test first:
   - (a) Per-item isolation, with capped exponential backoff in `next_attempt_at` and a parked state after N attempts. Count the parked items.
   - (b) A dispatcher wake-up by coalesced post-commit `NOTIFY`, with the tick kept as the backstop.
   - (c) A canary step is due only when its pause has elapsed **and** every expected fleet reports the current generation `Ready`. `Degraded` pauses the rollout with a reason.
   - (d) A canary promotion succeeds only when its rollout completes and is `Ready`.
   - (e) A progress deadline before a revision fails.
   - (f) Retention for processed outbox rows.
8. **Leader election is never a fence.** Any work that needs a single runner holds a lease row with an epoch, which every write checks.

## Consequences

- No new dependency, schema or operational component. Tenant isolation (RLS) and the migration and pgTAP discipline cover every job.
- Robotelos owns its retry and backoff code (about 60 lines) and its tests. The edge cases are the ones listed in decision 7.
- Workflow semantics stay visible as data. The API and the console read the same rows the reconciler acts on.
- If many independent job kinds appear, the `control_jobs` table grows into a small queue. That is the point at which to re-score River or DBOS against it.

## Alternatives considered

| Option | Why not |
|---|---|
| River for control-plane jobs | MPL-2.0. Duplicates the outbox. Pro-only partitioned concurrency |
| DBOS for jobs and workflows | Requires app tables in DBOS's system database for atomic enqueue. Executor ID and version recovery rules. In-memory waits for approvals that last days |
| River for jobs plus DBOS for workflows | Two job models, two schemas, and both sets of costs |
| A workflow per rollout or deployed agent | Must cancel and restart on every spec edit. Contradicts "always read the latest desired state" |

## Tests

These are first, against real PostgreSQL. They are scenarios T3, T4, T7, T8 and T11 of that review:

- A poison outbox event is parked and the others still dispatch.
- A degraded canary step does not advance.
- A canary promotion succeeds only at completion.
- A transient `Degraded` before the deadline does not fail a promotion.
- A reconciler killed mid-pass resumes without a duplicate step.
