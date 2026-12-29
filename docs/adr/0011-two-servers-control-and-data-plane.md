# ADR 0011: Two servers, the control plane and the data plane

- **Status:** Accepted (decided with the product owner on 2026-11-16)
- **Implemented:** yes (2026-11-25). `runtime/controlplane/cmd/controlplane` and `runtime/dataplane/cmd/dataplane` with roles. The default role of decision 2 is `dispatch` (`runtime/dataplane/roles.go`), the renamed earlier worker; the role `engine` is the engine of ADR 0002.
- **Date:** 2026-11-16
- **Scope:** Which server processes Robotelos ships and how they are named. Not the product model of
  control plane and data plane (PRD section 5), and not the trust split of the Broker (ADR 0002).
- **Evidence:** `docs/architecture/deployment-units.md` (the proposal of 2026-11-12), `runtime/cmd/*`,
  `deploy/gateway/Dockerfile` (removed in issue 306, see ADR 0037 decision 16), `.github/workflows/ci.yml`, `protocol/cmd/robotelos-protocol-server`, and the
  rule in `internal/architecture` that `protocol` must not import `runtime`.

## In short

**Problem.** Five server-like programs existed, with overlapping roles and unclear deployment units.

**Options.**

- Four deployment units from an earlier proposal
- Two servers: a control plane and a data plane

**Decision.** There are two servers. The control plane holds definitions, versions, deployments, policy, admission and identity. The data plane advances work and serves connections, hosting the conversation gateway and the engine. One data plane binary runs several roles.

## Context

Five server-like programs exist today: `runtime/controlplane/cmd/controlplane` (the command and query API for
executions), `runtime/dataplane/cmd/dataplane` (the dispatch outbox worker for the Substrate host),
`runtime/cmd/gateway` (the conversation protocol over WebSocket, gRPC and SSE on PostgreSQL),
`protocol/cmd/robotelos-protocol-server` (the same protocol libraries on an in-memory store with a mock
agent, for development; removed 2026-11-17), and the jobs `migrate` and `retention`.

The deployment-units proposal named four units (`control`, `gateway`, `engine`, `harness`), with the
gateway separate because it scales with open connections and the engine with active executions. That
is one more server than the product vocabulary has: the PRD speaks of a control plane and a data
plane, and operators are asked to run two things, not four. The development server duplicates the
gateway's composition without a database and is not a deployment unit, yet the quick start points at
it.

## Decision

1. **Two servers.** The **control plane** server holds definitions, versions, deployments, policy,
   admission, identity and principals. The **data plane** server advances work and serves the
   connections: it hosts the conversation gateway and the engine.
2. **One data plane binary with roles.** `runtime/dataplane/cmd/dataplane` runs the roles named in
   `ROBOTELOS_DATAPLANE_ROLES` (`gateway`, `engine`, comma separated). A deployment that must scale
   on open connections runs the same image with `gateway`, one that must scale on executions with
   `engine`; one process may run both. The default is the earlier outbox
   worker, which keeps the behaviour from before roles existed: the role `dispatch`. This text first
   named it `engine`, its name before the engine of ADR 0002 (corrected 2026-11-26 against
   `runtime/dataplane/roles.go`).
   Roles talk to each other through the database and versioned contracts, never through in-process
   shortcuts, so that a split stays possible (the rule of the proposal, kept).
3. **`runtime/cmd/gateway` goes away** once the data plane runs the gateway role with the same
   configuration (`ROBOTELOS_GATEWAY_*` keeps its names for now) and the image and manifests run it.
4. **The development server goes away.** Done 2026-11-17: `robotelos dev up` (PostgreSQL in Docker, migrations, the gateway
   with the mock agent) is the local environment, and the quick start, the examples and `robotelos-chat` use it, so the data
   plane needs no development mode. `protocol/cmd/robotelos-protocol-server` was removed. What is lost is a start without
   Docker; `apps/console` keeps an embedded server for that.
5. **Not servers:** `harness` stays a separate binary and image because it runs elsewhere under a
   different trust level; `migrate` and `retention` are jobs; `robotelos` is the operator's CLI.
   Added 2026-11-27: the management MCP server (`runtime/cmd/mcp`) is also not one of the two servers. It is an
   adapter in front of the Control API with its own trust level: third-party clients such as Claude connect to it.
   It runs as its own pod, holds no database credential and no key of the platform, only its certificate and the CA
   of the Control API, and forwards the caller's token, so the control plane still decides what a caller may do.

## The control plane server

Decided with the product owner on 2026-11-16 and built on 2026-11-16, after
the earlier version migration branch was merged.

That branch added a command called `webapi`: an `net/http` server with grpc-gateway v2 that serves the
**Control API** (`api/proto/robotelos/controlplane/v1/accounts.proto`, REST under `/api/v1/`), the OIDC
browser login with session cookies, and `IssueConversationToken`, which signs the JWT that the
conversation gateway accepts. It ran as its own database role (`robotelos_web`). It did not touch the older
`runtime/controlplane/cmd/controlplane`, the gRPC command and query API for executions (`runtimev1`).

That command is gone. `runtime/controlplane/cmd/controlplane` is the one control plane program and runs roles, as the
data plane program does (the shared code is `runtime/internal/platform/roles`; the server is
`runtime/controlplane/internal/server`):

| Role | Serves | Configuration | Database role |
|---|---|---|---|
| `accounts` | the Control API under `/api/v1/`, the OIDC browser login with session cookies, conversation tokens, removal of expired sessions | `ROBOTELOS_WEB_*` | `robotelos_web`, through `ROBOTELOS_WEB_DATABASE_URL` |
| `executions` | the Runtime gRPC command and query API, and the liveness endpoint (liveness only without a database) | `ROBOTELOS_DATABASE_URL`, `ROBOTELOS_HTTP_ADDR`, `ROBOTELOS_RUNTIME_GRPC_ADDR`, `ROBOTELOS_SUBSTRATE_*` | the role in `ROBOTELOS_DATABASE_URL` |

- The roles are listed in `ROBOTELOS_CONTROLPLANE_ROLES`, comma separated. An unknown, empty or repeated
  entry is a configuration error (exit status 2), as in the data plane.
- **The default is `executions`**, which is what the program did before roles existed, so
  `deploy/runtime` does not change. `accounts` has required settings (OIDC, database), so it is asked
  for by name.
- **No variable is renamed.** `ROBOTELOS_WEB_*` stays for `accounts`. Renaming is a separate, breaking
  change and is not decided here.
- **Each role keeps its own database role and its own pool.** Only the program is shared. Two roles in
  one process must listen on different HTTP addresses (`ROBOTELOS_WEB_HTTP_ADDR`, default `:8090`, and
  `ROBOTELOS_HTTP_ADDR`, default `:8080`); the same address is a configuration error.
- As in the data plane, all configuration is checked before the first role starts, and a role that
  fails or ends early stops the others.

The image `deploy/gateway` runs `/dataplane` with `ROBOTELOS_DATAPLANE_ROLES=gateway`, and
The `ui/README.md` setup needs the Control API with `ROBOTELOS_CONTROLPLANE_ROLES=accounts`.

## Consequences

- Two things to run and name in documentation, images and alerts. The proposal's reasons to split
  (scaling, trust, failure, release cadence) are still the test for splitting a role out later.
- `deploy/gateway` becomes a data plane deployment with `ROBOTELOS_DATAPLANE_ROLES=gateway`; the site
  documentation and the CI line that tests the gateway package follow.
- The gateway and the engine share one binary and one release, so a change to either releases both.
  That is the price of two servers and is accepted.
- The environment variables keep their `ROBOTELOS_GATEWAY_*` and `ROBOTELOS_SUBSTRATE_*` names in this
  step; renaming them is a separate, breaking change and is not decided here.

## Not decided

- Whether the Broker becomes a third unit for trust reasons (open in the proposal, unchanged).
- Whether the management API and the identity issuer stay in one control plane process. Both are
  roles of one program now, so a split stays a deployment choice (`ROBOTELOS_CONTROLPLANE_ROLES`).
- The prefix of the environment variables (`ROBOTELOS_WEB_*`, `ROBOTELOS_GATEWAY_*`): a separate, breaking
  change.
