# Learnings from Gardener

> Status: HISTORICAL (record) | 2026-11-25 | Analysis of 2026-11-17 against an older branch; not a decision. Control plane decisions: ADR 0013, 0014, 0015.

Status: **analysis**, 2026-11-17. Source: `github.com/gardener/gardener` (Apache-2.0), main branch at commit `66b8659`, read as a shallow clone.
Code and docs were read; the API server, the controllers and the admission chain were **not run**. Robotelos facts come from branch
`claude/robotelos-go-prd-plan-review-c5ae6c` (commit `f194c5f`: control plane proof of concept, operator, fleet agent, ADR 0011 to 0015, hybrid control
plane PRD). **The first version of this note was written against an older checkout that had none of that, and was wrong about it**; this version
replaces it. Gardener's domain is not ours, so we take patterns, not code, and no source is copied.

## What Robotelos already has, in Gardener's terms

Gardener calls itself an operator-pattern platform: `gardener-apiserver` ~ `kube-apiserver`, `gardener-controller-manager` ~ `kube-controller-manager`,
`gardener-scheduler` ~ `kube-scheduler`, and `gardenlet`, the agent on every seed cluster, ~ `kubelet` (`docs/concepts/gardenlet.md`). Robotelos has a
comparable split, with PostgreSQL in place of etcd:

| Gardener | Robotelos (branch above) |
| --- | --- |
| `gardener-apiserver`, kubectl-usable API | Platform API (gRPC and REST), `robotelos agent apply -f` and 31 more commands; a test fails if an RPC has no command |
| controllers reconciling desired and observed state | `reconcile` worker: outbox to per-fleet revisions, then settles deployments from what fleets observed |
| `gardenlet` on a seed | Fleet agent: durable cache, last-known-good, reports Applied and Ready separately |
| `Seed` | Fleet; a fleet class (prod, nonprod) derived from the environment |
| status with `observedGeneration` | `generation`, `expected_generation`, `observed_generation`, `in_sync`; the operator reports `observedSourceGeneration` |
| one writer per spec and per status | The projector writes the pool spec, the operator writes its status (operator README) |
| scheduler binding a shoot to a seed | Placement of a deployment on a pool: **open** in the PoC |

So the control plane is a database-backed reconciler with a Kubernetes-shaped API and CLI. Gardener is a useful mirror for what it still lacks.

## Does the reconciler and operator mean the control plane runs inside Kubernetes?

**No, by design.** There are two different reconcilers and only one of them touches Kubernetes.

- The **control plane** (`accounts` API, `reconciler`, `fleets` coordinator) runs against PostgreSQL. The hybrid PRD states that Kubernetes CRDs are
  not the authoritative store for logical agent definitions, and the PoC runs the control plane on the host against a kind cluster.
- The **operator** runs in a *fleet's* cluster and reconciles one CRD, `AgentRuntimePool` (a shared Deployment, Service and optional HPA, never one
  per agent, ADR 0014). The CRD is a derived projection of pool intent written by the fleet agent, which dials out to the coordinator.

Kubernetes is therefore a **runtime-pool backend**, one of possibly several (Substrate versus Kubernetes pools is still open). The control plane
could be deployed on Kubernetes like any service, but nothing requires it, and nothing in it depends on a Kubernetes API. This is Gardener's shape
turned around: Gardener needs a Kubernetes cluster to host its own API; Robotelos keeps its API in PostgreSQL and uses Kubernetes only below the fleet.

## The kubectl question, now answered mostly by the project

The three options from the first version map as follows:

| Option | Status in Robotelos |
| --- | --- |
| Aggregated API server (Gardener's model) | **Not taken.** Would make Kubernetes a mandatory host and put Kubernetes identity in front of ours. Do not build it. |
| CRDs for logical agents (`AgentDefinition`, `AgentVersion`) | **Rejected by the PRD** as non-goals. CRDs exist only for infrastructure (`AgentRuntimePool`). A GitOps adapter on top stays possible but unrequested. |
| Own API and CLI with a Kubernetes-shaped model | **Built.** `agent apply -f`, REST under `/api/v1/accounts/{account_id}/...`, optimistic concurrency by `expected_generation`. |

The remaining question is only whether to add a thin adapter that lets Argo CD or Flux manage agent definitions as CRDs. Gardener shows the cost:
a second source of truth that must be kept in sync and a controller that needs its own conflict rules. Until a customer asks, the CLI's file-based
`apply` covers the same workflow.

## Where Gardener still teaches something

1. **Error codes whose names say whether to retry.** Gardener's `lastErrors` carry codes such as `ERR_RETRYABLE_INFRA_DEPENDENCIES` and
   `ERR_INFRA_QUOTA_EXCEEDED` (`pkg/apis/core/v1beta1/types_common.go`). Robotelos's deployment status has a `Degraded` phase with a free-text
   `message`, and `Deployment.status` is a plain string (`applying`, `completed`, `failed`, `cancelled`). A client cannot tell what to do about a
   failure. The protocol already has a retryable notion (`protocol/wire.go`); the platform API should use the same catalogue.
2. **Where retrying ends.** Gardener separates `Error` (will be retried) from `Failed` (will not) and records `retryCycleStartTime`, so retries stop
   after a window. Robotelos has `Degraded` and `failed` but no stated bound between them.
3. **Validation at admission.** Gardener's provider config is opaque and checked only when the extension reconciles, and its docs say so
   (`docs/concepts/apiserver.md`). Robotelos compiles a release at publish, which is the right place; capability bindings and policies should be
   checked there too, by JSON Schema (PRD 5.3).
4. **Placement as its own subresource.** `shoots/binding` holds the shoot-to-seed assignment; the scheduler writes it and a tenant needs separate
   RBAC to change it (`docs/concepts/scheduler.md`). Robotelos's "placement of a deployment on a pool" is open; keep it out of the spec a tenant
   writes.
5. **Backends registered as data.** An `Extension` declares the kinds and types it serves, and `spec.class` separates instances
   (`docs/extensions/registration.md`). The choice between Kubernetes pools and Substrate pools can be a registered backend kind per fleet, not a
   code path.
6. **Short-lived credentials by subresource.** `shoots/adminkubeconfig` issues a certificate whose lifetime is capped and renewed by calling again.
   A fleet's enrollment credential (bearer plus bound certificate today) could follow the same renewal rule.
7. **Internal secrets as a separate resource type** with its own access rule (`InternalSecret`). Relevant to tenant credentials (ADR 0005, 0016).
8. **Output is part of the API.** Gardener defines its `kubectl get` columns in code (`tableconvertor.go`). The `robotelos` CLI should specify and test
   its list columns the same way.

## What not to copy

- **An aggregated API server, and etcd for everything.** See above; the journal, receipts and effects are high-volume and live in PostgreSQL.
- **Annotations as commands.** `gardener.cloud/operation` (`reconcile`, `rotate-ca-start`, `retry`, ...) has no idempotency key, payload digest or
  receipt. Robotelos's command receipts and `expected_generation` are stronger.
- **Generated code for every API version.** Start with one version of the platform API; add conversion when a second exists.
- **A workload per tenant object.** Gardener runs a control plane per shoot; Robotelos ADR 0014 runs shared pools.

## Three tiers

**Tier 1: now, small, inside what is already built**

1. Add a **stable error-code catalogue with retryability**, shared by the protocol and the platform API, and use it for `Degraded` and `failed`
   deployments. Targets: `api/proto/robotelos/controlplane/v1/platform.proto`, `protocol` errors, the conformance suite.
2. Turn the **status strings into closed sets** (proto enums or documented values) for `Deployment.status`, `kind`, `desired_state` and `phase`, and
   state in one place where a `Degraded` deployment becomes `failed`. Target: `deploy/status.go` and a table in the hybrid control plane PRD.
3. **Specify and test the CLI's list output**, as Gardener does for `kubectl get`.

**Tier 2: with the next control-plane slices**

4. **Validate capability bindings and policies at publish** with JSON Schema.
5. **Decide placement** as a platform-written intent with its own permission, separate from the tenant's spec (PRD open item, Gardener's binding).
6. **Register pool backends as data** when the Kubernetes versus Substrate decision (B3) is taken.
7. **Short-lived, renewable fleet credentials**, after the mutual TLS already built.
8. A separate type and access rule for **tenant credentials**, aligned with ADR 0016.

**Tier 3: decisions to record**

9. One ADR statement that **the control plane does not run inside Kubernetes; Kubernetes is one fleet backend**, and that the operator and fleet agent
   are non-server agents. The PRD marks this as open against ADR 0011 ("exactly two servers").
10. **No aggregated API server.** Record the reasons above so it is not reopened by default.
11. **GitOps adapter for logical agents:** record "not now, on request", with the cost from Gardener.

## What was not verified

Whether the platform API's errors already map to a retryable code (`runtime/internal/controlplane/core/core.go` mentions retryability; the mapping
was not read). How the reconciler decides `failed` from `Degraded`. Anything about Gardener's runtime behaviour.
