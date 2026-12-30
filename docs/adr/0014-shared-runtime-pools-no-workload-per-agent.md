# ADR 0014: Shared runtime pools, no workload per agent

- **Status:** Accepted, 2026-11-25 (owner decision O7 of the architecture consolidation). Proposed 2026-11-16; direction agreed with the project owner in discussion.
- **Implemented:** partly. Decisions 1, 2 and 5 are built (pools as infrastructure intent, configuration as the compiled release). Decision 3 (delegation as an engine operation) and decision 4 (dedicated pools restricted to accounts or agents) are not built. See "Amendments" at the end.
- **Date:** 2026-11-16
- **Scope:** Whether Robotelos creates a Kubernetes workload (and a ConfigMap) per agent, or runs agents on shared runtime pools. Not the choice between Kubernetes and Agent Substrate as the pool backend (open; "PRD section 18" here means `docs/architecture/hybrid-control-plane-prd.md`, not `docs/PRD.md`).
- **Depends on:** ADR 0001, 0002, 0013 and `docs/PRD.md` section 5.3.

## In short

**Problem.** One option was a binary or Kubernetes workload per agent, reconciled like Argo CD applications. Agents delegate to sub-agents, and the harness is a stateless step.

**Options.**

- A workload per agent, configured through ConfigMaps
- Shared runtime pools

**Decision.** Agents run on shared runtime pools, defined by a runtime profile (image, capacity, placement) rather than by agent. Configuration is the compiled release in the data database, so a publish writes no Kubernetes object. Delegation is an engine operation.

## Context

One alternative is a binary per agent, configured through ConfigMaps, with Robotelos creating and reconciling a Kubernetes resource per agent as Argo CD does for applications. Robotelos agents can delegate to sub-agents: a delegation is a child execution with its own pinned release, an attenuated grant, a budget and a deadline. Progress is owned by the engine, and the harness is a stateless bounded step (ADR 0002).

## Decision

1. **No workload per agent.** Agents run on shared runtime pools. A pool is defined by a runtime profile (image, capacity, placement), not by an agent.
2. **Configuration is the compiled release** in the data database (ADR 0013), not a ConfigMap. A publish writes no Kubernetes object.
3. **Delegation is an engine operation.** The engine records the child run (release id, digest, attenuated grant) in the same transaction as the parent's decision. Any harness instance may run it. The parent waits through a durable wait.
4. **A dedicated pool is a placement profile, not a different model.** For regulated accounts, customer-supplied images or noisy agents, a pool may be restricted to named accounts or agents. It uses the same `AgentRuntimePool`, the same release distribution and the same pinning.
5. **Changing a configuration-only release never touches Kubernetes.** A release that pins an image requires that image to be available in the target pool, and this is part of `Applied`.

## Consequences

- Sub-agents need no extra infrastructure, discovery or scaling rules.
- Thousands of mostly idle agents cost no workloads.
- Isolation inside a shared pool must be defined (process, sandbox or actor) and tested; this ADR does not define it.
- Whether the pool backend is Kubernetes Deployments, Substrate WorkerPools or both is decided separately, and must reconcile with ADR 0001's one actor per run default.

## Not verified

No measurement of pod count, cold start or ConfigMap limits was done here; the statements come from the ADRs and general Kubernetes behaviour. The earlier version runs agents on a shared runtime today.

## Amendments (2026-11-25)

Status changed from Proposed to Accepted by the project owner (consolidation decision O7). Checked against the code on 2026-11-25 (read, not run):

- **Implemented.** A pool is infrastructure intent: table `runtime_pool_intents` (`db/control/migrations/20261117100001_control_plane_resources.sql`), the `PutRuntimePool`, `GetRuntimePool`, `ListRuntimePools` and `DeleteRuntimePool` RPCs of the `Fleets` service (`api/proto/robotelos/controlplane/v1/platform.proto`), `fleet.Pool` (`fleet/types.go`) and the `AgentRuntimePool` custom resource (`operator/api/v1alpha1/types.go`). An agent's configuration is the compiled release (ADR 0013); no code path was found that creates a workload or a ConfigMap per agent.
- **Not implemented.** Decision 3: the engine records no child run; a search of `runtime/dataplane/engine` for a child or parent run finds none. Decision 4: no pool is restricted to named accounts or agents. The isolation inside a shared pool (named under Consequences) is still undefined.
- **Narrowed by a later decision.** Agent runs in a sandbox sit behind an `agent.run` capability as a child run with a durable wait, on Substrate through `hosts.ExecutionHost` (ADR 0022, TARGET). That is the first user of decision 3.
- **Open details that stay open:** the pool backend (Kubernetes Deployments, Substrate WorkerPools or both) and its fit with ADR 0001's one actor per run; nothing under "Not verified" has been measured since.
