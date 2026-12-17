# Local Go and Substrate development

## Toolchain with mise

[`mise.toml`](../mise.toml) at the repository root is the one definition of the development tools; [`mise.lock`](../mise.lock) records the exact versions, download URLs and checksums for Linux (x64, arm64), macOS (Intel, Apple Silicon) and Windows (x64). CI installs its protobuf tools from the same lockfile. The language dependencies stay where they are: `go.mod` and `go.sum`, `pnpm-lock.yaml` and `package-lock.json`.

| Tool | Pinned in mise.toml | Used by |
|---|---|---|
| Go, `GOTOOLCHAIN=local` | `go.mod` toolchain | every Go target |
| golangci-lint, govulncheck | CI versions | `make lint`, `make check` |
| Buf, protoc-gen-go, protoc-gen-go-grpc, grpc-gateway plugins | versions recorded in the generated code | `make generate`, `make generate-check` |
| Node 22, pnpm 10 | `engines` and `packageManager` of the package.json files | `ui/`, `sdk/control-api-ts/`, `api/openapi/`, `site/` |
| Hugo | `site/hugo.yaml` | `make docs`, `make docs-serve` |
| kind, kubectl 1.37, Helm 4 | Substrate's kind pin; kubectl and Helm pinned only here | `scripts/k8s-*.sh`, `make test-k8s-*` |

Not managed by mise: GNU Make (use your system's, WSL2 or Git Bash on Windows, or `scripts/check.ps1`), a container engine (Docker Desktop, Docker Engine or Podman) for the Compose stack, Testcontainers and kind, PowerShell 7 for the `.ps1` scripts, the native libraries of the voice build (`libopus`, `libopusfile`, `libsoxr`), GoReleaser (the Makefile falls back to `go run`), and Dart Sass for the website (`make docs-deps` installs it; the musl build that mise's registry offers does not start on glibc Linux).

### Install and activate

1. Install mise: Linux and macOS `curl -fsSL https://mise.run | sh` (or `brew install mise`); Windows `winget install jdx.mise` (or the PowerShell installer on the [mise install page](https://mise.jdx.dev/installing-mise.html)). Windows runs mise natively; WSL2 works as plain Linux.
2. In the clone: `mise trust`, then `mise install`. Neither changes a tracked file or starts a service.
3. Either [activate mise in your shell](https://mise.jdx.dev/getting-started.html) (`eval "$(mise activate bash)"` in `~/.bashrc`, `eval "$(mise activate zsh)"` in `~/.zshrc`, or `(&mise activate pwsh) | Out-String | Invoke-Expression` in the PowerShell `$PROFILE`), or put mise's shims directory on `PATH` (the way to go for IDEs and cmd.exe), or prefix commands with `mise exec --`.

Check with `mise exec -- go version`: it prints the toolchain of `go.mod`.

### Everyday commands

```sh
mise exec -- make check           # the full gate
mise exec -- go test ./...        # or: mise run test
mise exec -- make generate        # or: mise run generate
mise exec -- make test-integration
mise exec -- make docs-serve      # website on http://localhost:1313/
mise tasks                        # the tasks of mise.toml
```

The local services (PostgreSQL, Keycloak, Grafana LGTM) stay in Docker Compose (`deploy/dev/docker-compose.yaml`), and the integration tests keep starting their own PostgreSQL with Testcontainers. mise does not start, stop or replace any of them.

### IDEs

VS Code with the Go extension, GoLand and others find the tools when they are started from an activated shell, or when mise's shims directory is on `PATH`. The [mise IDE guide](https://mise.jdx.dev/ide-integration.html) lists the per-editor settings. The Go extension installs its own `gopls` and `dlv`; mise does not pin them.

### Change or upgrade a tool

Edit the version in `mise.toml`, run `mise lock` (refreshes every platform in `mise.lock`), then `mise install`, and commit both files. `mise outdated` lists newer versions. Keep the sources named in the header of `mise.toml` in step; the generator versions must match the ones recorded in the generated code, or `make generate-check` fails.

### Troubleshooting

- `go: toolchain ... required` or `go.mod requires go >= ...`: `go.mod` asks for a newer toolchain than `mise.toml`. Raise `go` in `mise.toml` and relock; `GOTOOLCHAIN=local` stops Go from downloading a different one behind your back.
- `mise.toml is not trusted`: run `mise trust` in the repository root.
- A tool resolves to a different version than CI: run `mise install` again after a pull; `mise ls --current` shows what is active.
- GitHub rate limits while installing: set `GITHUB_TOKEN` (a token without scopes is enough) in your shell, never in a tracked file.

### Restricted environments

Where mise cannot be installed or cannot download (locked-down machines, some agent sandboxes), install the versions listed in `mise.toml` by other means and run the same `make` targets; `go install <module>@<version>` works for every `go:` entry. CI remains the gate.

## Go-only development on Windows (no WSL)

Install the toolchain with mise as above (natively on Windows), then from the repository root in PowerShell:

```powershell
./scripts/check.ps1
go build -o robotelos-controlplane.exe ./cmd/robotelos-control-plane
```

Substrate tests skip themselves without `ROBOTELOS_SUBSTRATE_ADDRESS`. For the cluster part, Docker Desktop and `kind` work on Windows directly.

### Run the live lifecycle test from Windows against the existing WSL cluster

The Robotelos Substrate kind cluster can stay in WSL while Go and the test run
natively on Windows. In two WSL terminals, forward the control API and router:

```bash
kubectl -n ate-system port-forward svc/api 18443:443
kubectl -n ate-system port-forward svc/atenet-router 18444:443
```

Then run this from PowerShell at the repository root:

```powershell
.\scripts\test-substrate.ps1
```

The script reads the serving CA and mints a ten-minute token for the local
development `ate-client` identity through WSL. It stores both in uniquely named
Windows Temp files, runs the test uncached, then removes the files and restores
the prior environment. It never prints credentials or writes them into the
repository.

The test creates, resumes, inspects, suspends, and deletes one temporary
Substrate actor. Stop both WSL port-forward commands with Ctrl+C afterward.

## Integration tests with a real PostgreSQL

The PostgreSQL tests (`-tags=integration`) use **Testcontainers**: they start a throwaway `postgres:19.0-alpine` container, so a container engine must be running.

```sh
make test-integration
```

- **Docker** (Docker Desktop on Windows or macOS, or Docker Engine) works as is.
- **Podman**: Testcontainers talks to the Docker API, which Podman offers through a compatible socket. Start it (`podman machine` on Windows and macOS, or `systemctl --user start podman.socket` on Linux), point `DOCKER_HOST` at that socket, and, if the reaper container fails to start in rootless mode, set `TESTCONTAINERS_RYUK_DISABLED=true`. This is from the Testcontainers and Podman documentation as I know it; it has not been tried in this repository.
- **No container engine:** set `ROBOTELOS_TEST_DATABASE_URL` to any PostgreSQL you may write to, for example `postgres://user:pass@localhost:5432/db?sslmode=disable`. The conversation store tests create a private schema per test and drop it afterwards, and the older execution-store test uses unique ids, so neither touches other data in that database.

## Recreate old development databases (clean migration baseline, 2026-12-02)

The database migrations were rewritten once with the Robotelos names, and the run-time rename migrations were deleted (see `db/README.md`). An existing development database, Compose volume or kind cluster must be recreated. A database created before the migration comments were reworded is refused by the checksum; delete the `robotelos-pgdata` volume and start again. A database that carries an older journal table is not refused: the runner builds the new objects next to the old ones, so the result is wrong without an error. Use `docker compose down -v` for the Compose stack, or delete and recreate the kind cluster. Export any local data you want to keep first; nothing migrates it.

The Compose stack uses the `robotelos-pgdata` and `robotelos-keycloak` volumes. It does not attach volumes of earlier development setups automatically; those volumes remain on disk. The PostgreSQL 17 stack used the `robotelos-postgres` volume, which PostgreSQL 19 cannot open: the new stack starts with an empty database, and `docker volume rm <project>_robotelos-postgres` removes the old one.

### Released agents in the kind install

`scripts/k8s-install.sh up` with the engine (`engine=true`) installs the nonprod gateway with `gateway.releasedAgents.environment=dev`. The script adds the key `data-url` to the Secret `robotelos-conversation-db` (login `svc_gateway`, the same password as `app-url`, database `robotelos_data`); the chart sets `ROBOTELOS_GATEWAY_DATA_URL` from it and `ROBOTELOS_GATEWAY_ENVIRONMENT=dev`. Since robotelos/robotelos#677 every URL of that Secret names `robotelos_data`: the gateway, the engine and the fleet agent share one data database with the engine chain and the data chain, and the separate conversation database is gone (`deploy/helm/README.md`, "One data database"). The gateway pod migrates both chains and then waits in an init container for the column `serving_releases.allowed_subject` of the data chain. A cluster installed before that is recreated, not migrated. The local Compose stack and the judged stack are unchanged: they keep the engine chain with the control chain in one database and serve no released agents. Without the engine the gateway keeps the fixed agents only. Verify with `bash scripts/helm-check.sh`; the live install is not part of that check.

### pgTAP database unit tests

See also `db/README.md` for the migration rules and the roles.

SQL-level guarantees (keys, uniqueness, column types, indexes, storage options, and later row level security) are tested with **pgTAP** in `db/tests/*.test.sql`.
`make test-integration` runs them: the test builds a plain `postgres:19.0` image with the pgTAP package from `db/tests/Dockerfile.pgtap` (the first build takes about a
minute, Docker caches it afterwards), starts it with Testcontainers, applies every migration **twice** in a private schema (the DDL must be idempotent) and runs each file.
There is no `pg_prove`: the Go test reads the TAP lines itself and fails when a file has no plan, ran no tests, or ran fewer tests than it planned. To use your own database,
set `ROBOTELOS_TEST_PGTAP_DATABASE_URL` to one where `CREATE EXTENSION pgtap` works. Write a new test as `db/tests/<name>.test.sql` with `BEGIN; SELECT plan(n); ... SELECT * FROM finish(); ROLLBACK;`.

## Migrating from the Dev Container

The Dev Container (`.devcontainer/`) was removed: it provided Go, Buf, the Go protobuf generators, kubectl and kind, which `mise install` now provides at the same versions, and it reached the host Docker daemon (Docker-outside-of-Docker), which a host-installed toolchain does directly. Delete the old container and volumes in your editor, then follow [Toolchain with mise](#toolchain-with-mise). Substrate tests skip themselves when no Substrate address is configured, so `make check` works without a cluster.

## Substrate integration development

`kind` creates the local cluster through the host Docker daemon (Docker Desktop with WSL integration enabled, or Docker Engine). Check access with `docker info`, `kubectl version --client`, and `kind version`.

Open the repository from WSL (`~/projects/robotelos`), not from `C:\...`, so the Docker socket, Go module cache, and file watching behave as documented.

### 1. Create the cluster and install Substrate

Substrate's quickstart is the source of truth; this repository does not run it for you. From the cloned Substrate checkout (`~/projects/substrate`, pinned revision recorded below):

```bash
hack/create-kind-cluster.sh
export ATE_INSTALL_KIND=true
go run ./cmd/ate-setup deploy ate-system --credential-provider='{"name":"k8s.io"}' \
  --ingress-allowed-spiffe-ids=spiffe://cluster.local/ns/ate-system/sa/atenet-client
go run ./cmd/ate-setup deploy demo counter
```

`mise install` does not create or delete a cluster. Teardown is `./hack/delete-kind-cluster.sh` in the Substrate checkout.

### 2. Create the atespace and actor template

The adapter expects an atespace it may create actors in, and an immutable `ActorTemplate` in a template atespace. The Counter demo provides a template named `counter` in `ate-demo-counter`:

```bash
kubectl ate create atespace robotelos-dev
kubectl ate get actor-templates -a ate-demo-counter
```

The first command is needed once. Use the template name shown by the second command for `ROBOTELOS_SUBSTRATE_TEMPLATE_NAME`.

### 3. Reach ate-api-server

Port-forward the API service (requires the RBAC described in Substrate's authentication guide for your user):

```bash
kubectl -n ate-system port-forward svc/api 8443:443
```

Then extract the serving CA and a credential:

```bash
kubectl --context kind-kind get clustertrustbundles -l podcert.ate.dev/canarying=live -o json \
  | jq -r '.items[] | select(.spec.signerName == "servicedns.podcert.ate.dev/identity") | .spec.trustBundle' > .substrate/ca.crt
kubectl create token -n ate-users alice --audience api.ate-system.svc > .substrate/token
```

Create the ServiceAccount and access-policy grant for that principal first (see Substrate's `docs/guides/authentication.md` and `authorization.md`). Without a role, calls return `PermissionDenied`.

### 4. Run the control plane or tests against it

Environment variables read by `runtime/internal/platform/config`:

| Variable | Meaning |
|---|---|
| `ROBOTELOS_SUBSTRATE_ADDRESS` | `host:port` of ate-api-server, for example `127.0.0.1:8443`. Unset disables Substrate. |
| `ROBOTELOS_SUBSTRATE_SERVER_NAME` | Name on the serving certificate. Defaults to `api.ate-system.svc`. |
| `ROBOTELOS_SUBSTRATE_CA_FILE` | PEM CA that signs the serving certificate. Required when Substrate is enabled. |
| `ROBOTELOS_SUBSTRATE_TOKEN_FILE` | Bearer token file (ServiceAccount token). Re-read on every call. |
| `ROBOTELOS_SUBSTRATE_CLIENT_CREDENTIALS_FILE` | Alternative to the token: PEM key followed by certificate chain for mTLS. |
| `ROBOTELOS_SUBSTRATE_ATESPACE` | Atespace where Robotelos creates execution actors. Required when enabled. |
| `ROBOTELOS_SUBSTRATE_TEMPLATE_ATESPACE` | Atespace of the actor template. Required when enabled. |
| `ROBOTELOS_SUBSTRATE_TEMPLATE_NAME` | Actor template name, for example `counter`. Required when enabled. |
| `ROBOTELOS_SUBSTRATE_INGRESS_ADDRESS` | atenet gRPC ingress address used for Harness routing. Required when Substrate is enabled. |

Port-forwarding means the TLS server name is still `api.ate-system.svc`, so keep `ROBOTELOS_SUBSTRATE_SERVER_NAME` at its default.

```bash
export ROBOTELOS_SUBSTRATE_ADDRESS=127.0.0.1:8443
export ROBOTELOS_SUBSTRATE_INGRESS_ADDRESS=127.0.0.1:8444
export ROBOTELOS_SUBSTRATE_CA_FILE=$PWD/.substrate/ca.crt
export ROBOTELOS_SUBSTRATE_TOKEN_FILE=$PWD/.substrate/token
export ROBOTELOS_SUBSTRATE_ATESPACE=robotelos-dev
export ROBOTELOS_SUBSTRATE_TEMPLATE_ATESPACE=ate-demo-counter
export ROBOTELOS_SUBSTRATE_TEMPLATE_NAME=counter
go test ./runtime/dataplane/internal/execution/hosts/substrate -run TestSubstrateLifecycle -v
go run ./cmd/robotelos-control-plane
```

The integration test creates one actor named `robotelos-it-<hex>`, resumes and suspends it, and deletes it at cleanup. Unit tests (`make test`) use a fake control client and need no cluster.

No HTTP handler uses the provider yet; the control plane only dials Substrate at startup and logs `execution provider configured`. A failed dial or invalid configuration stops startup with an error.

## Pinned versions

- Go module: `go.ate.dev/substrate v1.0.0-rc.1` (see `runtime/go.mod`).
- Substrate checkout used for API review: `~/projects/substrate` in WSL. Record its revision with `git -C ~/projects/substrate rev-parse HEAD` and keep it in step with the module version.
- kind: `v0.33.0` in `mise.toml`, the version Substrate's `hack/tools/kind` pins.
- Go: `go` in `mise.toml`, equal to the `toolchain` of `go.mod` (`go1.27.5`). Change both together.

## Known gaps

- Live Substrate execution-host lifecycle test passed against the isolated `kind-robotelos-substrate` cluster on 9 November 2026. It used the Substrate Counter template in `ate-demo-counter`, a gVisor WorkerPool, a short-lived `ate-client` token, and a WSL port-forward on `127.0.0.1:18443`. The test exercised actor ensure/create, resume, inspect, suspend, resume, and cleanup. The pre-workspace Go test suite passed afterward; rerun it with `make test` after structural changes.
- On 10 November 2026, `TestSubstrateLifecycle` passed using Windows Go 1.27.3 against the existing WSL2 kind cluster via localhost port-forwards 18443 (ate-api) and 18444 (atenet-router). Windows-to-WSL localhost forwarding is verified. Substrate itself still runs in Linux/Kubernetes.
- The currently running test cluster is named `robotelos-substrate`. Its `kubectl port-forward` process is still open in WSL on port 18443. The short-lived bearer token used by the test expired and was not written into the repository.
- The first default installer attempt spent time building the Envoy egress plugin. The successful local install used `--atenet-dataplane=agentgateway --sandbox-classes=gvisor`; Docker Desktop did not expose `/dev/kvm`, so microVM execution was unavailable.
- The integration test assumes `ResumeActor` returns a `RUNNING` state before the next `Inspect`. If Substrate reports `RESUMING`, relax that assertion.
- Execution IDs are limited to 28 bytes because Substrate actor names are DNS labels and the adapter hex-encodes the ID.
- Principals are not qualified by issuer in Substrate; use a dedicated ServiceAccount for Robotelos (see Substrate's authorization guide).

## Grafana sign-in with Keycloak (kind installation)

`scripts/k8s-install.sh up` turns on a **Sign in with Keycloak** button on Grafana's login page (`http://127.0.0.1:3330`).
`admin@robotelos.ai` becomes Grafana Admin, other accounts of the development realm are Viewers; the password login
(`admin`, `.k8s-install/grafana-admin.credential`) still works. `up` sets the client secret in Keycloak through its admin
API on every run. The secret is lost when the Keycloak pod restarts (it has no storage): run `scripts/k8s-install.sh up`
again; `verify` fails with that advice. With a `ROBOTELOS_GRAFANA_PORT` other than 3330 the redirect address cannot match,
so `up` prints a notice and leaves the sign-in off. Details: `deploy/helm/README.md`. Not verified: a full `up` on the
kind clusters; the admin API calls and the sign-in were exercised against stand-alone Keycloak and Grafana containers.

## Install the published snapshot or release

`ROBOTELOS_VERSION=<chart version> scripts/k8s-install.sh up` installs the published charts (`oci://ghcr.io/robotelos/charts`)
and the published images (`ghcr.io/robotelos`) on the two kind clusters instead of building them. Versions of snapshots start
with `0.0.0-dev` (for example `0.0.0-dev.66+40b7c85`). No UI is installed, because none is published yet. Without the variable,
`up` installs seven images of our own, all with the same tag (`IMAGE_TAG_1` of `make release-env-print`):

- the six that `make release-snapshot` builds (`.goreleaser.yaml`): `robotelos-control-plane`, `robotelos-data-plane`,
  `robotelos-fleet-agent`, `robotelos-operator`, `robotelos-mcp-server` and `robotelos-migrate`, under `ghcr.io/robotelos/`.
  `up` tags each without its architecture suffix and loads all six into both clusters;
- `ghcr.io/robotelos/robotelos-ui`, which `up` builds itself from `ui/Dockerfile` (the release publishes no UI image) and
  loads into the nonprod cluster only, because `up` sets `ui.enabled=true` on the control plane chart.

The nodes pull the third-party images themselves: `postgres:19.0-alpine` (both charts), `quay.io/keycloak/keycloak:26.8.2`
(control plane chart), `grafana/alloy:v1.22.0` (the profiling sidecar, nonprod only) and `grafana/otel-lgtm:0.41.0`
(the observability chart, nonprod only), each pinned in the charts' `values.yaml`.
Run `down` before switching between the two
modes or between checkouts: the clusters keep the database passwords of the checkout that created them. Verified on 2026-12-04:
`up` and `verify` pass with the final script and `0.0.0-dev.66+40b7c85`, run from this change's checkout, because the script of a snapshot published before this change has no `ROBOTELOS_VERSION`. Details: `deploy/helm/README.md`.

## Check a secret revocation end to end (kind installation, issue 335)

`scripts/k8s-install.sh revoke-check` revokes one version of a secret on the installed clusters and checks the result.
It needs `kubectl`, `curl`, `buf` (from `mise.toml`) and the `robotelos` CLI (`ROBOTELOS_CLI` names another binary), and
the `.k8s-install` directory that `up` writes. Nothing in it needs a secret value: the fleet's intake is not installed
on kind, so no value is ever stored.

What it does:

1. Turns on password grants of the client `robotelos-cli` in the local Keycloak through its admin API. It takes access
   tokens of the development users `alex@example.test` and `sam@example.test`. Then it turns the grants off again and
   reads the setting back. An EXIT trap does the same if the run fails, and it fails loudly if Keycloak still allows
   them. On Ctrl-C or TERM the run says it was interrupted, ignores further INT and TERM while it restores Keycloak,
   reads the setting back, and exits 130 (INT) or 143 (TERM). The passwords come from the realm file the chart
   imports, or from `ROBOTELOS_REVOKE_ALEX_PASSWORD` and `ROBOTELOS_REVOKE_SAM_PASSWORD`. Tokens stay in shell
   variables. They reach curl and `buf curl` on stdin. They reach the CLI only through the variable a temporary context
   names (`--token-env`), never as an argument.
2. As alex, it creates a team account with `robotelos account create revoke-check-<time>-<random>`, so alex is its
   owner. **Each run leaves this team account behind** (with sam as a reporter); nothing deletes it. It gives the fleets
   to the new team account only, right away, with an SQL `INSERT` into `fleet_account_grants` that names the team's id
   (checked to be a uuid first), instead of waiting for the chart's job; unlike `grant`, it grants no other account. In
   the team account (`--account`) it applies a Model and issues an intake grant for the fleet
   (`IssueSecretIntakeGrant` on the native Control API, port 8444, through `buf curl`). From the answer it keeps only
   the version id.
3. Negative cases (acceptance 4). sam runs `robotelos revoke secret` on the team's version three times. Each refusal
   must carry the server's exact text, and the counts of `secret_revocations`, `secret.revoke` audit entries and
   `secret.revoked` events must stay unchanged, each against its own baseline, in the team account and in sam's own
   account:
   - sam is not yet a member of the team: `PermissionDenied: forbidden: the caller is not a member of this account`;
   - sam asks in his own account, which holds no such version: `NotFound: not found: no version of this secret has this id`;
   - alex runs `robotelos account invite <team> --email sam@example.test --role reporter`, and sam accepts the
     invitation (`AcceptInvitation` through `buf curl`; the server checks that the invited email is sam's). The
     invitation token goes from the CLI's JSON answer into a shell variable and then into the request body on stdin.
     It is never printed and never an argument (`invitation accept` would take it as one). As a reporter, sam is a
     member, but only owner and maintainer hold `models.manage`, which revoking a model's secret needs:
     `PermissionDenied: forbidden: the caller's role (reporter) does not hold the permission models.manage`.
4. Alex runs `robotelos revoke secret ID VERSION --account <team>`, then polls `robotelos get secret ID --account <team>`
   until the version is `REVOKED`. The default timeout is 120 s; `ROBOTELOS_REVOKE_TIMEOUT` overrides it. On timeout the
   run fails and names the last state and the last error of the CLI, with the tokens taken out. The tokens are taken
   once and never again, because a new one would turn password grants on again. The realm file sets no
   `accessTokenLifespan`, so an access token lives Keycloak's default of 300 s. Before the revoke, the run fails with a
   clear message when the time since the tokens were taken plus `ROBOTELOS_REVOKE_TIMEOUT` reaches 300 s.
5. Counts only, never values. In the control database, for the team account: one row in `secret_revocations`, one more
   `secret.revoke` in `audit_events` and `secret.revoked` in `outbox_events`, and `APPLIED` in `secret_version_states`.
   In the fleet's data database (`robotelos_data` in `robotelos-conversation-db-0`, read as the owner): one row in
   `fleet_secret_revocations`. `ROBOTELOS_REVOKE_FLEET=prod` checks the prod fleet (environment prod) instead of nonprod
   (environment dev).

Honest scope: the run proves the control plane side, the refusals above and the fleet's revocation path. It cannot prove
that a fleet refuses to resolve a revoked value, or that no value reaches a log, because no value reaches the fleet on
kind. The in-process test `runtime/controlplane/internal/e2e/secret_revocation_test.go` (build tag `integration`) proves
those. The expected texts are derived from the server code (`core.Errorf`, `toStatus`, the CLI's `apiError`) and are
checked only against stubs until a live run.

The owner's live order, on a host with kind and Docker, with the clusters from an earlier `up`:

1. `make release-snapshot`, then `kind load docker-image` the six images of `release_images` in `scripts/k8s-install.sh` (not the mock MCP server image, which has no chart yet), tagged without the architecture suffix, into
   both clusters (`robotelos-install-nonprod` and `robotelos-install-prod`). Build the UI image
   `ghcr.io/robotelos/robotelos-ui:<tag>` from `ui/Dockerfile` and load it into the nonprod cluster, as `up` does: the
   control plane chart runs with `ui.enabled=true` and names the UI image with the same tag.
2. Before any upgrade of a data plane, patch the Secret `robotelos-release-db` in `robotelos-data` of each cluster with
   the keys `revoker-password` and `revoker-url`, the way `create_release_db_secret` in the script writes them. Keep
   the password in a shell variable or on stdin, never in a file of the repository.
3. `helm upgrade` the data plane of the prod cluster, then the data plane of the nonprod cluster, then the control
   plane, each with the full `--set` list of `up` and not with `--reuse-values`.
4. `scripts/k8s-install.sh verify`. It names `robotelos_fleet_revoker` as present, not a superuser and not bypassing
   row level security, or fails with that name.
5. `scripts/k8s-install.sh revoke-check`.

The development PostgreSQL databases of both charts (PostgreSQL 19, `emptyDir`) come back empty when their pods are
re-created by the upgrade. Accounts, fleet grants and earlier versions are then gone, and the users are made again at
their first call. The script and its negative cases are tested without a cluster in `scripts/k8s-install_test.sh`
(stubs for kubectl, curl, buf and the CLI; part of `make release-scripts-test`). Not verified: a live run on the kind
clusters.
