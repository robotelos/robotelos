# Monorepo migration handover

> Status: IMPLEMENTED | 2026-11-30 | Handover for the migration on `research/cli-deployment`.

## Start here

The migration commit is `4b07e82e`, based on main at `1c309bce`. The dedicated
worktree is `.worktrees/cli-deployment`. Inspect the working tree with
`git status` before editing. The migration commit excludes local changes in
`ui/next-env.d.ts` and `runtime/internal/controlplane/e2e/api_load_test.go`.
Main subsequently gained the same engine integration `TestMain` fixture in
`dea6fbb4`.

Read [the migration record](monorepo-migration.md),
[ADR 0033](../adr/0033-monorepo-application-boundaries.md), and
[ADR 0034](../adr/0034-fleet-agent-and-operator-ownership.md) before changing
package ownership or deployment wiring.

Main at `828f8719` is merged into the migration. Its additions live at the
migration's paths: the diagnostics listeners in `runtime/app/controlplane` (through
`runtime/internal/controlplane/server`) and `operator/app/fleetagent`, and the
persona matrix and `--user-temperature` on the Cobra commands of
`runtime/app/cli`. The verification below predates that merge.

## Implementation map

- `cmd/` holds the six release entry points. Application wiring lives in
  `runtime/app/` and `operator/app/`. `make binaries` and `make images` build
  the release artifacts.
- The CLI uses Cobra defaults. `runtime/internal/cliconfig` loads CLI contexts.
  `internal/serviceconfig` loads optional service YAML with environment overrides.
- Shared management clients and patch helpers live in `client/`. The MCP
  executable uses the public Control API and stateless OIDC verification.
- `.golangci.yml` defines the Depguard rules. `internal/architecture` checks
  transitive dependencies. CLI dev/database commands and the Data Plane's
  designated dispatch and signing adapters have explicit import exceptions.
- The Fleet Agent synchronizes releases and optionally projects Kubernetes pool
  intent. The Operator reconciles the resulting workloads.
- The Gateway chart supports managed development settings and externally
  provisioned settings. The Engine has a separate workload. The control chart
  accepts standalone Control Plane and MCP images. The
  [Helm guide](../../deploy/helm/README.md) describes the values.

## Verification and remaining work

Windows build, tests, vet and lint passed. All six binaries and containers built.
The CLI smoke tests, Depguard negative probes, Helm schema checks, Operator
envtest, Web UI production build, Windows desktop console build, Hugo build,
and native voice gateway image build passed.

A clean repository-wide `make check` is outstanding. The full Windows run hit
Docker Desktop PostgreSQL timeouts. The RAM-backed PostgreSQL retry passed
the CLI, Control Plane end-to-end, and durable scenario suites, but a promotion
test reported PostgreSQL SQLSTATE `XX000` (a missing relation OID). The combined
run also showed LiveKit fixture failures. The final fixture assigns each test
container its own media ports and retries bind errors. The agent and data-lane
packages compiled afterward, but the live tests skipped because Docker's engine
socket was unavailable. Confirm those tests execute when rerunning.

- Run `make check` on a host with Docker, then inspect any remaining coverage
  failures. When running Go from this nested worktree on Windows, set
  `$env:GOWORK = 'off'` to prevent Go from picking up the parent checkout's
  workspace.
- To isolate the live tests, run
  `go test -tags integration -count=1 -v ./voice/agent ./voice/datalane`.
  Check the verbose output for skipped LiveKit tests.
- The promotion test can be isolated with
  `go test -tags integration -count=1 -run TestOnlyTheStatesOfAPromotionThatAreWrittenAreAllowedAndTheFleetClassAgreesWithTheDatabase ./runtime/internal/controlplane/deploy`.
  Use a disposable PostgreSQL server if supplying `ROBOTELOS_TEST_DATABASE_URL`.
- REUSE reported four pre-existing metadata issues in the pre-commit hook,
  two Helm helper templates, and `operator/.gitignore`. The Hugo module files
  have explicit REUSE metadata.
