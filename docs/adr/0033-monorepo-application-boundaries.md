# ADR 0033: Monorepo application and module boundaries

- **Status:** Accepted
- **Implemented:** See [the migration plan](../architecture/monorepo-migration.md).

## In short

**Problem.** Entry points were spread across folders, and the internal package boundary didn't separate servers from clients, so applications could import each other.

**Options.**

- Several Go modules
- One module with entry points under `cmd/` and checked boundaries

**Decision.** One Go module, with every product binary under `cmd/`. Control plane, data plane, fleet agent, operator, MCP server and CLI stay independently buildable, and the web UI and site keep their own builds.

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

The CLI, MCP server, and UI use the Control API for management. The release CLI
(`cmd/robotelos`, no build tags) links no server code. `robotelos dev up`
supervises the released server binaries (decided 2026-12-27, not built: `dev up` is to run published images pinned by digest and keeps the binaries as an option, see the amendment of 2026-12-27 in [ADR 0037](0037-release-versioning-and-publishing.md); the CLI still links no server code), and database administration lives in
`robotelos-migrate` and `robotelos-control-plane rotate-epoch --yes`. The one
exception is the `test` command's engine link (evalkit e2e and e2ecli to
`runtime/dataplane/models` to the engine), kept for `v0.1.0` by decision and
listed in `internal/architecture/cli_server_link_test.go`; it leaves later in
its own released binary. Cross-component checks use direct import rules and
transitive binary dependency checks. Kubernetes client libraries are confined to
the operator and fleet projection adapters. The label selector implementation
may use Kubernetes label syntax without connecting to a cluster.

Move packages when the move enforces a boundary or improves the build.
Keep durable execution and data ownership under their existing contracts.
