---
name: robotelos-product
description: "What Robotelos is and which principles decide where work belongs in robotelos — the Goal, Task, AgentExecution, Effect and Conversation identities, the tenant (account) isolation rule, and the adapter boundaries. Use when orienting on the product, deciding where a capability belongs, or weighing a request against the platform."
---

# Robotelos — the product (robotelos)

The source of truth is `docs/PRD.md`. This skill summarises it for orientation. If the two disagree,
the PRD and the accepted ADRs win.

## Identities that stay separate

A Goal, Task, AgentExecution, AgentOperation, external Effect, Conversation and customer-visible
TaskResult are distinct identities with their own lifecycles (PRD section 3, principle 1). Commands
express intent, committed events record facts, projections serve reads. Projections never become
command authority.

## The rules that decide most questions

- **Accepted work survives clients and processes.** Losing a connection does not cancel work; a Go
  process restart does not erase accepted work.
- **Definitions are immutable.** An execution pins its definition, policy, environment and engine
  revision.
- **The model proposes; deterministic code decides.** The model cannot grant capabilities or supply
  executable topology.
- **Every consequential external write has a stable idempotency identity and a reconciliation
  path.** An ambiguous outcome stays `UNKNOWN`. It is never retried as a fresh create or reported as
  a definite failure.
- **Tenant ownership is explicit.** Every tenant-owned row carries its account (`tenant_id` in the
  current schema) and a foreign key that cannot cross tenants. Identity comes from the authenticated
  server context, never from an untrusted request field alone.
- **A technically available tool is not permission to use it.** Authority, capability, availability,
  approval and placement are separate.
- **Adapters do not redefine domain state.** Protocols, UIs, Kubernetes resources and Substrate actors
  are adapters or infrastructure.

## Where capabilities live

| Concern | Home |
|---|---|
| Control plane (API, reconcile, release) | `cmd/robotelos-control-plane`, `runtime/` |
| Data plane (worker, harness, scheduler) | `cmd/robotelos-data-plane`, `harness/` |
| Client protocol and SDKs | `protocol/`, `agent-sdk/`, `api/` |
| Schema, RLS, migrations | `db/migrations/` and `db/tests/` (engine), `db/control/migrations/` and `db/control/tests/`, `db/data/migrations/` and `db/tests/data/` |
| Operator console | `apps/console/` (separate module) |
| Architecture decisions | `docs/adr/` |

## Scope

Build the smallest demonstrable vertical slice. Do not start planning, Goal Manager, Behaviour Tree
or multi-agent features unless the task asks for them (`AGENTS.md`).
