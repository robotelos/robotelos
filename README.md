<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/static/design/brand/logo-wordmark-dark.svg">
    <img src="site/static/design/brand/logo-wordmark-light.svg" alt="robotelos" width="260">
  </picture>
  <br>
  <img src="design/robotelos/mascot-source/welcome.png" alt="The Robotelos Gopher waving" width="160">
</p>

# Robotelos

**Engineering purposeful autonomy.**

[![ci](https://github.com/robotelos/robotelos/actions/workflows/ci.yml/badge.svg)](https://github.com/robotelos/robotelos/actions/workflows/ci.yml)
[![codecov](https://codecov.io/gh/robotelos/robotelos/graph/badge.svg)](https://codecov.io/gh/robotelos/robotelos)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/robotelos/robotelos/badge)](https://scorecard.dev/viewer/?uri=github.com/robotelos/robotelos)
[![OpenSSF Best Practices](https://www.bestpractices.dev/projects/17663/badge)](https://www.bestpractices.dev/projects/17663)

Robotelos enables organizations to build, deploy, manage and operate AI agents that pursue goals, adapt to changing circumstances and reliably achieve meaningful outcomes.

The vision is an open-source, infrastructure-independent platform for the entire agent lifecycle: development, evaluation, deployment, operation and continuous improvement. Agents are not just stateless chatbots. They can pursue durable goals, carry ongoing responsibilities and respond proactively to authorized events and schedules, even when no user is connected.

Inspired by autonomous robotics, Robotelos combines AI reasoning with deterministic software: semantic capabilities, hierarchical task planning, reactive execution and evidence-based outcome verification. Models help understand intent and handle uncertainty; software controls what may run, when it may run and how results are recorded.

A unified Control Plane and distributed Data Planes let organizations retain control of their agents, data, models, capabilities and customer experiences. Kubernetes is a supported deployment option, not the domain model or a required foundation for every workload. The target spans cloud, on-premises, edge and standalone environments.

Native multimodal interaction connects text, real-time voice, files and artifacts, and interactive generative UI across devices and channels. The work, its authority and its progress persist independently of any client or process.

The platform has two parts:

- The **Control Plane** manages accounts, agent definitions, models, capabilities, releases, fleets, rollouts and lifecycle policy.
- The **Data Plane** handles durable execution, orchestration, interactions and authorized effects.

Robotelos is a platform, not just an agent SDK or library. Application developers should be able to focus on domain capabilities rather than writing retry loops, state persistence and channel-specific chat backends. The Go SDKs are one way to build agents and clients.

The name joins **robotics**, the architectural inspiration, with **telos** (τέλος), the Greek idea of a goal or purpose. The initial focus is durable conversational agents; proactive concerns, broader multimodal interaction and portable fleet hosting are target directions, not claims of feature parity today. See the [vision](https://robotelos.dev/docs/project/vision/) and [status](https://robotelos.dev/docs/overview/status/).

## Open source, and yours to host

Robotelos is Apache-2.0 software. You can run the whole platform yourself, and an enterprise can host it on its own infrastructure, on premises or in a private cloud, without a vendor-operated service in the path.

- **Your infrastructure.** The Control Plane, the Data Plane and the gateway are Go services. They need PostgreSQL, an OpenID Connect identity provider (the development stack uses Keycloak) and, for the current Kubernetes fleet deployment path, a Kubernetes cluster. Local development runs without a Kubernetes cluster; broader non-Kubernetes managed deployment is a target. [`deploy/`](deploy) holds the images, manifests and the Helm chart.
- **Your data.** Accounts, agents, conversations and the execution ledger live in your PostgreSQL databases. The Control Plane and the Data Plane use separate databases, and row level security isolates accounts from each other.
- **Your credentials.** Secrets are references. Values go through a one-time secret intake into your secret store and stay out of releases, logs and browser bundles.
- **Your models and tools.** Model providers and MCP servers are registered per account, so an organization decides which ones its agents may reach.
- **No lock-in.** The contracts are open: the Harness contract (protobuf), the Control API and the Robotelos Conversation Protocol. Execution hosts and transports are replaceable.

Which of this is built today, and which is a plan, is stated on the [status page](https://robotelos.dev/docs/overview/status/).

The project is under active development. Some areas are prototypes or plans, and the repository does not yet describe a complete, supported production installation. The [documentation](https://robotelos.dev/docs/) distinguishes implemented behavior from target designs and historical notes.

## What the platform provides

- **Goal-driven work.** Goals currently originate from conversations; authorized event and schedule activation and standing concerns are target capabilities. The system plans tasks and records goals, tasks, runs, operations, capabilities, and effects as structured state.
- **Durable progress.** PostgreSQL stores the execution ledger and dispatch intent so work can resume after process restarts. External effects use stable identities and explicit unknown outcomes where certainty is not available.
- **Connected multimodal interactions.** The Robotelos Conversation Protocol supports real time interaction and a client model that can be used across transports.
- **Several ways to build and use agents.** Around the platform, the repository includes Go authoring and execution SDKs, a command line interface, a web application, an MCP server, and a desktop protocol console.
- **Kubernetes fleet management.** An operator and fleet agent reconcile desired state for connected clusters. The integration is still evolving and should be treated according to the maturity notes in the documentation. [How it works](#how-robotelos-runs-a-fleet-of-runtimes).

<p align="center">
  <img src="design/robotelos/robotelos-layers.svg" alt="Robotelos taken apart into five layers: your infrastructure, the durable engine, goals and tasks, the conversation gateway, and clients" width="560">
</p>

The diagram shows the layers of one platform, from your infrastructure at the bottom to the clients at the top.

See the [architecture](https://robotelos.dev/docs/concepts/architecture/) and the [status page](https://robotelos.dev/docs/overview/status/) for what is implemented today, the [roadmap](https://robotelos.dev/docs/project/roadmap/) for project direction, and the [GitHub roadmap project](https://github.com/orgs/robotelos/projects/1/views/5) for issue-level planning.

## How Robotelos runs a fleet of runtimes

The Control Plane holds the desired state: agents, versions, deployments, and fleets. Each Kubernetes cluster runs a **fleet agent** that **pulls** that state. The Control Plane never connects into a cluster, so clusters can sit behind a firewall and the Control Plane holds no credentials for them.

<p align="center">
  <img src="design/robotelos/robotelos-fleet.svg" alt="The Control Plane records a deployment. In each cluster, a fleet agent pulls it, applies it to the cluster's data database, and projects a pool of runtimes that the operator runs. The agent reports back." width="780">
</p>

1. **Record.** A deployment puts one published agent version into one environment (`dev`, `stg` or `prod`). The Control Plane writes it to PostgreSQL with the next generation number, so deployments to one environment are always ordered.
2. **Pull.** The fleet for that environment sees its revision change, and its agent pulls a snapshot.
3. **Apply.** The agent compiles the release into the fleet's own data database, where releases are append-only. It projects runtime pools to Kubernetes resources, and the operator turns each pool into a Deployment, Service, and autoscaler. The Data Plane reads only from that database.
4. **Report.** The agent reports which generation it applied and how ready each pool is, so a fleet that is behind or silent is visible.

Each fleet converges on its own. A cluster that loses the network keeps serving its current release and catches up when the network returns, and a slow production cluster never blocks development.

Fleet sync is still evolving: releases reach every fleet, verified by digest, and serving them on running gateways comes next. For the details, visit [robotelos.dev](https://robotelos.dev).

## From a message to a goal, a plan, and a running tree

A conversation is more than a stream of prompts. Robotelos borrows three parts from robotics: a mission, a route, and a control loop. Together they turn what a person says into work that runs in a predictable order.

<p align="center">
  <img src="design/robotelos/robotelos-goals.svg" alt="A person's message reaches the goal manager, then the task planner, then the behavior tree, which runs single operations. A language model proposes the plan and code validates it. A blocked step returns to the planner for a planned fallback." width="780">
</p>

- The **Goal Manager** is mission control. It infers a goal from the person's messages and keeps track of what should become true, which constraints apply, and when the goal is done. A goal is intended to outlive a channel or execution process.
- The **Task Planner** is the route planner. It breaks a goal into sub-goals, tasks, and single operations, works out which steps depend on others, and chooses the skills each step needs. A language model proposes the plan, and code validates and compiles it.
- The **Behavior Tree** is the control loop. It runs the steps in order, checks conditions as it goes, and switches to a planned fallback when a step is blocked. It reacts to change without starting the whole plan again.

A model that decides every step is hard to predict, hard to stop, and hard to audit. Here the model understands the request and proposes plans, while the rules for what runs, and when, stay explicit. A goal that is only exploring cannot change anything; consequential actions are governed by policy and require the person's approval where applicable.

This part is still experimental: the model proposes plans of up to three steps today. See [goals, tasks and planning](https://robotelos.dev/docs/concepts/goals-and-planning/) for a worked example.

## One conversation, many clients

A person rarely uses one device. They may read a conversation on a laptop, answer an approval on a phone, and keep a terminal open on a server. The Robotelos Conversation Protocol (RoboCoP) keeps every one of those clients on the same conversation, in the same order.

<p align="center">
  <img src="design/robotelos/robotelos-sync.svg" alt="A phone sends a command to the gateway, which appends events to the journal. Every client follows the same ordered stream. The phone and laptop render an approval as a generative UI surface, and the terminal shows its text fallback." width="780">
</p>

- **One journal.** Every change is written once, as an event with the next position in the journal. Each client reduces the events it has seen to its own view, so two clients at the same position show the same conversation.
- **Commands and receipts.** A client sends a command with an ID it generated. The server decides, appends the events, and returns a receipt. Every subscribed client then receives the same events in order. Retrying a command with the same ID applies it once.
- **Resume after offline.** Each client keeps a cursor, so reconnecting needs no special sync step. See below.
- **Approvals from any device.** The first valid answer is recorded. A late answer from a second device is refused as `STALE`, and its view updates to show the recorded answer.
- **Generative UI.** An approval request can be rendered as an [A2UI](https://a2ui.org) v1.0 surface, with a plain text fallback. A rich client shows buttons, and a terminal still shows the question and can answer it. Today this covers approvals.

### When a device reconnects

Phones sleep, laptops close, and trains go through tunnels. Robotelos treats reconnecting as the normal path, not as a special case.

<p align="center">
  <img src="design/robotelos/robotelos-reconnect.svg" alt="A laptop applied journal positions up to 47 and went offline. On reconnect it subscribes from cursor 47. If the cursor is still in the journal, the server sends frames 48 to 53 and the client is up to date. If the log was trimmed, the server sends resnapshot_required, the client discards its view, subscribes without a cursor, and receives a snapshot at 53 followed by live frames." width="780">
</p>

1. **Keep a cursor.** A client stores the cursor of the last frame it applied.
2. **Subscribe from it.** After a reconnect, the client subscribes from that cursor. The server sends exactly the missed frames, in order, and marks `up_to_date` when the client has caught up. Live frames then continue on the same stream.
3. **Start over if the cursor is too old.** If the server can no longer serve the cursor because the log was trimmed, it sends `resnapshot_required`. The client discards its view of that conversation, subscribes without a cursor, receives a snapshot, and continues from there.
4. **Fall behind safely.** A client that cannot keep up while reading does not lose events. It resumes from its checkpoint.

Because every frame carries its own cursor, a client never skips a position or applies one twice, and there is no merge logic to write. The Go SDK does this for you in `client.Follow`.

For more detail, see [multiple clients](https://robotelos.dev/docs/concepts/multi-client/) and [approvals](https://robotelos.dev/docs/concepts/approvals/).

## Install the CLI

> **Not available yet.** This section describes a release that does not exist: `v0.1.0` is not published, so the commands below fail until it is. The installers (`scripts/install.sh`, `scripts/install.ps1`) are covered by tests against local test releases, not by a real release. The macOS and Windows paths are UNVERIFIED in CI, and so are the release downloads, because no real release exists.

Linux and macOS:

```sh
curl --proto '=https' --tlsv1.2 -fsSL https://github.com/robotelos/robotelos/releases/latest/download/install.sh | sh
# a specific version, a pre-release too:
curl --proto '=https' --tlsv1.2 -fsSL https://github.com/robotelos/robotelos/releases/latest/download/install.sh | sh -s -- --version 0.1.0-rc.1
```

Windows (PowerShell):

```powershell
irm https://github.com/robotelos/robotelos/releases/latest/download/install.ps1 | iex
# a specific version:
& ([scriptblock]::Create((irm https://github.com/robotelos/robotelos/releases/latest/download/install.ps1))) -Version 0.1.0-rc.1
```

To install the developer tools too, add `--tools` (`sh -s -- --tools`) or `-Tools` (the scriptblock form above with `-Tools`). The installer then puts four programs in the directory: `robotelos`, `robotelos-arc` (checks the specification and keeps issue plans), `robotelos-chat` (terminal chat client) and `robotelos-mcpmock` (mock MCP server), `.exe` on Windows, from the CLI archive and `robotelos-tools_<version>_<os>_<arch>`. With the option `cosign` is required: without it the installer stops before it downloads or writes anything. It checks both archives (checksum, signature, every entry) before it changes the directory, and puts the previous files back if replacing or checking any of the four fails. This works from the first published release on; a release without a tools archive is refused with an error that names its version. Without the option nothing changes: only `robotelos` is installed.

The load test tool `robotelos-load` is a developer tool. It is not installed by the installers. Download `robotelos-load_<version>_<os>_<arch>` (tar.gz, zip for Windows) from the release page and check it against `checksums.txt` as above.

The installers put `robotelos` in `~/.local/bin` (Linux, macOS) or `%LOCALAPPDATA%\robotelos\bin` (Windows). They need no `sudo` and edit no shell profile, so add that directory to your `PATH` if it is not there.

What the installer verifies:

- **sha256, always.** It compares the archive with its entry in `checksums.txt` and installs nothing on a mismatch.
- **The signature, when `cosign` is installed.** It runs `cosign verify-blob` on `checksums.txt` with the release's signature bundle and fails the install if that check fails. Without `cosign` it prints a warning that the signature was skipped and continues; the checksum is still enforced. With `--tools` / `-Tools` the signature check is required.

The installer does not verify itself. Running `curl | sh` trusts what the download returns, over HTTPS. To check first, download the installer, the checksums and the signature, verify them, and only then run it:

```sh
base=https://github.com/robotelos/robotelos/releases/latest/download
curl --proto '=https' --tlsv1.2 -fsSLO "$base/install.sh" -O "$base/checksums.txt" -O "$base/checksums.txt.sigstore.json"
cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github.com/robotelos/robotelos/\.github/workflows/release\.yml@refs/(heads/main|tags/v.+)$' \
  checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -   # on macOS: ... | shasum -a 256 -c -
sh install.sh
```

The signed `checksums.txt` lists the installers and the archives, so the `sha256sum` line checks `install.sh` against the signature. The installer then verifies the archive the same way. `latest` resolves to a stable release only: to install a pre-release, pass its version as shown above. While only a pre-release exists, `releases/latest/download` has nothing to serve, so fetch the installer from `releases/download/v0.1.0-rc.1/` instead (the same file names).

## Try a snapshot

After a merge to `main`, snapshot images and Helm charts are published to GHCR and are readable without a login. A snapshot is not a release: its version starts with `0.0.0-dev`, for example `0.0.0-dev.66+40b7c85`. The newest one is the newest tag of the package `charts/robotelos-control` under the organization's Packages on GitHub (the registry writes `+` as `_`; Helm accepts the `+` form).

```sh
docker pull ghcr.io/robotelos/robotelos-control-plane:main
helm pull oci://ghcr.io/robotelos/charts/robotelos-control --version 0.0.0-dev.66+40b7c85
```

To install a snapshot on two local kind clusters, from a checkout of `main` (published mode exists on `main` once this change has merged; the script of an older snapshot commit has no `ROBOTELOS_VERSION`), set the version and run the install script. It builds nothing: the charts and the six images come from `ghcr.io/robotelos`, and the kind nodes pull the images themselves. You need Docker, kind, kubectl, Helm, openssl and curl:

```sh
ROBOTELOS_VERSION=0.0.0-dev.66+40b7c85 scripts/k8s-install.sh up
ROBOTELOS_VERSION=0.0.0-dev.66+40b7c85 scripts/k8s-install.sh verify
```

The release publishes no UI image yet, so this installation has no web UI; the Control API is on `127.0.0.1:8444` and the MCP server on `127.0.0.1:8791`. The CLI and server archives of a snapshot are public GitHub pre-releases: `snapshot` is replaced by newer commits of `main`, and the nightly run adds a dated one tagged with the version, `+` written as `-` (for example `0.1.1-dev.12-abc1234`). Neither is ever marked latest. Download and check one without a login and without Go (BUILT, NEVER RUN until the first run on `main`; whether GitHub keeps the `+` in the file name is unverified):

```bash
base=https://github.com/robotelos/robotelos/releases/download/snapshot
curl -fsSLO "$base/checksums.txt"
name="$(awk '$2 ~ /^robotelos_.*_linux_amd64\.tar\.gz$/ {print $2}' checksums.txt)"
curl -fsSL -o "$name" "$base/${name//+/%2B}"
grep "  $name$" checksums.txt | sha256sum -c -
```

The signature bundle `checksums.txt.sigstore.json` is signed by `snapshot.yml`. On Linux and macOS, the [Quickstart](https://robotelos.dev/docs/getting-started/quickstart/) uses the explicit `install.sh --snapshot` mode to verify that signer and install the matching CLI, tools and server binaries. `scripts/k8s-install.sh down` removes everything.

## Try the web application locally

The full local web installation runs Robotelos in kind. It provisions the local clusters, databases, services, and demo account used by the Web UI.

You need Docker, GNU Make and the tools of `mise install` (Go, kind, kubectl, Helm; see [Develop and test](#develop-and-test)). GoReleaser runs with `go run` when it is not installed. From the repository root, run:

```sh
make release-snapshot
make k8s-install-up
make k8s-install-verify
```

Open <http://127.0.0.1:3100> after the verification command succeeds. Keep the local clusters running while you use the application. The setup and recovery details are in the [Helm installation guide](deploy/helm/README.md).

To stop and remove the local installation when you are finished:

```sh
make k8s-install-down
```

This removes the local kind installation and its cluster data.

## Repository map

| Path | Contents |
| --- | --- |
| `cmd/` | Entry points of the six product binaries |
| `client/` | Shared Control API client and request helpers |
| `runtime/` | Control Plane and Data Plane services, persistence, execution, APIs, and background work |
| `harness/` | Per run agent evaluation and execution support |
| `agent-sdk/` | Go API for describing and running agents |
| `protocol/` | Conversation protocol, client and server packages, transports, and conformance tools |
| `api/proto/` | Versioned Protocol Buffer contracts |
| `ui/` | Web UI (Next.js) and its browser tests |
| `apps/console/` | Desktop console for trying the conversation protocol |
| `operator/` | Kubernetes operator and fleet agent |
| `db/` | Current database migrations, SQL tests, and migration guidance |
| `deploy/` | Docker, Kubernetes, Helm, and local development configuration |
| `docs/` | Product requirements, architecture, decisions, plans, and implementation status |
| `site/` | Public documentation website built with Hugo |


## Develop and test

The development tools are pinned in [`mise.toml`](mise.toml), and [`mise.lock`](mise.lock) records the exact versions and checksums: Go, golangci-lint, govulncheck, Buf and the protobuf plugins, Node and pnpm, Hugo, kind, kubectl and Helm. Install [mise](https://mise.jdx.dev/installing-mise.html) once, then from the repository root:

```sh
mise trust          # once per clone: allow this repository's mise.toml
mise install        # installs the pinned tools; changes nothing in the repository
```

[Activate mise in your shell](https://mise.jdx.dev/getting-started.html) to get the tools on `PATH` whenever you are in the repository, or prefix single commands with `mise exec --`, for example `mise exec -- make check`. mise runs natively on Linux, macOS and Windows; Windows needs no WSL2. GNU Make (Linux, macOS, WSL2 or Git Bash) and a container engine (Docker or Podman) still come from the host. Setup details, IDE integration, upgrades and troubleshooting are in [local development](features/local-development.md#toolchain-with-mise).

The usual code checks are:

```sh
make check
```

The full check includes generated code, builds, tests, coverage floors, vet, and lint. Coverage includes integration tests, so Docker or Podman must be available unless the relevant database URL is configured.

Useful focused commands include:

```sh
make test                 # Go unit tests
make test-integration     # PostgreSQL integration tests
make test-k8s-envtest     # Kubernetes API tests without a cluster
make helm-check           # chart and configuration validation
make docs                 # documentation checks and site build
```

The desktop console is part of the root module:

```sh
go test ./apps/console/...
```

For an installed Web UI test, first start the local kind stack and then run:

```sh
make test-k8s-install
```

The fleet end to end suite uses two local kind clusters. Its setup and cleanup commands are documented with the [deployment guides](deploy/helm/README.md). Substrate tests require an authorized live cluster; see [local development](features/local-development.md).

## Build the protocol contracts

Protocol Buffer source files live under `api/proto/robotelos/`. Do not edit generated files by hand. Buf and the Go and gateway plugins come with `mise install`; regenerate code with:

```sh
make generate
```

Check that generated files match their sources with:

```sh
make generate-check
```

The [API documentation](api/openapi/README.md) explains the generated OpenAPI specifications and TypeScript client contract.

## Documentation and support

- [Documentation index](docs/README.md)
- [Architecture and glossary](docs/architecture/README.md)
- [Product requirements](docs/PRD.md)
- [Web application setup](ui/README.md)
- [Local stack and deployment](deploy/helm/README.md)
- [Contribution guide](CONTRIBUTING.md)
- [Security guidance](https://robotelos.dev/docs/operate/security/) and [how to report a vulnerability](SECURITY.md)

Found a problem or have an idea? Open an issue in the repository. For a change, please read the applicable `AGENTS.md` instructions and the relevant canonical documents first.

## License

Robotelos is available under the Apache License, version 2.0. See [LICENSE](LICENSE).

## Citing Robotelos

For academic work, use the GitHub **Cite this repository** action, which reads [CITATION.cff](CITATION.cff). The project metadata includes the citation details.
