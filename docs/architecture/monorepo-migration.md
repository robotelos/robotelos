# Monorepo migration

> Status: IMPLEMENTED IN SLICES | Updated on 2026-11-30 to main at 1c309bce.

The decisions are in [ADR 0033](../adr/0033-monorepo-application-boundaries.md) and
[ADR 0034](../adr/0034-fleet-agent-and-operator-ownership.md).

Depguard runs as part of `make lint`. Its first rules reject direct imports
from the control plane into execution or gateway code, direct server or database
dependencies in management clients, and Kubernetes clients outside the
operator subtree. Run it on its own with
`golangci-lint run --enable-only depguard ./...`.
Nested `internal/` packages enforce ownership during builds. The architecture
tests cover transitive dependency rules separately.

## Baseline at a62034d5

The six application entry points are under `runtime/cmd` and `operator/cmd`.
The workspace enables the root, operator, console, and voice modules. The docs
site has its own Hugo module. The CLI embeds the local runtime and database
administration. The MCP binary links PostgreSQL through server helpers despite
using the Control API at runtime. Data plane code imports control plane helpers
for selectors, delegation, and dispatch. The REST route count test reports
129 routes with a baseline expectation of 127.

## Milestones

| Slice | Acceptance |
|---|---|
| Build entry points | Six named binaries and image targets. Current scripts and images keep working during the transition. |
| Consolidate modules | Operator first, then voice and console. Stage Hugo separately. Verify one committed Go module and standalone readonly builds. |
| Isolate client code | CLI management and MCP depend on the public Control API. Test the forbidden direct and transitive imports. |
| Complete deployment wiring | Validate configuration before roles start. Render current Helm defaults, the opt-in Gateway and Engine Deployments, and the standalone Control Plane and MCP image overrides. |
| Verify behavior | Run release builds, `make check`, local PostgreSQL and Kubernetes integration, UI, voice, console, and site checks. Compare delivery benchmarks for any hot-path change. |

## Boundaries enforced in this migration

Keep application assembly in `cmd/`, public contracts in `api/` and consumers
in `client/`. The engine, gateway, and management server remain under
`runtime/internal/`. The Kubernetes controller remains under `operator/internal/`.
Production imports have Depguard rules and release builds have transitive tests.
The CLI's local dev and database commands are the explicit exceptions to the
management client rule. The Data Plane still uses the shared legacy dispatch
outbox and delegated signing. Their three current package imports are
allowlisted while the seam is reviewed against existing durable transactions.

The Web UI remains in `ui/` with its own build. Move a component into a new
top-level directory when it can gain a stronger nested `internal/` boundary.
Keep test code near the package it verifies and retain the two published SDK
paths so callers can continue to use the current contracts. Move packages when the move improves visibility or deployment.

Koanf supplies an explicit file layer for service configuration. Each
application controls defaults, precedence and typed validation. Viper also
supports files, environment and flag bindings. Robotelos's CLI uses Cobra
for flags, so shared service configuration has no need for flag binding.
[Koanf providers](https://github.com/knadh/koanf) · [Viper configuration](https://github.com/spf13/viper)

Keep the generated grpc-gateway mux and the existing `net/http` server.
Echo or Gin can wrap an HTTP handler when an application needs their middleware
or additional routes. The generated adapter already defines the Control API's
HTTP paths, metadata and error handling. A framework would add a router
without replacing that contract. [gRPC-Gateway](https://grpc-ecosystem.github.io/grpc-gateway/)

## Migration state

The six release commands build from `cmd/` with the root module. Compatibility
entry points still assemble the same applications for existing deployment
scripts. The command syntax follows Cobra. The CLI and MCP adapter share the
scoped Control API client. The MCP executable has no PostgreSQL dependency.

The Data Plane's shared selector lives outside the Control Plane tree. The
existing dispatch outbox and delegated signing stay on their current paths
with exact Depguard exceptions. The engine owns the ledger and preserves the
pinned release for every active run. The Fleet Agent and Operator build separately and
their ownership is checked by inspecting each binary's dependency graph.

When this worktree sits inside a checkout that still has a parent `go.work`,
set `GOWORK=off` before running Go commands in the worktree. An independent
checkout of the single-module branch requires no workspace setting.

## Configuration and deployment

The application's environment is the deployment contract. Nonempty environment values
override the optional flat YAML file. File keys use the same names as environment
variables. The file is read once at startup and validated before listeners and workers
start. Keep credentials in mounted files where a setting offers a `*_FILE` form.
Role selectors are environment settings so each deployment declares which process it runs.

| Process | Configuration |
|---|---|
| CLI | Koanf loads the context file at `ROBOTELOS_CONFIG` or `~/.robotelos/config`. `--context` takes precedence over `ROBOTELOS_CONTEXT` and the saved current context. |
| Control Plane | `ROBOTELOS_CONTROLPLANE_ROLES`, with optional `ROBOTELOS_CONTROLPLANE_CONFIG_FILE` for settings of the selected roles |
| Data Plane gateway | `ROBOTELOS_DATAPLANE_ROLES=gateway`, `ROBOTELOS_GATEWAY_*`, optional `ROBOTELOS_GATEWAY_CONFIG_FILE` |
| Data Plane engine | `ROBOTELOS_DATAPLANE_ROLES=engine`, `ROBOTELOS_ENGINE_*`, optional `ROBOTELOS_ENGINE_CONFIG_FILE` |
| Data Plane dispatch | `ROBOTELOS_DATAPLANE_ROLES=dispatch`, `ROBOTELOS_DATABASE_URL`, `ROBOTELOS_HTTP_ADDR`, and `ROBOTELOS_SUBSTRATE_*` |
| Fleet Agent | `ROBOTELOS_FLEET_*`, optional `ROBOTELOS_FLEET_CONFIG_FILE`. Set `ROBOTELOS_FLEET_PROJECT_POOLS=false` to run without Kubernetes. |
| MCP | `ROBOTELOS_MCP_*`, optional `ROBOTELOS_MCP_CONFIG_FILE`. Connects to the public Control API over gRPC. |
| Operator | Its own Kubernetes manager and namespace settings. |

The data chart runs an independent Gateway or Engine with `gateway.enabled`
or `engine.enabled`. The Engine and the Gateway's optional external mode take
settings from `envFrom` and can mount volumes for configuration and credentials.
The Gateway chart admits UI pods from the configured namespace to its HTTP port.
The control chart's MCP
Deployment runs the standalone `robotelos-mcp-server` image
(`image.mcpServer` in the chart values). Its TLS, Service, and enablement settings are documented in the
[Helm guide](../../deploy/helm/README.md).

## Verification

- `make binaries` built all six named release executables. Each application
  image built from `deploy/app/Dockerfile`. Local CLI smoke tests exercised
  configuration persistence, context precedence, error handling and completion.
- `golangci-lint run --enable-only depguard ./...` passed. Deliberate imports
  from the gateway into Control Plane accounts and from MCP into the engine
  triggered their respective rules in a temporary module.
- `scripts/helm-check.sh` passed with Helm and kubeconform. The checks include the
  HTTP-only gateway, the separate engine workload and standalone image overrides.
- `go test -tags envtest -count=1 ./operator/envtest` passed against a local
  Kubernetes API server and etcd. This validates the projector and operator
  ownership split at the API level.
- The Web UI production build, console frontend and Windows desktop build,
  Hugo production build, and native voice gateway image built successfully.

The Windows build, unit-test, vet and lint sweep passed. The full coverage
run on this host encountered Docker Desktop database timeouts and separate
failures in the shared-database and LiveKit runs. The CLI integration suite,
Control Plane end-to-end suite and durable scenario suite passed in the
RAM-backed PostgreSQL run. The remaining live reruns require a healthy
Docker engine.

## Reference projects

- Kubernetes puts executable composition in [`cmd/`](https://github.com/kubernetes/kubernetes/tree/master/cmd).
  [kubectl's root](https://github.com/kubernetes/kubectl/blob/master/pkg/cmd/cmd.go)
  uses Cobra and passes Kubernetes client options through `ConfigFlags`.
- Argo CD composes several entry points under [`cmd/`](https://github.com/argoproj/argo-cd/tree/master/cmd).
  Its [CLI root](https://github.com/argoproj/argo-cd/blob/master/cmd/argocd/commands/root.go)
  uses Cobra and its own client configuration. Robotelos uses Koanf for the separate
  need to overlay service YAML with environment settings.
- [Argo CD Agent](https://github.com/argoproj-labs/argocd-agent) separates synchronization
  between principal and managed clusters. Robotelos keeps workload reconciliation
  in the local operator and gives the Fleet Agent authority over fleet intent projection.
- [Grafana](https://github.com/grafana/grafana) maintains independent Go and frontend
  build tooling in one repository. Robotelos retains its Next.js build in `ui/`.
- [Temporal](https://github.com/temporalio/temporal/tree/main/cmd) gives server and
  operational binaries separate entry points. Robotelos's engine role continues to own
  durable progression and the operation ledger.
- [Kagent](https://github.com/kagent-dev/kagent) separates controller, runtime,
  and UI components by deployment concern. Robotelos keeps Kubernetes-specific
  ownership in its operator and projection adapter.
