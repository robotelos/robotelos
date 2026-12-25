<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Installing Robotelos on Kubernetes

Two charts, installed as two releases into two namespaces (and a third, development-only chart for Grafana). The control plane and a fleet's data plane
never share a namespace, and a fleet's cluster does not need the control plane at all.

| Chart | Namespace | Runs | Needs from outside |
|---|---|---|---|
| `robotelos-control` | `robotelos-control` | control plane (accounts, reconciler, fleets), web UI, and for development PostgreSQL and Keycloak | an OIDC provider and PostgreSQL (the development ones are optional) |
| `robotelos-data` | `robotelos-data` | pool operator, fleet agent, and for development the gateway, the engine and PostgreSQL | the control plane's address, its CA, and the fleet's credential, as two secrets (the development databases need a secret each) |

```text
 cluster A (nonprod)                                cluster B (prod)
 ┌ robotelos-control ─────────────────────┐            ┌ robotelos-data ───────────────┐
 │ control plane · UI · PostgreSQL     │◀── TLS ────│ fleet agent · pool operator│
 │ Keycloak (development)              │   dials    └────────────────────────────┘
 └─────────────────────────────────────┘   out only
 ┌ robotelos-data ────────────────────────┐
 │ fleet agent · pool operator         │──── dials ──▶ (the same control plane)
 └─────────────────────────────────────┘
```

What keeps them apart:

- A fleet agent dials the control plane over TLS with a bearer credential. Nothing dials into `robotelos-data`,
  and a network policy there admits traffic from the namespace only.
- The operator and the agent have a Role in their own namespace and no cluster-wide rights.
- A fleet's credential lives only in its own cluster. The control plane stores its SHA-256 and nothing else.
- Only the control plane namespace holds the control database. A data plane's development PostgreSQL is its own.

## Try it on two kind clusters

You need Docker, `kind`, `kubectl`, `helm`, `go` and GoReleaser (for the snapshot images). From the repository root:

```bash
make release-snapshot       # build the six per-binary images locally (the install fails with this hint when they are missing)
make k8s-install-up        # build the UI image, create the clusters, install both charts (about 6 minutes the first time)
make k8s-install-verify    # check it (see below)
make k8s-install-down      # delete both clusters
```

To install what a snapshot or release published, without building anything, set `ROBOTELOS_VERSION` to a chart version such as
`0.0.0-dev.66+40b7c85` (the registry shows its `+` as `_`):

```bash
ROBOTELOS_VERSION=0.0.0-dev.66+40b7c85 scripts/k8s-install.sh up       # charts from oci://ghcr.io/robotelos/charts, images from ghcr.io/robotelos
ROBOTELOS_VERSION=0.0.0-dev.66+40b7c85 scripts/k8s-install.sh verify
```

It needs only Docker, `kind`, `kubectl`, `helm`, `openssl` and `curl` (no Go, no GoReleaser, no `make`), and a checkout for the
script and the development observability chart; use a checkout of `main` that includes this change (older snapshot commits have no `ROBOTELOS_VERSION`), because the script passes its own `--set` values to the published charts. The kind nodes pull the images. The release publishes no UI image yet (plan R5.4),
so this installation has no UI: the Control API is on `127.0.0.1:8444` and the MCP server on `127.0.0.1:8791`. Checked on
2026-12-04 with the final script and `0.0.0-dev.66+40b7c85`: `up` and `verify` passed on fresh clusters. Reusing clusters that another checkout created fails
at the databases (their passwords differ from this checkout's `.k8s-install`): run `down` first.

`scripts/k8s-install.sh up` creates `robotelos-install-nonprod` (control plane and the nonprod data plane) and
`robotelos-install-prod` (the prod data plane only). The UI is on `http://127.0.0.1:3100`. Sign in as `admin@robotelos.ai`
(password `RobotelosLocal-Admin1!`) or `dev@robotelos.ai` (`RobotelosLocal-Dev1!`); both are development users of the realm in
`deploy/dev/keycloak/robotelos-realm.json`, as are `alex@example.test` and `sam@example.test`. Create a project at the first
sign-in. In this development installation a job gives every fleet to every account within a minute;
`scripts/k8s-install.sh grant` does it at once.

Set `ROBOTELOS_UI_SOURCE` to another checkout to build its `ui/` into the image, and `ROBOTELOS_UI_PORT` to move the UI's port.

Something to look at: an agent needs a model version, and the model API needs the key that seals stored credentials
(the chart generates one for development). With the signed-in browser session you can create a model
(`POST /api/v1/accounts/{account}/models`, the body is the model itself), an agent (`POST .../agents` with
`spec.model_version_id` from the `ai_model_versions` table), a release (`POST .../agents/{id}/releases`) and a rollout
(`PUT .../agents/{id}/environments/dev/rollout`). A canary then shows on the Deployments board. Prod needs a passing
evaluation of the release in dev first, as the promotion policy says.

## One development cluster

Development only, not for production: the two charts on one cluster, wired by two switches and no script. Install the data
chart first and without `--wait` (its fleet agent stays `ContainerCreating` until the control chart creates the CA Secret
it mounts), then the control chart:

```bash
FLEET_ID=6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f   # any lower-case UUID, the same on both sides
helm install robotelos-data <data chart> -n robotelos-data --create-namespace --set controlPlane.inCluster=true \
  --set gateway.environment=dev --set gateway.fleetID=$FLEET_ID
helm install robotelos-control <control chart> -n robotelos-control --create-namespace --set devFleet.enabled=true \
  --set devFleet.id=$FLEET_ID
```

`devFleet.id` must equal `gateway.fleetID`: a conversation token names the fleet in its audience
(`<tokenAudience>:<environment>:<fleet id>`), and the gateway (with `gateway.enabled`) accepts only tokens for its own
environment and fleet. `gateway.environment` and `gateway.fleetID` are required whenever the gateway is rendered; with
`gateway.externalConfig` set `ROBOTELOS_GATEWAY_ENVIRONMENT` and `ROBOTELOS_GATEWAY_FLEET_ID` in `gateway.envFrom`. A UI
that chats through the gateway needs `ui.gatewayEnvironment` and `ui.gatewayFleetID` beside `ui.gatewayURL`.

- `controlPlane.inCluster=true` (data chart): an empty `controlPlane.address` becomes
  `robotelos-controlplane.<controlPlane.namespace>.svc:8443` (`controlPlane.namespace`, default `robotelos-control`, a name
  the fleet certificate holds). The chart generates the fleet's token as the Secret `robotelos-fleet-credential` (key
  `credential`) in its own namespace, keeps it across upgrades, and publishes only its SHA-256 in the ConfigMap
  `robotelos-fleet-credential-hash` (key `credentialHash`).
- `devFleet.enabled=true` (control chart): reads that ConfigMap from `devFleet.dataNamespace` (default `robotelos-data`)
  with `lookup`, refuses anything but 64 lower-case hex, registers the fleet `dev` of class `nonprod`, and copies the fleet
  CA's certificate (`ca.crt` only) as the Secret `robotelos-fleet-ca` into `devFleet.dataNamespace`. Without the ConfigMap
  the install fails with "install the robotelos-data chart first with controlPlane.inCluster=true". `devFleet.credentialHash`
  is a test seam that replaces the lookup. Reading another namespace and writing a Secret into it need the rights of a
  cluster administrator, which a development cluster usually gives.

The token never leaves the data namespace; the control namespace holds no `robotelos-fleet-credential`. Caveats:

- A reinstall of the control chart, or a changed `fleetEndpoint.hosts`, makes a new CA: restart the fleet agent
  (`kubectl -n robotelos-data rollout restart deploy/robotelos-fleet-agent`).
- A reinstall of the data chart makes a new token: run `helm upgrade` of the control chart so that it registers the new hash
  (the old registration stays until you revoke it).
- A `robotelos-fleet-ca` made by hand in the data namespace fails the control install, because Helm does not own it.
- `helm uninstall` of the control chart deletes `robotelos-fleet-ca` in the data namespace.
- Both switches are off by default; then both charts render exactly what they rendered before.

## Grafana

`scripts/k8s-install.sh up` installs `robotelos-observability-dev` into the namespace `robotelos-observability` of the nonprod
cluster: one `grafana/otel-lgtm` pod (the image of `deploy/dev/docker-compose.yaml`) with Robotelos's dashboards and alert
rules, on `http://127.0.0.1:3330` (`ROBOTELOS_GRAFANA_PORT`; the local stack of `deploy/dev` uses the same port). Sign in
as `admin`; the password is in `.k8s-install/grafana-admin.credential`. The script creates it once and the secret
`robotelos-grafana-admin` before it installs the chart, which renders no secret. Anonymous access is off, which the
image's default is not. For development only: the data goes with the pod.

The control plane and the nonprod gateway export to it (`telemetry.endpoint`, `telemetry.metricExportInterval`; empty,
the default, exports nothing; profiles are separate, see below). The fleet agents, the operator, the MCP server, the UI and **the whole prod cluster
export nothing**.

A network policy denies the namespace all egress, admits OTLP (4317, 4318) from the control plane and gateway pods
only, and admits port 3000 only from addresses outside the pod network, so no pod of this cluster reaches Grafana,
through its service or the node port (`externalTrafficPolicy: Local` keeps the source address). Anything that comes
from outside the pod network does reach the login page: this machine, and the nodes of other clusters on the Docker
network `kind`, whose pods appear with their node's address. There the password is what protects it. The traffic is
cleartext HTTP. A cluster created before port 3330 was added has to be recreated.

### Sign in with Keycloak

Grafana's login page also has a **Sign in with Keycloak** button (Grafana's generic OAuth against the realm `robotelos` of
the development Keycloak; `sso.enabled`, which `up` turns on). `admin@robotelos.ai` becomes Grafana Admin with the
organization role Admin; every other account of the realm (for example `dev@robotelos.ai`) is a Viewer. The password login
stays on.

The realm file holds no secret for the client `robotelos-grafana`. `up` makes one (a local credential,
`.k8s-install/grafana-sso.credential`), puts it into the Secret `robotelos-grafana-sso` before it installs the chart, and
sets it on the client through Keycloak's admin API (a `PUT` of `{"clientId", "secret"}`; Keycloak 26.8.2 takes it). Running
`up` again is safe. **The secret is lost when the Keycloak pod restarts**, because that Keycloak runs `start-dev
--import-realm` without storage: run `scripts/k8s-install.sh up` again; `verify` says so when the two secrets differ.
Grafana reads the secret only when its pod starts, so `up` restarts it when the Secret changed.

The client's redirect address is fixed to `http://127.0.0.1:3330/login/generic_oauth`. With another
`ROBOTELOS_GRAFANA_PORT`, `up` prints a notice and installs Grafana with the sign-in off (password login only).

`verify` reads from the Deployment whether the sign-in is on; if so it checks that Keycloak holds the secret of the
Secret and that `/login/generic_oauth` redirects to Keycloak's auth endpoint for the client. The Go test
`TestInstallGrafanaSignsInWithKeycloak` (tags `integration k8sinstall`) signs both accounts in and checks their roles.
Not verified: a full `up` and the test on the kind cluster (the pieces were run against a stand-alone Keycloak 26.8.2 and
Grafana container outside Kubernetes).

### Profiles

In the nonprod cluster the gateway, the control plane, the fleet agent and, where installed, the engine are profiled
continuously (`profiling.enabled` of `robotelos-data`, which covers the fleet agent, with `gateway.enabled` the gateway and
with `engine.enabled` the engine, and of `robotelos-control`; off by default; with `profiling.pyroscopeURL`). Each process then serves pprof on `127.0.0.1:6060` of
its pod only:

| Process | Variable | Another than a loopback address |
|---|---|---|
| gateway | `ROBOTELOS_GATEWAY_DIAG_ADDR` | refused unless `ROBOTELOS_GATEWAY_DIAG_ALLOW_REMOTE` is `true`, which the chart never sets |
| control plane | `ROBOTELOS_CONTROLPLANE_DIAG_ADDR` | refused; there is no switch to allow it |
| fleet agent | `ROBOTELOS_FLEET_DIAG_ADDR` | refused; there is no switch to allow it |
| engine | `ROBOTELOS_ENGINE_DIAG_ADDR` | refused; there is no switch to allow it |

Empty switches the listener off. `ROBOTELOS_CONTROLPLANE_DIAG_ADDR` is read from the environment only: the control plane refuses
it as an unknown setting in `ROBOTELOS_CONTROLPLANE_CONFIG_FILE`. The fleet agent and the gateway also take theirs from their
configuration file. The gateway's profiler works with `gateway.externalConfig` too; the engine workload is not profiled.

A `grafana/alloy` sidecar (Apache-2.0, the same tag and digest in both charts, pulled by
the node) scrapes it and sends CPU, heap and allocation, goroutine, mutex and block profiles to the Pyroscope inside the
Grafana pod. The sidecar's own HTTP server listens on `127.0.0.1:12345`, its usage reporting is off, it has no service
account token (the fleet agent, which needs one, mounts it into its own container only), and its state is in an
`emptyDir`. In Grafana: Explore, data source **Pyroscope**, service `robotelos-gateway`, `robotelos-controlplane`,
`robotelos-fleet-agent` or `robotelos-engine`. Pyroscope is on the ClusterIP service `robotelos-pyroscope` (port 4040), which the network policy
opens to these four pods only (`profileSenders` of `robotelos-observability-dev`).

The dashboard **Robotelos profiles** (folder Robotelos, `robotelos-observability-dev/files/profiling/profiles.json`) shows, for the
service chosen from the values of `service_name`, the trends of memory in use, goroutines, CPU and memory allocation, and
flame graphs of memory in use, goroutines and CPU. The chart holds it only if `profileSenders` is not empty. With
`profiling.enabled` off in both charts (and the senders left as they are) the dashboard exists and is empty. The numbers
below were observed on the gateway; those of the control plane and the fleet agent were not examined.

What its numbers mean, observed on the kind installation (Grafana 13.3.0, alloy scraping every 15 s, which
`robotelos-data` sets as `scrape_interval`):

- **Pyroscope adds up everything that falls into one step**, and the replicas of a service merge into one series.
  Idle gateway, goroutines: 32 to 34 per point at a step of 15 s, mostly 128 at 60 s, 642 at 300 s;
  `/debug/pprof/goroutine?debug=1` of the pod (through `kubectl port-forward` to 6060) said 33. Memory in use did the
  same: 7.5 to 11 MB at 15 s, 35 to 39 MB at 60 s, 186 to 198 MB at 300 s.
- The data source offers no average (a `SelectSeries` request with `TIME_SERIES_AGGREGATION_TYPE_AVERAGE` still
  returned the sum). The two trends therefore set a step of 15 s (`interval`, and `maxDataPoints` 100000 for long
  ranges), the scrape interval. **A step need not hold one scrape per replica**: it can hold none or more. In 1125 s
  of goroutine points that included a gateway restart and 8 minutes of load, 70 of 76 steps had a point: all 6
  missing ones lay within the first 120 s, around the restart, where one point read 74 (about double). The last
  67 steps had no gap; under load the count itself varied (41 to 71), so a doubled step cannot be told apart there.
  The 22 idle steps after the load read 32 to 34.
- CPU and memory allocated come back from the data source as rates, whatever the step. CPU: over the same 360 s of
  chat load, the mean of the points was 0.2868 at a step of 15 s and 0.2868 at 60 s (CPU seconds per second), while
  the gateway container's cgroup (`cpu.stat`, `usage_usec`) counted 0.380. The series reads less than the container
  used; why, beyond the CPU profile covering about 14 s of each 15 s, was not examined. The allocation trend read 458
  and 546 kB/s in two 90 s steps; `TotalAlloc` of the pod grew by 527 kB/s over 91 s.
- The flame graphs add up all scrapes of the time range. For memory in use and goroutines read the shares, not the
  totals.
- Pyroscope refuses a query over more than 1 day (`max_query_length`).

Limits:

- **The nonprod cluster only.** The prod cluster is not profiled, nor are the operator, the MCP server and the UI.
- **Pyroscope has no authentication.** The network policy is what protects it, and its port is also open to queries: the
  four profiled pods can read what is stored there, and so can anyone with `kubectl port-forward` rights on the namespace.
- The profiles are not persisted: they go with the Grafana pod.
- None of the four sets a block profile rate, so the block profile stays empty. While pprof is on, a process samples mutex
  contention (one event in five).
- **A CPU profile on demand competes with alloy's.** A process runs one CPU profile at a time. Observed through
  `kubectl port-forward` to port 6060: of 12 requests for `/debug/pprof/profile?seconds=3`, sent 2 s apart, 9 got
  status 500 (`Could not enable CPU profiling: cpu profiling already in use`) and 3 got 200. The reverse happens too:
  alloy logged `fetch profile failed` with the same 500. Try again, or install without `profiling.enabled`.
- **Load numbers of the nonprod gateway are taken with profiling on** (alloy's CPU profiles and the mutex sampling).
  What that costs was not measured: do not compare them with numbers taken without it.
- A profile holds function names and stacks of the process, and the control plane handles credentials. For development
  only.
- The sidecar is part of the profiled pod: if it does not run, the pod is not Ready.

## The CLI

`scripts/k8s-install.sh up` maps the Control API to `127.0.0.1:8444` and the web port to `127.0.0.1:8090`
(`ROBOTELOS_API_PORT`, `ROBOTELOS_WEB_API_PORT`), writes the API's CA to `.k8s-install/api-ca.crt` and prints the
`robotelos context set` command. Then `robotelos login` and, for example, `robotelos get agents`. `robotelos fleet` needs a
platform administrator (`platformAdmins`), which a fresh installation has none of. A cluster created before these
ports were added has to be recreated (`scripts/k8s-install.sh down`, then `up`).

## Chat in the playground

In the nonprod cluster the data plane chart also runs the conversation gateway (`gateway.enabled`) with a
development PostgreSQL of its own, `robotelos-conversation-db`. The control plane signs conversation tokens with a key
of its own; the gateway verifies them with the public key at `/.well-known/jwks.json`, so no secret is shared. From
outside `robotelos-data` only the UI may reach the gateway; pods inside that namespace can, as they can reach each other.
The network rule for the gateway opens the control plane's web port (8090) to it, which is the whole web API and not
only the public key. The database has no volume: after a restart of `robotelos-conversation-db` restart the gateway too,
so that it migrates again.

Without the engine the playground offers the **mock agent**, which echoes what you write; with it (below) the goal agent
**concierge**. Agents released in the control plane answer only with `gateway.releasedAgents.environment` (off by
default; `scripts/k8s-install.sh` sets `dev` with the engine). It needs `releaseStore.dev` and `engine.enabled`, and the chart
refuses it with `engine.envFrom` or `gateway.externalConfig`. The gateway then reads the data database `robotelos_data` as
`svc_gateway` (already a member of `robotelos_app`; no new login) through the key `data-url` of the Secret
`robotelos-conversation-db` (`ROBOTELOS_GATEWAY_DATA_URL`; the chart renders no URL and no Secret), and an init container waits
for the newest data migration before the gateway starts.
`ROBOTELOS_PLAYGROUND_AGENTS` changes the list when the UI image is built.

**One data database (robotelos/robotelos#677).** The gateway, the engine and the fleet agent share the database
`robotelos_data` of `robotelos-conversation-db`; there is no separate conversation database any more. It holds the engine
chain and the data chain: the gateway's init container applies `/migrations/app:/migrations/data`, the fleet agent's
`/migrations/data` (it leaves the engine rows alone). The control chain is not in it: it shares five versions with the data
chain, and `robotelos-migrate` refuses to mix the two. Every URL of the Secret `robotelos-conversation-db` (`owner-url`,
`app-url`, `worker-url`, `engine-url`, `data-url`) and of `robotelos-release-db` names `robotelos_data`, so
`ROBOTELOS_GATEWAY_DATA_URL` and the gateway's main URL name the same database. The gateway refuses to start when its data
URL names a database with the data chain alone: it reads the version of the data chain from the ledger with the right
that only the engine chain grants. No login gained a right.

**An existing install is recreated, not migrated.** A database migrated in the old layout (engine and control chains in
`robotelos`, the data chain alone in `robotelos_data`) is not converted. Run `scripts/k8s-install.sh up` again, which
writes the Secrets with the new URLs and the charts with the new migration lists; then, because the development PostgreSQL
has no volume, delete its pod (`kubectl -n robotelos-data delete pod robotelos-conversation-db-0`) and restart the fleet
agent (`rollout restart deploy/robotelos-fleet-agent`), the gateway (a StatefulSet with peer routing, else a Deployment)
and the engine if it runs. No installation holds data to keep (owner's assumption). Not yet checked on a live install.

### The engine

`engine.enabled` of `robotelos-data` (off by default; needs `gateway.enabled`) runs the engine as the Deployment
`robotelos-engine` and switches the gateway to the goal agent. Both use one model on an Ollama server
(`engine.models.ollamaURL`, required; `engine.models.model`, `qwen3:8b`; `engine.models.numCtx`, the context window asked of Ollama). The engine connects as `svc_engine_role`, a
member of `robotelos_engine` that is no superuser and does not bypass row level security (keys `engine-password` and
`engine-url` of the gateway's database secret), and writes into the conversation with the gateway's application login.

`scripts/k8s-install.sh up` installs it **in the nonprod cluster only**, and only if an Ollama on this host holds
`qwen3:8b` and a pod of the cluster reaches it at `http://host.docker.internal:11434`. Otherwise it says so, installs no
engine, and the gateway keeps the mock agent. The probe runs at each `up`: a later run without the model server removes
the engine again, and the UI image offers the mock agent. The installation needs the model server from then on.

Removing the engine does not take back its database access. The login `svc_engine_role` stays in the database `robotelos` of
`robotelos-conversation-db` with its password and its membership of `robotelos_engine`, which reads across accounts, and the
secret `robotelos-conversation-db` keeps the keys `engine-password` and `engine-url`. To take the membership back by hand:

```bash
kubectl --context kind-robotelos-install-nonprod -n robotelos-data exec robotelos-conversation-db-0 -- \
  psql -X -U robotelos robotelos -c 'REVOKE robotelos_engine FROM svc_engine_role'
```

The next installation with the engine grants it again.

Health: `GET /healthz` on port 8790 fails when the work loop has stopped or one pass has run longer than its limit (the
startup and liveness probes); `GET /readyz` fails when a database does not answer or the schema is too old (the readiness
probe). Neither asks the model, so a Ready engine does not show that the model server answers. The engine exports no
telemetry in this installation; it is profiled with `profiling.enabled`.

#### The engine's MCP egress

`engine.mcp.enabled` (off by default, development only) gives the engine its list of MCP servers and restricts the
egress of its pod (robotelos/robotelos#470). The engine reads the list at start, refuses a bad entry, and gates
every request of its MCP client with it (a listed origin, and the origin of the server); it gets
`ROBOTELOS_ENGINE_ENVIRONMENT` from `gateway.environment`. Nothing listed means no MCP server
is called, not even a public one.

- `engine.mcp.targets` (required): origins such as `https://mcp.example.com` or `https://mcp.example.com:8443`, without
  a path (`ROBOTELOS_ENGINE_MCP_TARGETS`). `engine.mcp.allowHTTP` admits `http://` targets, `engine.mcp.allowRanges` the
  private addresses and CIDR ranges a connection may reach (`ROBOTELOS_ENGINE_MCP_EGRESS_ALLOW_HTTP`,
  `ROBOTELOS_ENGINE_MCP_EGRESS_ALLOW`).
- `engine.mcp.networkPolicy.databaseEgress`, `modelEgress` and `serverEgress` (each required) are NetworkPolicy egress
  rules (`to` and `ports`) for the conversation database (the engine and its init container), the model server and the
  MCP servers; `extraEgress` takes anything else and is required with `profiling.enabled` (Pyroscope). `dnsEgress` is the
  cluster DNS, by default UDP and TCP 53 to `kube-system`; with NodeLocal DNSCache, which answers on a link-local address of
  the node, replace it.
- The chart renders the NetworkPolicy `robotelos-engine-egress`: the engine's pod sends to DNS and these rules alone. It
  accepts only known forms and refuses the rest: every rule needs `to` and `ports`, every port entry a `port` and no
  `endPort`. A `to` entry is an `ipBlock` alone, or a `namespaceSelector` and/or `podSelector` of which each one present
  restricts by itself: non-empty `matchLabels`, or a `matchExpressions` entry with operator `In` and values (`{}`, null,
  `Exists`, `DoesNotExist` and `NotIn` alone are refused, also beside a restrictive selector). An `ipBlock` cidr is a
  plain IPv4 range of /8 to /32 without leading zeros, or an IPv6 range of /16 to /128 that is global unicast (`2xxx`,
  `3xxx`; not 6to4 `2002::/16` or Teredo `2001:0::/32`) or unique local (`fcxx`, `fdxx`), with four hex digits in the
  first group and no embedded IPv4 address. Mapped, NAT64 (`64:ff9b::`), link-local and unspecified ranges are refused,
  since they reach other addresses than they show. A NAT64 prefix that the operator's own network chose inside these
  ranges cannot be detected by the chart; the rules must not contain one.

The chart refuses `engine.mcp.enabled` unless `gateway.environment` is `dev`, and with `gateway.externalConfig` (the chart
cannot tell the environment then) or `engine.envFrom`: settings given through `engine.envFrom` come with no NetworkPolicy
from the chart. The engine itself has no environment setting, so development only rests on the chart. A NetworkPolicy
filters addresses, not names; the names are checked by the engine once its MCP client uses the list. It takes effect only
where the cluster's network plugin enforces NetworkPolicy; that is not verified on kind.

## Releases and canary rollouts

A fleet agent that activates releases in a directory cannot serve a candidate, so a canary there is `Degraded`. With
`releaseStore.dev` (set in both kind clusters) the agent publishes into the database `robotelos_data` of
`robotelos-conversation-db` instead (`ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE`), and a canary is `Ready` with its split. The
prod cluster has no gateway; it gets the same PostgreSQL with a password of its own (`devDatabase.ownerSecret`).

Three init containers of the agent prepare it each time its pod starts: create `robotelos_data` if it is missing, apply the
data chain (`/migrations/data`: never the control chain, which shares version numbers with it; in the shared database the
gateway applies the engine chain beside it), then create or update
`robotelos_release_writer_login`, a member of `robotelos_release_writer` that is no superuser and does not bypass row level
security. The chart renders no secret: create `releaseStore.databaseSecret` (`robotelos-release-db`) first, with the keys
listed in `values.yaml`.

Secret revocations: with `releaseStore.revoker` (needs `releaseStore.dev`; off by default) the last init container also
creates or updates `robotelos_fleet_revoker`, a login of its own that is a member of `robotelos_secret_revoker` only, no
superuser and without BYPASSRLS, and the agent gets its URL as `ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE` (keys
`revoker-password` and `revoker-url` of the same secret). The agent checks that login at start and writes each revocation of
its snapshot with it. Off, the agent writes none and reports every revocation `UNRESOLVED`. `scripts/k8s-install.sh` does
not create these keys or set the value yet.

### Login and wait steps

Every init container that creates a login or waits for one runs `robotelos-migrate` from the migrate image (distroless; the
container sets `args`, the entrypoint is the binary), as user and group 65532 (the image's `nonroot`, set as a number because
the kubelet cannot check a user name against `runAsNonRoot`), with a read-only root file system, no privilege escalation and no
capabilities. The database URL (`ROBOTELOS_DATABASE_URL`) and every password (`ROBOTELOS_ROLE_PASSWORD_<LOGIN>`) come from
secrets into its environment: none is a process argument, which every user of the node can read.

| Chart, pod | Init container | Command |
|---|---|---|
| control, `robotelos-controlplane` | `logins` | `roles --role svc_web=robotelos_app --role svc_control=robotelos_control --role svc_fleet=robotelos_fleet` |
| data, `robotelos-fleet-agent` | `writer-login` | `roles --role robotelos_release_writer_login=robotelos_release_writer`, plus `robotelos_fleet_revoker=robotelos_secret_revoker` with `releaseStore.revoker` and `robotelos_fleet_intake=robotelos_secret_intake` with `intake.enabled` |
| data, `robotelos-gateway` | `logins` | `roles --role svc_gateway=robotelos_app --role svc_gateway_worker=robotelos_worker`, plus `svc_engine_role=robotelos_engine` with `engine.enabled` |
| data, `robotelos-gateway` | `wait-for-data-database` | `wait --wait 5m --column public.serving_releases.allowed_subject` (with `gateway.releasedAgents.environment`) |
| data, `robotelos-engine` | `wait-for-login` | `wait --wait 5m --member-of robotelos_engine --relation robotelos_engine_runs` |
| data, `robotelos-intake` | `wait-for-login` | `wait --wait 5m --member-of robotelos_secret_intake --relation fleet_secret_versions` |
| control, `robotelos-controlplane` | `bootstrap` | `fleets --fleet name=NAME,class=CLASS,hash=HASH,id=UUID` for each of `fleets[]`, plus `name=dev` with `devFleet.enabled` |
| control, CronJob `robotelos-dev-fleet-grants` (with `database.dev`) | container `grant` | `dev-grants`, with `ROBOTELOS_ENVIRONMENT=development` set by the CronJob itself |

`roles` runs after the migration that creates the groups, and changes all logins of one call in one transaction: a missing or
empty password, or any failure, leaves every role as it was. It sends `NOSUPERUSER` or `NOBYPASSRLS` only to a login that has
that attribute (PostgreSQL refuses either clause from an owner without it, such as a `CREATEROLE` owner), then checks that the
login has neither. A password that Unicode normalisation (SASLprep, NFKC) would change is refused: the stored verifier hashes the
raw bytes. A `CREATEROLE` owner needs ADMIN on a login it did not create itself, for example one made by the earlier psql step as
a superuser. `wait` retries a failed connection, a failed query (a group that does not exist yet) and an unmet condition once a
second; after 5 minutes the container fails and the kubelet starts it again. Neither command prints the URL or a password. The
gateway's and the control plane's `wait-for-database` stay `pg_isready`, which needs no secret.

`fleets` (issue 634) registers every fleet of one call, its revision and the SHA-256 of its credential in one transaction; a
fleet that exists with another id than the one given is refused and nothing of the call is written. It can run again. The
chart still refuses an id that is not a lower-case UUID and a `devFleet` hash that is not 64 lower-case hex characters, and
reads that hash from the ConfigMap `robotelos-fleet-credential-hash` when `devFleet.credentialHash` is empty. `dev-grants`
gives every account every fleet and refuses unless `ROBOTELOS_ENVIRONMENT` is `development`. Neither prints the URL. No chart
step passes a database URL or a password to `psql`; `scripts/helm-check.sh` fails on one. `scripts/k8s-install.sh` sends its
Secrets to `kubectl apply -f -` as manifests on stdin, so no password is an argument of `kubectl` either.

Rollout from an older chart: the ConfigMap `robotelos-bootstrap` (`fleet.sql`, `bootstrap.sh`) is gone; as below, an old pod
that restarts during the rollout stays in `Init` until the new ReplicaSet replaces it.

Rollout from an older chart: the login SQL is gone from the ConfigMaps (`robotelos-gateway-logins`, the login keys of
`robotelos-release-db-sql`, and `logins.sql` in the control chart's roles ConfigMap). The upgrade replaces those ConfigMaps
before every old pod has stopped, so an old-version pod that restarts in the middle of the rollout cannot run its old psql
login step and stays in `Init` until the new ReplicaSet replaces it. Let the rollout finish (`kubectl rollout status`) instead
of restarting old pods by hand; a rollback with `helm rollback` restores the old ConfigMaps together with the old pods.

MCP mock: the control chain creates the NOLOGIN group `robotelos_mcpmock` (migration `20261211161035_mcp_mock.sql`), and
`robotelos-migrate roles --role <login>=robotelos_mcpmock` creates a login for it (LOGIN, no superuser, without BYPASSRLS).
No chart renders that login or wires it to the mock yet.

### The fleet's credential intake

`intake.enabled` of `robotelos-data` (off by default) runs the fleet's own credential intake
(`ROBOTELOS_DATAPLANE_ROLES=intake`, [design-secrets.md](../../docs/architecture/design-secrets.md) slice 1b-2): a person sends
a value with a grant the control plane signed, and the control plane never sees the value. The chart runs it **in development
only**: its key provider is a master key in a file, which the process accepts with `ROBOTELOS_ENVIRONMENT` `development` or
`test` and refuses otherwise (`runtime/dataplane/fleetsecrets/fileprovider.go`). The chart sets `development` and refuses
`intake.enabled` with any other `intake.environment`, `test` included; a production key provider (KMS) comes first.
It needs `releaseStore.dev` and refuses to render without it, without `intake.fleetID`, or with any other required intake value
empty (`issuer`, `port`, `masterKeySecret`, the `ingress` class, host and TLS Secret, the controller's namespace and labels,
and `controlPlaneNamespace` when `jwksURL` is empty), so an empty value fails at `helm template`, not in the pod.

What the chart renders:

- The Deployment `robotelos-intake` (data plane image) and a ClusterIP Service on port 8789 (`intake.port`). The probes open a
  TCP connection only: the intake serves `/v1/intake` and nothing else. The pod has no service account token, a read-only root
  file system, no privilege escalation and no capabilities in each container, and runs as a non-root user under the runtime's
  default seccomp profile.
- Its login `robotelos_fleet_intake` (a member of `robotelos_secret_intake`, no superuser, without BYPASSRLS), created or
  updated by the fleet agent's `writer-login` init container (`robotelos-migrate roles`, see "Login and wait steps" below). Unset
  or empty (a `secretKeyRef` to an empty key sets it empty), the intake's password makes that call fail before it changes any
  role, so an existing password stays. The intake's `wait-for-login` init container runs `robotelos-migrate wait` with the
  intake's URL in its environment. The intake's pod gets only the key `intake-url` of `releaseStore.databaseSecret`, never the
  owner's URL. The intake checks the login at start and refuses a superuser, a login that bypasses row level security, or one
  with more than its rights.
- An Ingress (`intake.ingress`: class `traefik`, host `intake.robotelos.localhost`, TLS from the Secret `robotelos-intake-tls`)
  on the path `/v1/intake` (`Exact`), with the annotations `traefik.ingress.kubernetes.io/router.entrypoints: websecure` and
  `traefik.ingress.kubernetes.io/router.tls: "true"`, so it binds only Traefik's `websecure` entry point.
- Network rules: the namespace-wide rule `robotelos-data-ingress` no longer selects the intake's pod, and `robotelos-intake-ingress`
  admits the intake port from the ingress controller's pods alone (`intake.ingress.controller`: namespace `traefik`, label
  `app.kubernetes.io/name: traefik`; Traefik's pods carry no component label; the chart ships no controller). An empty label
  map is refused: it would admit every pod of that namespace.
- Another controller: helm **merges** maps, so your `annotations` and `podLabels` keep the Traefik keys unless you set each of
  them to `null`. Without that, the Ingress keeps the Traefik annotations and the rule demands `app.kubernetes.io/name: traefik`
  as well as your label, so it admits no pod of your controller and the intake gets no traffic. For example:
  `annotations: {traefik.ingress.kubernetes.io/router.entrypoints: null, traefik.ingress.kubernetes.io/router.tls: null}` and
  `podLabels: {app.kubernetes.io/name: null, example.test/controller: other}`, with your own `className` and
  `controller.namespace`.

The chart renders no Secret. Create first, in the data namespace: the keys `intake-password` and `intake-url` (the login
`robotelos_fleet_intake` on `robotelos_data`) in `robotelos-release-db`; the Secret `robotelos-intake-key` with the key
`master-key` (a base64 32-byte key, mounted as a file); and the TLS Secret `robotelos-intake-tls`. `scripts/k8s-install.sh`
does none of this yet, and the kind clusters it creates have no ingress controller. The intake is for development only, so
another development cluster overrides class, annotations, host, TLS Secret and controller namespace and labels.

#### The intake behind Traefik on kind

The defaults (class `traefik`, the two annotations, namespace `traefik`, the label above) are for Traefik on a local kind
cluster, installed like this (Traefik chart 43.2.0, Traefik v3.8.1):

```sh
helm repo add traefik https://traefik.github.io/charts
helm install traefik traefik/traefik --version 43.2.0 -n traefik --create-namespace --set providers.kubernetesCRD.enabled=false --set 'providers.kubernetesIngress.namespaces={robotelos-data}' --set rbac.namespaced=false --set service.spec.type=ClusterIP --set ingressClass.name=traefik --set ingressClass.isDefaultClass=false
```

ingress-nginx, the earlier default, is archived upstream. On kind the intake is reached through
`kubectl port-forward svc/traefik` in the namespace `traefik`: the kind clusters map no ports 80 or 443, and kind cannot add
ports to a running cluster.

**The RBAC pitfall.** With `rbac.namespaced=true`, Traefik ignores every Ingress that sets `spec.ingressClassName`; the Traefik
chart's own `values.yaml` says so in its note on `rbac.namespaced` (chart 43.2.0: "Traefik cannot read `IngressClass`, so
Ingresses with `spec.ingressClassName` are ignored"). This chart requires `ingressClassName`, so the install uses
`rbac.namespaced=false`, a ClusterRole, and that ClusterRole lets Traefik read every Secret in the cluster. Narrow it by hand
after the install: remove the `secrets` rule from the ClusterRole `traefik-traefik` and add a Role and RoleBinding in
`robotelos-data` that let the ServiceAccount `traefik` in the namespace `traefik` get, list and watch Secrets there alone
(both names as `helm template` renders chart 43.2.0 with the install above). The narrowing relies on
`providers.kubernetesIngress.namespaces={robotelos-data}` in the install, which limits Traefik's Ingress provider to
`robotelos-data`; no check exercises the narrowing. This is outside Helm: an upgrade of Traefik resets the
ClusterRole, so narrow it again after each one. Even narrowed, Traefik still reads every Secret in `robotelos-data`, including
the intake's master key (`robotelos-intake-key`) and the owner keys of the release database (`robotelos-release-db`).

The upstream alternative, `rbac.namespaced=true` with `rbac.secretResourceNames` (Traefik reads only the named Secrets) and
the annotation `kubernetes.io/ingress.class: traefik` instead of a class, is blocked by the required `ingressClassName`. It is
an unproven follow-up and not built.

Evidence: this setup ran once, on 2026-12-11, on a local kind cluster (issue robotelos/robotelos#181, comments of
that day): the intake took a value with a grant, refused a replay, a tampered grant, no grant and an old grant, answered 503 with
unreachable keys, and the network rule admitted a pod labelled `app.kubernetes.io/name=traefik` in `traefik` and no other test
pod. No reviewer has accepted that run or its script, which is not in this repository. Not shown by it: whether Traefik logs
the `Authorization` header with access logs on (they were off), a run on Linux, the rule for port 8090 (below), and the login
of `robotelos_fleet_intake` over pgx beyond the intake's own use. Besides that
run, the chart is checked by `scripts/helm-check.sh` (`helm template`, `helm lint`, kubeconform), and the intake's login once
against a local PostgreSQL container.

Settings: `intake.fleetID` is the fleet's database id (a lower-case UUID), not the label `fleet`; there is no default.
`intake.fleetClass` is `nonprod` (dev and stg) or `prod`. `intake.issuer` is `robotelos-control`, what the control plane chart
signs with. The JWKS URL (`intake.jwksURL`) defaults to the control plane Service on its web port,
`http://robotelos-controlplane.<intake.controlPlaneNamespace>.svc:8090/.well-known/jwks.json`. That works only for a fleet in
the control plane's cluster: the prod kind cluster has no control plane Service, and a fleet elsewhere sets a URL it can reach.
The control plane chart admits that port from the intake's pod label when `intakeNamespace` is set (empty: no rule).

Limits (issue robotelos/robotelos#181; one run on kind, not accepted by a reviewer):

- **TLS ends at the ingress controller.** The hop from the controller to the intake's pod is cleartext inside the cluster; TLS
  to the pod is a later step. With the default annotations the Ingress binds only Traefik's `websecure` entry point, and in
  the run Traefik's `web` port answered 404 for the intake. A grant sent in plain HTTP has then already travelled in clear: a
  404 does not undo that.
- Whether the ingress controller logs the `Authorization` header (the grant) is **not verified**: access logs were off in the
  run. A grant is single use and lives at most 10 minutes.
- **"Only the intake's label" on port 8090 is not provable on kind as installed:** `webAPI.nodePortEnabled` defaults to true
  and opens 8090 to everyone, and `scripts/k8s-install.sh` does not turn it off.
- The network rules take effect only where the cluster's network plugin enforces NetworkPolicy. The intake's pod has no egress
  rule in this step.

Limits:

- **The split is reported, not served.** The gateway does not read releases yet, so no conversation reaches a candidate.
- The deviation from decision 3 of
  [ADR 0023](../../docs/adr/0023-agent-visibility-addressing-and-tenant-isolation.md) (a database of its own for releases) is
  closed: the gateway reads releases from `robotelos_data`, its own database; see the note of 2026-12-17 in
  [ADR 0013](../../docs/adr/0013-separate-control-plane-and-data-plane-databases.md).
- The database has no volume, and **the fleet agent does not restore it by itself**: after a restart of
  `robotelos-conversation-db`, restart the agent and, in nonprod, the gateway
  (`kubectl -n robotelos-data rollout restart deploy/robotelos-fleet-agent deploy/robotelos-gateway`). Observed on the nonprod
  kind cluster on 2026-11-29: six minutes after the database pod was deleted (past the agent's 5-minute resync),
  `robotelos_data` and the writer login were still missing, the agent had logged nothing, and the control plane still
  showed the earlier rollouts as `Ready`, which was no longer true. A new rollout in that state was `Degraded`
  (`password authentication failed for user "robotelos_release_writer_login"`). After the agent's restart its init
  containers recreated the database and it published every release again, including a canary's candidate at 20 percent.

## Claude and other MCP clients

The chart runs the management MCP server at `https://127.0.0.1:8791/mcp` (`ROBOTELOS_MCP_PORT`). Its certificate is the
installation's own, so the client has to be given its CA, which the install script writes to
`.k8s-install/mcp-ca.crt`. For Claude Code, set `NODE_EXTRA_CA_CERTS` to that file before starting it, then

```text
claude mcp add --transport http robotelos https://127.0.0.1:8791/mcp
# in Claude Code: /mcp, then sign in to robotelos
```

The development realm lets a client register itself from this machine (redirect addresses on `localhost` and
`127.0.0.1` only). Through the MCP server such a client can only read (`mcp:read`) until an administrator gives it
`mcp:write` in Keycloak. **That limit is not a security boundary:** only the MCP server checks these scopes. The
client's token also carries the audience of the Control API, which does not check them, so a client you have
consented to can change anything you can by calling the Control API (port 8444) itself. Consent only to clients you
trust with your account. The platform page for MCP clients is not set up by the chart. A real installation sets up
its identity provider with `scripts/keycloak-mcp-clients.ps1` or the equivalent, and gives the MCP server its own
certificate and `mcp.publicURL`.

## Independent application images

Both charts name every image they own through one helper and one `image` block, with one image per binary
(`robotelos-control-plane`, `robotelos-mcp-server`, `robotelos-migrate`, `robotelos-data-plane`,
`robotelos-fleet-agent`, `robotelos-operator`, `robotelos-ui`). `image.registry` (default `ghcr.io/robotelos`) moves all
of them, for example to a mirror. `image.tag` is the tag of all of them; empty, it is the chart's `appVersion` with `+`
replaced by `-`. Each component (`image.dataPlane`, `image.fleetAgent`, `image.operator`, `image.migrate` in the data chart;
`image.controlPlane`, `image.mcpServer`, `image.migrate` and `image.ui` in the control chart) may set `repository`, a `tag`
that wins over `image.tag`, or a `digest` that wins over both (`<registry>/<repository>@<digest>`). `imagePullSecrets` lists
the registry Secrets of every pod. The old keys `images.runtime`, `images.controlPlane`, `images.ui`, `images.operator`,
`images.fleetAgent`, `mcp.image`, `gateway.image` and `engine.image` are gone. The third-party images (`images.postgres`,
`keycloak.image`, `profiling.image`) and `images.pullPolicy` stay.

The release images have a fixed entrypoint, so no pod sets a `command` for them. The data plane image runs the role that
`ROBOTELOS_DATAPLANE_ROLES` names, and the migrate init containers set `ROBOTELOS_MIGRATIONS_DIR` explicitly.
`make release-snapshot` builds the images locally for the kind installation.

The Data Plane binary can run the Gateway and Engine in separate Deployments, both from `image.dataPlane`. Enable the Engine with `engine.enabled=true` and supply its
settings through `engine.envFrom`. For a Gateway with externally provisioned
backing services, set `gateway.enabled=true`, `gateway.externalConfig=true` and
`gateway.envFrom`. Both roles accept `volumes` and `volumeMounts` for file-based
settings. HTTP listens on 8787. Set `gateway.grpcEnabled=true` to enable gRPC on
8788 for callers within the data namespace.

## Tests

| Command | What it checks | Needs a cluster |
|---|---|---|
| `make helm-check` | lint, kubeconform on what the charts render, the separation of the two charts, the CRD and realm copies | no |
| `scripts/k8s-install.sh verify` | the installation: namespaces, availability, both fleets connected, the network policy | yes |
| `make test-k8s-install` | the above, then Go tests (`runtime/controlplane/internal/e2e/k8s_install_test.go`) that sign in through Keycloak and the UI, create a model, an agent and a version, apply a rollout and wait until the fleet reports it, then Playwright tests (`ui/e2e/install`) that go the way a person goes: sign in at the start page, land on the Deployments board, open the Members page, create a Project from the project selector | yes |

If the Playwright browser of your machine is not the build this version asks for, set `PLAYWRIGHT_CHROMIUM_EXECUTABLE` to an installed Chromium instead of downloading one.

The Go tests leave the model and agent they create in the development account; `make k8s-install-down` removes everything.

## What `verify` checks

- both charts lint, and the chart's CRD is the operator's CRD;
- the data plane namespace of each cluster holds no control plane workload, the prod cluster has no control plane
  namespace, and the control plane namespace holds no operator, agent or fleet credential;
- every deployment is available;
- where the engine is installed: it is ready, `svc_engine_role` is no superuser and does not bypass row level security,
  its pod passes the profiling checks below (positive control: port 8790) and Pyroscope holds its profile;
- each fleet agent publishes into `robotelos_data`, with a login that is no superuser and does not bypass row level
  security (prod is checked this way only: a canary there needs a promotion, which no check makes);
- both fleets have opened a session with the control plane (the agent in the prod cluster reached the nonprod cluster);
- a pod in `robotelos-data` cannot reach the database in `robotelos-control`;
- the gateway, control plane and fleet agent pods are Ready with their profiling sidecars; a neutral pod reaches the
  gateway's port 8787 and the control plane's port 8090 but not their pprof (6060) or sidecar server (12345), nor these
  two ports of the fleet agent's pod (which listens on no port, so no positive control of that pod exists); Pyroscope
  holds a goroutine profile of each of the three taken since the check began (asked through Grafana, waiting up to
  90 s); a pod that sends no profiles cannot reach Pyroscope (4040);
- Grafana is available; pods in `robotelos-control` and `robotelos-data` cannot reach it, through its service or the node
  port, and an unrelated pod cannot send it telemetry.

## Installing for real

The development parts are off by switches: `--set database.dev=false --set keycloak.dev=false`, then give the
connections in a secret (`database.existingSecret`, keys `owner-url`, `web-url`, `control-url`, `fleet-url`) and set
`oidc.issuer`, `oidc.clientId`, `oidc.clientSecret` and `oidc.redirectURL`. Expose the fleet coordinator (port 8443 of the
`robotelos-controlplane` service) and the UI through your own load balancer or ingress, and list the coordinator's names in
`fleetEndpoint.hosts` so that the certificate is valid for them.

Also set `--set secretStore.dev=false`. The file store for credentials is for development only; with it off, storing
credentials (a model's API key) through the Control API is not available.

Set `--set webAPI.nodePortEnabled=false` too (the chart refuses to render otherwise), give the Control API your certificate
(`controlAPI.existingTLSSecret`) and expose its service `robotelos-control-api` through a load balancer that passes
TLS through.

## Limits

- The checks run on kind only and are not part of CI.
- The development database keeps its data in the pod; a restart empties it. The development Keycloak is `start-dev`.
- The data plane chart installs the operator and the agent. A fleet's runtime pools (and so the stub or real runtime
  pods) are declared in the control plane and appear when the control plane has them for that fleet.
- The gateway and the engine of the charts are for development: they run on the data plane's development PostgreSQL only.
- Both charts set `terminationGracePeriodSeconds` (control plane 45 s, data plane 60 s) above the bounded shutdown of
  their roles; the budget per role is in [lock-and-shutdown-audit.md](../../docs/architecture/lock-and-shutdown-audit.md).
  It was checked by rendering the charts, not by terminating pods on a cluster.
- The control plane chart passes its shutdown bounds (`shutdown.*` in `values.yaml`) to the process, which refuses to
  start when the longest role, the telemetry flush and a fixed 10 s margin exceed the grace period. Default budget:
  accounts `readinessDelay` + 10 + 8 + 5 = 26 s, fleets 10 + 10 + 5 = 25 s, telemetry 5 s, margin 10 s: 41 of 45 s.
  `scripts/helm-check.sh` computes it from the rendered env vars.
- The data plane chart passes the engine's shutdown bounds (`shutdown.runTimeout` 10s, `releaseTimeout` 5s,
  `healthTimeout` 5s, `progressTimeout` 20s, `closeTimeout` 5s as `ROBOTELOS_ENGINE_SHUTDOWN_*_TIMEOUT`), the data-plane
  telemetry flush `telemetry.shutdownTimeout` 5s (`ROBOTELOS_DATAPLANE_SHUTDOWN_TELEMETRY_TIMEOUT`) and
  `terminationGracePeriodSeconds` to the engine in both modes (its own env and `engine.envFrom`; the chart's env wins over
  the same name in the referenced Secret or ConfigMap). The engine refuses to start when the five bounds +
  telemetry + a fixed 10 s margin exceed the grace period: exactly 60 of 60 s by default. An answer that arrived is
  recorded for half the run bound after the signal; a pass that outlives run + release is left running, logged as
  `engine run`, and the engine exits 1 without closing its pools (the bounded wait is tested; the role's wiring of it is
  read, not tested).
  `scripts/helm-check.sh` computes it from both rendered engine Deployments. The engine's `/readyz` answers 503 as soon
  as it is asked to stop; it has no drain pause, because nothing sends it requests.
- The data plane chart always passes `terminationGracePeriodSeconds` to the gateway (Deployment and, with
  `gateway.replicas` above 1, StatefulSet; also with `gateway.externalConfig`). `gateway.shutdown.drainTimeout`,
  `serverTimeout` and `closeTimeout` are empty by default and then not rendered, so a value from `gateway.envFrom` applies,
  else the code defaults (drain 30 s, server 5 s, close 5 s); when set they become `ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT`,
  `..._SERVER_TIMEOUT` and `..._CLOSE_TIMEOUT` and win over `envFrom`. A set bound must be at least 100 ms: `0` is
  refused at start (exit 2), it does not select the default. `telemetry.shutdownTimeout` is rendered unless
  `gateway.externalConfig`. The gateway refuses to start when drain + server + close + telemetry + a fixed 15 s margin
  exceed the grace period: exactly 60 of 60 s by default, so a drain above 30 s needs a larger
  grace period (breaking for a drain set that high). `scripts/helm-check.sh` computes it from the rendered gateway.
- `shutdown.readinessDelay` (`ROBOTELOS_SHUTDOWN_READINESS_DELAY`, default `3s`, `0` turns it off) is a drain pause of
  the accounts role: from SIGTERM it answers `/readyz` with 503 and keeps serving for that long, then its HTTP Shutdown
  starts. Go's `http.Server` drops a request it reads after Shutdown starts, so the pause gives probes and load
  balancers a window to see the 503 while requests still succeed. It counts for the accounts budget only. The kubelet's
  readiness probe runs every 10 s by default, so a 3 s window is often not seen by the probe; it narrows the gap rather
  than closing it.

## Gateway replicas and SSE

The UI and external clients can use the regular gateway Service or an
ingress that forwards its stream and RPC paths. With multiple gateway
replicas, the chart uses a StatefulSet and a headless peer Service. The
gateway routes an RPC that lands on another pod to the pod that owns the
stream. This uses cluster-local HTTP with the same gateway authentication on
both hops. Keep the peer Service on a trusted network and configure
`gateway.clusterDomain` if the cluster uses a different DNS suffix.

For an existing single-replica Deployment, schedule a short connection
interruption when switching workload types.

1. In the data namespace, scale the old workload to zero with
   `kubectl scale deployment/robotelos-gateway --replicas=0`. Wait for its
   pods to terminate and leave the gateway Service.
2. Upgrade the Helm release with the new replica count. Wait for
   `kubectl rollout status statefulset/robotelos-gateway` before checking
   an SSE session through the regular Service.
3. For rollback to a Deployment, drain the StatefulSet by scaling it to
   zero before applying the previous release. Keep
   `gateway.ssePeerRouting=true` when scaling a routed StatefulSet to one
   replica without changing workload type.

After a pod is replaced, clients open a new stream and resume from their
applied cursor. Commands retried with the same ID and payload recover
their original receipts.
