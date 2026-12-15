<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# Runtime pool operator

The operator manages **shared runtime pools** in a fleet's cluster. Its Kubernetes dependencies
are confined to the operator and fleet projection adapter within the root Go module. Build the
executables from the repository root with `make binary-robotelos-operator binary-robotelos-fleet-agent`.

| Piece | Path | Role |
|---|---|---|
| CRD `AgentRuntimePool` (`runtime.robotelos.io/v1alpha1`) | `api/v1alpha1`, `config/crd` | Infrastructure intent only: image, replicas, resources, placement, and where the intent came from (`sourceUID`, `sourceGeneration`, `sourceDigest`). |
| Operator | `internal/controller`, `app/operator` | Reconciles one Deployment, one Service and, if min != max, one HorizontalPodAutoscaler per pool. Writes the pool's **status** only. |
| Projector | `projector` | Implements `fleet.Infra` for the fleet agent: the **single writer of the pool spec**. |
| RBAC | `config/rbac` | Namespace-scoped; the operator has no access to secrets, pods or other namespaces. |

## Who owns what

- The control plane's PostgreSQL is authoritative for pool intent. The fleet agent receives it in its
  snapshot and hands it to the projector. Kubernetes never writes back to PostgreSQL desired state.
- **Spec: one writer, the projector.** It creates a pool for each pool in the snapshot, reverts an
  out-of-band edit of the spec on the next call, and deletes only pools it created (label
  `robotelos.io/managed-by=fleet-agent`), and only when the snapshot drops the pool or marks it `DELETING`.
  It refuses to take over a pool of the same name that it did not create.
- **Status: one writer, the operator.** `Observe` reports the operator's `observedSourceGeneration`, capped
  at the desired generation, so a pool the operator has not looked at counts as generation 0.
- The operator controls its children through owner references and refuses to adopt an object that
  exists without it. Children are removed only when the pool resource is deleted (finalizer).
- **No workload per agent.** The operator never sees an agent, a release or an account. Changing a release
  changes nothing in Kubernetes. `PoolReady` means replicas are ready; it says nothing about which
  releases a pool serves.

## Fleet agent configuration

The fleet agent reads `ROBOTELOS_FLEET_*` from the environment. For a local run,
`ROBOTELOS_FLEET_CONFIG_FILE` can point to a single YAML document with the same
setting names as flat keys. Nonempty environment values override YAML.
For example, `ROBOTELOS_FLEET_CACHE_DIR: ./fleet-cache` sets the cache directory.
Provide enrollment credentials and database URLs through
`ROBOTELOS_FLEET_CREDENTIAL_FILE` and `ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE`.
Relative paths resolve from the working directory.

Booleans (ADR 0047, decision 1; issue #482): `ROBOTELOS_FLEET_INSECURE` (default `false`) and
`ROBOTELOS_FLEET_PROJECT_POOLS` (default `true`) are read with Go's `strconv.ParseBool` after surrounding spaces
are trimmed: `1`, `t`, `T`, `TRUE`, `true`, `True` and `0`, `f`, `F`, `FALSE`, `false`, `False`. Unset, empty or
only spaces keeps the default. Any other value, such as `yes`, `on` or `TRUE1`, stops the start with exit status 2
and names the variable. Changed by #482: before, only the exact `true` (`INSECURE`) or `false` (`PROJECT_POOLS`)
took effect and everything else was ignored, so `1` and `TRUE` now switch plaintext on and `0` and `FALSE` now skip
the pools. `ROBOTELOS_FLEET_INSECURE` is still allowed only for a loopback coordinator, whatever the spelling.

Secret revocations (slice 3b): `ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE` names a file with a `postgres://` URL of
the fleet's data database as a login of its own, `robotelos_fleet_revoker` (`NOSUPERUSER NOBYPASSRLS IN ROLE
robotelos_secret_revoker`), not the release writer's login. At start the agent refuses a login that is a superuser,
bypasses row-level security or cannot use `robotelos_secret_revoker`, as `session_user` or `current_user`. It writes
each revocation of its snapshot and reports it `APPLIED` only after a confirmed write; a failed write, or one whose
outcome is unknown, is retried with backoff and reported `UNRESOLVED`. Without the variable the agent writes nothing
and reports every revocation `UNRESOLVED`.

## Tests

```sh
cd operator
go test ./...                                  # fake client: controller, projector, config
export KUBEBUILDER_ASSETS="$(go run sigs.k8s.io/controller-runtime/tools/setup-envtest@latest use -p path)"
go test -tags envtest ./envtest                # real kube-apiserver and etcd (skipped when unset)
go test -run xxx -fuzz FuzzSpecFromPool ./projector
go test -run xxx -bench . ./projector
```

### Local Kubernetes tests: quick start

You need Docker, `go`, `kind` and `kubectl`; the chaos tests also need `helm`. On macOS: `brew install kind kubectl helm`. Nothing is
installed for you, and the script says which tool is missing. From the repository root:

```sh
make test-k8s-envtest    # a real kube-apiserver and etcd, no nodes; downloads the binaries once; about 10 s
make test-k8s-e2e        # creates the two kind clusters if they are missing, then runs the kind tests
make test-k8s-chaos      # the same clusters, plus Chaos Mesh in robotelos-nonprod, then the chaos test
make k8s-e2e-down        # delete both clusters (this also removes Chaos Mesh)
```

| Command | What it does | Time (a laptop) |
|---|---|---|
| `make k8s-e2e-up` | creates `robotelos-nonprod` (dev and stg) and `robotelos-prod` (prod), builds and loads the operator, stub runtime and fleet agent images, installs the CRD, RBAC and operator in each | about 1.5 minutes the first time, seconds after |
| `make k8s-chaos-up` | the above, plus Chaos Mesh 2.8.8 from its official chart into `robotelos-nonprod` | about 1 more minute |
| `make test-k8s-e2e` | the kind journey (dev to prod across the two clusters) and the single-cluster tests | about 2 minutes; the journey alone about 30 s |
| `make test-k8s-chaos` | partition, delay and loss, agent pod kill, operator pod kill, with the agent as a pod | about 1 minute |

The clusters are kept between runs, so the second run is quick; `scripts/k8s-e2e.sh up` is safe to repeat and also refreshes the images
after a code change. The control plane, PostgreSQL (a container) and the data databases run in the test process on the host. The tests
accept only `kind-` contexts, so they cannot touch another cluster that `kubectl` points at. They and the script always name the context
they use, and the script puts your current context back after creating a cluster (`kind create cluster` would otherwise switch it).

`test-k8s-e2e` builds the operator and a stub runtime image (`test/stubruntime`, which only answers the probes), loads them into both
clusters, and runs `TestKind*` in `runtime/controlplane/internal/e2e`. The prod fleet's agent binary there runs over the WebSocket
fallback (`ROBOTELOS_FLEET_TRANSPORT=ws`, `ROBOTELOS_FLEET_URL`), the nonprod one over gRPC.

**Limits of the setup.** The chaos test reaches the host from a pod as `host.docker.internal`, which Docker Desktop (macOS, Windows)
provides; on Linux with Docker Engine the name does not exist in a kind pod and the test needs a host-gateway mapping that is not set up
yet. Chaos Mesh is installed in the nonprod cluster only. Two clusters need a few GB of memory and disk; if Docker reports I/O errors, check
the free disk space first. The kind and chaos suites are not run in CI yet.

## Known limits

- The fake-client tests cannot show real API defaulting; the envtest tests do (an unchanged pool is not
  rewritten). envtest has no kube-controller-manager: no pod starts, so readiness is only tested with the
  fake client, and owner-reference garbage collection is not exercised (the finalizer is).
- No admission webhook yet: the spec is validated by the CRD schema, the projector and the operator, not by a
  webhook that would reject writes by anyone but the projector. RBAC is the boundary today.
- No CRD versioning or conversion; `v1alpha1` only. Image pull secrets, pod security profiles, network
  policy and PodDisruptionBudgets are not managed.
- A pool at `minReplicas: 0` has an autoscaler that never goes below 1.
- The fleet-agent binary that wires the projector to a coordinator is not in this module yet.
