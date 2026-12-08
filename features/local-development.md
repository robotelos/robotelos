# Local Go and Substrate development

## Go-only development on Windows (no WSL, no devcontainer)

Install Go 1.27.4 on Windows (`winget install --id GoLang.Go --version 1.27.4`), then from the repository root in PowerShell:

```powershell
./scripts/check.ps1
go build -o robotelos-controlplane.exe ./runtime/controlplane/cmd/controlplane
```

Substrate tests skip themselves without `ROBOTELOS_SUBSTRATE_ADDRESS`. For the cluster part, Docker Desktop and `kind` work on Windows directly; the devcontainer is optional.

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

The PostgreSQL tests (`-tags=integration`) use **Testcontainers**: they start a throwaway `postgres:17.6-alpine` container, so a container engine must be running.

```sh
make test-integration
```

- **Docker** (Docker Desktop on Windows or macOS, or Docker Engine) works as is.
- **Podman**: Testcontainers talks to the Docker API, which Podman offers through a compatible socket. Start it (`podman machine` on Windows and macOS, or `systemctl --user start podman.socket` on Linux), point `DOCKER_HOST` at that socket, and, if the reaper container fails to start in rootless mode, set `TESTCONTAINERS_RYUK_DISABLED=true`. This is from the Testcontainers and Podman documentation as I know it; it has not been tried in this repository.
- **No container engine:** set `ROBOTELOS_TEST_DATABASE_URL` to any PostgreSQL you may write to, for example `postgres://user:pass@localhost:5432/db?sslmode=disable`. The conversation store tests create a private schema per test and drop it afterwards, and the older execution-store test uses unique ids, so neither touches other data in that database.

## Recreate old development databases (clean migration baseline, 2026-12-02)

The database migrations were rewritten once with the Robotelos names, and the run-time rename migrations were deleted (see `db/README.md`). An existing development database, Compose volume or kind cluster must be recreated. A database created before the migration comments were reworded is refused by the checksum; delete the `robotelos-postgres` volume and start again. A database that carries an older journal table is not refused: the runner builds the new objects next to the old ones, so the result is wrong without an error. Use `docker compose down -v` for the Compose stack, or delete and recreate the kind cluster. Export any local data you want to keep first; nothing migrates it.

The Compose stack uses the `robotelos-postgres` and `robotelos-keycloak` volumes. It does not attach volumes of earlier development setups automatically; those volumes remain on disk.

### Released agents in the kind install

`scripts/k8s-install.sh up` with the engine (`engine=true`) installs the nonprod gateway with `gateway.releasedAgents.environment=dev`. The script adds the key `data-url` to the Secret `robotelos-conversation-db` (login `svc_gateway`, the same password as `app-url`, database `robotelos_data`); the chart sets `ROBOTELOS_GATEWAY_DATA_URL` from it and `ROBOTELOS_GATEWAY_ENVIRONMENT=dev`. The gateway pod waits in an init container until the data database has the newest data migration (the column `serving_releases.allowed_subject`), which the nonprod fleet agent creates and applies. Without the engine the gateway keeps the fixed agents only. Verify with `bash scripts/helm-check.sh`; the live install is not part of that check.

### pgTAP database unit tests

See also `db/README.md` for the migration rules and the roles.

SQL-level guarantees (keys, uniqueness, column types, indexes, storage options, and later row level security) are tested with **pgTAP** in `db/tests/*.test.sql`.
`make test-integration` runs them: the test builds a plain `postgres:17.6` image with the pgTAP package from `db/tests/Dockerfile.pgtap` (the first build takes about a
minute, Docker caches it afterwards), starts it with Testcontainers, applies every migration **twice** in a private schema (the DDL must be idempotent) and runs each file.
There is no `pg_prove`: the Go test reads the TAP lines itself and fails when a file has no plan, ran no tests, or ran fewer tests than it planned. To use your own database,
set `ROBOTELOS_TEST_PGTAP_DATABASE_URL` to one where `CREATE EXTENSION pgtap` works. Write a new test as `db/tests/<name>.test.sql` with `BEGIN; SELECT plan(n); ... SELECT * FROM finish(); ROLLBACK;`.

## Go-only development in the Dev Container (alternative)

Open the repository in its Dev Container. The container provides the Go toolchain, Buf and the Go Protobuf generators, kubectl, and `kind` (installed by `postCreateCommand` at the version Substrate pins). Run `make check` from the repository root. Substrate tests skip themselves when no Substrate address is configured, so this works without a cluster.

## Substrate integration development

The devcontainer uses Docker-outside-of-Docker: it needs Docker Desktop running with WSL integration enabled so `kind` can create the local cluster through the host Docker daemon. The devcontainer does not run a nested Docker daemon. Check access with `docker info`, `kubectl version --client`, and `kind version`.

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

Opening the devcontainer does not create or delete a cluster. Teardown is `./hack/delete-kind-cluster.sh` in the Substrate checkout.

### 2. Create the atespace and actor template

The adapter expects an atespace it may create actors in, and an immutable `ActorTemplate` in a template atespace. The Counter demo provides a template named `counter` in `ate-demo-counter`:

```bash
kubectl ate create atespace robotelos-dev
kubectl ate get actor-templates -a ate-demo-counter
```

The first command is needed once. Use the template name shown by the second command for `ROBOTELOS_SUBSTRATE_TEMPLATE_NAME`.

### 3. Reach ate-api-server

From the devcontainer, port-forward the API service (requires the RBAC described in Substrate's authentication guide for your user):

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
go run ./runtime/controlplane/cmd/controlplane
```

The integration test creates one actor named `robotelos-it-<hex>`, resumes and suspends it, and deletes it at cleanup. Unit tests (`make test`) use a fake control client and need no cluster.

No HTTP handler uses the provider yet; the control plane only dials Substrate at startup and logs `execution provider configured`. A failed dial or invalid configuration stops startup with an error.

## Pinned versions

- Go module: `go.ate.dev/substrate v1.0.0-rc.1` (see `runtime/go.mod`).
- Substrate checkout used for API review: `~/projects/substrate` in WSL. Record its revision with `git -C ~/projects/substrate rev-parse HEAD` and keep it in step with the module version.
- kind: `v0.33.0`, the version Substrate's `hack/tools/kind` pins.
- Go image: `mcr.microsoft.com/devcontainers/go:1.27`; the workspace modules require toolchain `go1.27.4`. Update the image tag when the toolchain changes.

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
`make release-snapshot` builds the six images locally and `up` installs those. Run `down` before switching between the two
modes or between checkouts: the clusters keep the database passwords of the checkout that created them. Verified on 2026-12-04:
`up` and `verify` pass with the final script and `0.0.0-dev.66+40b7c85`, run from this change's checkout, because the script of a snapshot published before this change has no `ROBOTELOS_VERSION`. Details: `deploy/helm/README.md`.
