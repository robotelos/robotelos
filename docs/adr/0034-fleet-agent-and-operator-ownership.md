# ADR 0034: Fleet agent and Kubernetes operator ownership

- **Status:** Accepted
- **Implemented:** The projection and reconciliation split exists today. See [the migration plan](../architecture/monorepo-migration.md) for build and dependency checks.
- **Depends on:** [ADR 0013](0013-separate-control-plane-and-data-plane-databases.md), [ADR 0014](0014-shared-runtime-pools-no-workload-per-agent.md), and [ADR 0015](0015-fleet-sync-watch-manifest-and-observation-streams.md).

## In short

**Problem.** Who writes what between the fleet agent and the Kubernetes operator was unclear, and the operator should not need control-plane credentials.

**Options.**

- The operator reads the control plane directly
- The fleet agent projects desired pools, the operator reconciles them

**Decision.** The control database is authoritative for fleet intent. The fleet agent syncs outbound, activates releases and is the only writer of the desired pool spec. The operator reconciles Kubernetes objects for pools and holds no control-plane credential. Activating a release is kept separate from changing infrastructure.

## Decision

The Control Plane's PostgreSQL database is authoritative for fleet intent. The
Fleet Agent initiates outbound synchronization, verifies and caches snapshots,
activates compiled releases, and reports observations. Its optional Kubernetes
adapter is the sole writer of the desired `AgentRuntimePool.spec`.

The Kubernetes Operator reconciles pool-owned Deployments, Services, and HPAs.
It writes pool status and handles finalizers. Use separate Deployments, service
accounts, and RBAC for the Fleet Agent and Operator. The operator has no
Control Plane credential. The Kubernetes-free fleet path disables pool projection
and retains release activation and observation.

Keep release activation separate from infrastructure reconciliation. A
configuration-only release changes the release store without changing a workload.
Preserve last known good releases across disconnects, reject stale revisions,
and preserve active run release pins and fencing.
