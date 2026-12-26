---
title: "Requirements and support"
description: "What you need to run Robotelos, and what has been tested on which platform."
weight: 1
---

Check this page before the [Quickstart](/docs/getting-started/quickstart/). It lists what each way of using Robotelos needs, and says plainly what the project tests and what it does not.

## What you need

| To do this | You need |
|---|---|
| Run the local instance with `robotelos dev` | A running Docker engine, and Go 1.27 when you build from source. `robotelos dev doctor` checks the machine. To run published binaries instead, see [Install from published artifacts](/docs/getting-started/install/) |
| Build from source | The Go toolchain pinned in `go.mod`, currently `go1.27.5`. Go 1.21 or newer downloads the pinned toolchain itself while `GOTOOLCHAIN` is at its default |
| Run the gateway yourself | PostgreSQL, two database roles (an application role and a worker role) and a token file. See [Run the gateway](/docs/deploy/run-the-gateway/) |
| Install on Kubernetes | Docker, `kind`, `kubectl` and `helm` for the guided two-cluster trial; a Kubernetes cluster, an OIDC provider and PostgreSQL for your own installation. See [Fleets](/docs/concepts/fleets/) |
| Work on the console or the documentation | Node.js, and Hugo with Dart Sass for this site. See [Contribute](/docs/project/contributing/) |

## Ports

The local instance and a gateway use these ports by default:

| Port | Used for |
|---|---|
| `8787` | HTTP: Server-Sent Events, WebSocket, `/healthz` and `/readyz` |
| `8788` | gRPC (set `ROBOTELOS_GATEWAY_GRPC_ADDR=off` to disable it) |

## What is tested

| Area | Tested with | Notes |
|---|---|---|
| Build, unit and integration tests | Linux (Ubuntu) in CI, Go 1.27.5 | The only operating system in the CI matrix |
| macOS and Windows | Used by maintainers, not in CI | The Quickstart gives the Windows commands. Treat a failure there as a bug and report it |
| PostgreSQL | 17.6 in the integration tests; 16 in the `robotelos dev` container | The gateway needs row level security and checks it at startup |
| Kubernetes | `kind` clusters in the install and outage tests | No support matrix of Kubernetes versions exists yet |
| Agent Substrate hosting | Not verified on a live cluster | Treat it as experimental |

If your platform is not in this table, it may work, but nobody has checked it.

## Next steps

- [Quickstart](/docs/getting-started/quickstart/)
- [Production notes](/docs/getting-started/production-notes/) before you expose an instance to other people
- [Troubleshooting](/docs/troubleshooting/common-problems/) if `robotelos dev doctor` reports a problem
