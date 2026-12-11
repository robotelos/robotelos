---
title: "Load Kit"
linkTitle: "Load Kit"
description: "Measure how the Robotelos delivery path behaves under load: run scenarios, judge a run against a baseline, and read the verdict. For developers and agents."
weight: 7
no_list: true
---

The Load Kit is the tooling that puts load on a Robotelos server and says what happened. Its command is `robotelos-load`. It opens many connections, sends numbered events at a fixed rate, and checks that every follower receives every event once and in order. It reports the delivery latency from the intended send time. For a deployed server it can also judge a run by fixed Prometheus queries against a stored baseline.

Use it to check a change to the delivery path, to compare two builds, or to find out whether a server holds many idle connections. It is a developer tool: the CLI, MCP and console do not offer it.

## Before you start

`robotelos-load` is not shipped in a release. You run it from a clone of the repository:

- The Go toolchain named in `go.mod`. Run it with `go run ./cmd/robotelos-load`, or build it with `go build -buildvcs=true -o bin/robotelos-load ./cmd/robotelos-load`. Build with version information if the runs may become a baseline: a run without a commit is refused.
- For a judged run on the local stack: PowerShell 7 (`pwsh`) and Docker, to run `scripts/judged-stack.ps1`.
- For a run against another server: its address, a bearer token for it, and (for a judged run) the address of the Grafana that holds its metrics.

A first run needs only the Go toolchain.

## Start here

New to the tool? Follow [Step by step: from clone to a judged verdict](/docs/operate/load-kit/step-by-step/). It is one linear path with every command, the output to expect and a check at each step:

1. Clone the repository and check Go.
2. Build the binary.
3. A first smoke run.
4. Keep the run as a record.
5. Run the four scenarios.
6. Run the smoke suite.
7. Start the local judged stack.
8. Record the baseline.
9. Judge a run against the baseline.
10. Stop the stack and clean up.

## Pages

1. [Step by step: from clone to a judged verdict](/docs/operate/load-kit/step-by-step/): the whole path above, in order.
2. [Quick start](/docs/operate/load-kit/quick-start/): a first run with no server, its output and its exit code.
3. [Scenarios and transports](/docs/operate/load-kit/scenarios/): what each scenario measures, and how to run it against a served target.
4. [Judged runs and baselines](/docs/operate/load-kit/judged-runs/): the local stack, the target file, suites, accepting a baseline, and the limits.
5. [Read the results](/docs/operate/load-kit/reading-results/): verdicts, exit codes, files and links, and what to do on a failure.
6. [Agents and CI](/docs/operate/load-kit/agents-and-ci/): run it without a person, and what never to commit.
7. [Reference](/docs/operate/load-kit/reference/): every flag, variable, file key and record field.

## Status

| Group | What | State |
|---|---|---|
| Built | `robotelos-load` scenarios `fanout`, `many`, `idle` and `reconnect` | Available |
| Built | Transports `pipe` (in process), `ws`, `grpc` and `sse` | Available |
| Built | Suites `smoke` (4 cases) and `baseline` (10 cases) | Available |
| Built | Run records (`run.json`, `report.md`, `all.txt`) with a verdict and an exit code | Available |
| Built | Judged runs (`--judge`), accepting a baseline (`--accept-baseline`), confirmation of a slow timing | Available |
| Built | Grafana annotations of a run, and Explore and trace links on a finding | Available |
| Built | A single run against another agent (`--agent`), and the goal agent with a local Ollama on the judged stack (`-Agent goal`) | Available, not run with a real Ollama for these pages |
| Separate | Platform API load and soak tests: `make test-load` and `make test-soak` (in `runtime/controlplane/internal/e2e`) | Available, not part of `robotelos-load` |
| Planned | Scenarios `slow-consumer-mix`, `token-churn`, `retry-storm`, `flood-vs-quiet` and `churn` | Not available |
| Planned | Capacity profile `cp-rest`, and a gateway soak under faults | Not available |
| Planned | Engine load and a cancel storm | Not available |
| Planned | Stored targets with policy and guard, scheduled runs, result upload and result pages | Not available |
| Planned | A fake model server and agent load, dashboards as files, AI investigation | Not available |

The plan is `docs/architecture/stress-test-plan.md` in the repository.

{{% alert title="Limits today" color="warning" %}}
No baseline is committed, so a judged run is INCOMPLETE until you accept one. The baseline run on a dedicated Linux host has not been done: every number from a developer machine is indicative. The acceptance of the judged run is not finished either. In an earlier series of unchanged runs, some failed for reasons that are not explained, so treat a single FAIL as a reason to repeat the run, not as a finding. The judged stack in [Judged runs and baselines](/docs/operate/load-kit/judged-runs/) was documented from the code and the script and was not run for these pages.
{{% /alert %}}

The Platform API tests run with Docker and the `integration` build tag: `make test-load` sets `ROBOTELOS_LOAD=1`, `make test-soak` sets `ROBOTELOS_SOAK=1`. They check data invariants of the control plane. They write numbers to the test log and no run record.
