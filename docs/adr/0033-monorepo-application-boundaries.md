# ADR 0033: Monorepo application and module boundaries

- **Status:** Accepted
- **Implemented:** See [the migration plan](../architecture/monorepo-migration.md).

## Context

The application entry points are spread across `runtime/cmd` and `operator/cmd`.
The `runtime/internal` boundary is too broad to distinguish server implementations
from clients. Go workspace modules isolate some toolchains but do not enforce
dependencies between applications that import each other’s public packages.

## Decision

Use one checked-in Go module. Organize product entry points under `cmd/` and
keep the Control Plane, Data Plane, Fleet Agent, Operator, MCP server, and CLI
independently buildable. The Next.js app keeps its own build under `ui/`.
The Hugo site stages its pinned theme dependencies in the site build directory.

Keep component implementation in a nested `internal/` package where other
applications must not import it. Public wire contracts, clients, and SDKs may
depend on client-side libraries and versioned contracts. They may not depend on
server persistence or controllers. A narrow shared package requires named
consumers and a defined owner. Existing public import paths remain supported
through the migration.

The CLI, MCP server, and UI use the Control API for management. The same CLI
binary also composes explicitly isolated adapters for local development and
database administration. Cross-component checks use direct import rules and
transitive binary dependency checks. Kubernetes client libraries are confined to
the operator and fleet projection adapters. The label selector implementation
may use Kubernetes label syntax without connecting to a cluster.

Move packages when the move enforces a boundary or improves the build.
Keep durable execution and data ownership under their existing contracts.
