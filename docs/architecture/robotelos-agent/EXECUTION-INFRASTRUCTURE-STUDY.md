# Architecture Study: Extensible and Sandboxed Execution Infrastructure for Robotelos

> Status: HISTORICAL (record) | 2026-11-25 | STUDY: evidence and analysis behind ADR 0019 to 0022 and 0024. Code and documentation were read on 2026-11-25; no experiment was run.

**This document is a study.** It was written on 2026-11-25 by a read-only architecture review; the banner and the notes marked "consolidation" were added the same day. Every latency figure in it is an upstream claim or an inference; the measurements B0 to B4 and the spikes S1 to S3 of section 8.2 are still to be run. It decides nothing: the accepted decisions are in the ADRs named below, and where an ADR and this study differ, the ADR wins.

**What became of this study (consolidation, 2026-11-25).** The owner accepted all recommendations of section 12 on 2026-11-25 (decisions 1 to 14 as recommended). One later owner decision changes section 10: the two strategies `goal_task` and `react` are separate and share no provider with the capability layer (section 10.1). The decisions are carried by these ADRs (`docs/adr/00NN-*.md`; index in `ROBOTELOS-AGENT-ADRS.md`). The mapping follows the fixed ADR list of the consolidation; the ADR text is the authority.

| Decision of section 12 (proposed ADR of section 9) | Carried by |
|---|---|
| 1: capabilities as control-plane resources, resolved into the release (ADR-X2; was ADR-MA-004) | ADR 0019, which limits it to `goal_task` and starts with a list of capability ids in the release |
| 2: two abstractions, `engine.Provider` and `hosts.ExecutionHost`, and no third (ADR-X1) | ADR 0022 |
| 3 to 8: no runwasi or SpinKube, wazero directly, pure functions first, no customer Wasm in the engine process, no Component Model now, artifacts by digest in PostgreSQL (ADR-X3 to X6, X8) | ADR 0022 |
| 9 to 11: Substrate behind `agent.run` with snapshots as a cache; workspace agents later; atespace mapping (ADR-X7) | ADR 0022; workspace checkpoints need their own ADR when workspace agents are in scope (section 6.1) |
| 12 and 14: the in-process step executor with the message set `Model`, `Invoke`, `Emit`, `Yield` before any remote harness; the box "Agent Harness" is called "Engine" | ADR 0021 |
| 13: benchmarks B0 to B3 before phase 3 | ADR 0022 (the gate); the measurement protocol is ADR 0028 and `docs/architecture/measurement-design.md` |
| Section 10, the ReAct strategy | ADR 0020 (two strategies, separate and comparable: supersedes the shared-provider recommendation of section 10; decision 9, owner decision O14: the MCP connection layer is shared); ADR 0024 (ReAct on the Operation ledger); ADR 0023 (directory and visibility, not from this study) |

**Reader's notes (consolidation).**
- Sections of `REACT-STRATEGY-PLAN.md` are cited below by the numbers of an earlier revision of that plan ("§2", "§2b", "§0.14", "§0.15"). In revision 4 the cited content is at: the `UNKNOWN` rule for MCP in section 3.5; the protocol's ephemeral kinds in fact 14; the metric-label risk in fact 15 and section 3.13. "§2b" has no successor (see the corrected note in section 10).
- F1 and section 4.2 say ADR-MA-004 is "Recommended; owner confirmation required". It is accepted; the decision is ADR 0019.
- "Binding" in sections 4.2, 7 and 9 means the implementation type of a capability. The built code uses the word for the per-environment connection of an MCP server (`McpBinding`). The glossary of `docs/architecture/README.md` settles the terms.
- The roadmap of section 8.1 is kept as the study wrote it. The current order of work is `ROBOTELOS-AGENT-IMPLEMENTATION-PLAN.md`.

Reviewer: Fable (architecture review, read-only). Date: 2026-11-25.

Path notation: `<repo>` = the repository root (the study was written in the worktree `goal-agent-unified`, branch `feat/goal-agent-unified`). `<substrate>` = the Go module cache directory of `go.ate.dev/substrate@v1.0.1`. `<wazero>` = the Go module cache directory of `github.com/tetratelabs/wazero@v1.12.0`. Both module trees are the exact versions `<repo>\go.mod` pins (lines 27 and 29; checked again on 2026-11-25), read from the local module cache.

## 0. Method, limits and headline result

**What I did.** I read the owner's reading list, the listed packages, the target picture, the Substrate v1.0.1 and wazero v1.12.0 source and docs from the module cache, and the public documentation of runwasi, Extism go-sdk, WASI, Wasmtime, google/ax and SpinKube (URLs in section 2).

**What I did not do.** I ran no experiment. My session forbids creating any file, including in a scratch directory, so every performance statement below is either a quoted upstream claim (marked "claim, unmeasured") or an inference from code (marked "inference"). Section 8 lists the experiments that would settle them. I did not clone the external repositories; for runwasi, Extism, AX, SpinKube and Wasmtime I rely on their documentation pages, not their source.

**Terminology used in this report.**

| Term here | Meaning | Owner's picture | Repo |
|---|---|---|---|
| **Engine** | Goal management, task planning, behavior tree, strategies, progression, ledger, Broker | "Agent Harness" box | `runtime/dataplane/engine`, `goalagent`, `planning`, `goals`, `tasks`, `compose` |
| **Harness (repo)** | Sandboxed runner of agent code that would speak `Invoke/Model/Emit/Yield` to the engine | not a box; lives inside "Embedded Wasm" and "Stateful Sandbox" | `harness/`, `api/proto/robotelos/harness/v1` |
| **Execution Provider** | What runs one Operation | the five columns | `engine.Provider` |
| **Sandbox Provider** | What provisions and isolates a physical environment | "Substrate gVisor / VM" | `hosts.ExecutionHost` |

I never use "Agent Harness" unqualified below.

**Headline results.**

1. **The biggest gap is the catalog, not a sandbox technology.** The capability catalog and its providers are compiled into the engine binary (`<repo>\runtime\internal\capabilities\registry.go:27-33`, `<repo>\runtime\internal\dataplane\engine_role.go:272-333`). No control-plane resource describes a capability. Until that changes, no execution technology lets a customer publish anything "without changes to the Robotelos core".
2. **Both abstractions already exist and should not be multiplied.** `engine.Provider` is the Execution Provider. `hosts.ExecutionHost` is the Sandbox Provider. They are not peer layers: the Sandbox Provider is needed behind exactly one provider family (agent runs in a sandbox).
3. **Embedded Wasm: adopt wazero directly, not Extism, and not the Component Model yet.** Scope it first to pure functions with no host functions.
4. **Remote Wasm (runwasi, SpinKube): do not adopt.** From the engine's side a runwasi workload is a remote HTTP service. It is not a Substrate backend (verified in source).
5. **Stateful sandbox: keep Substrate behind `ExecutionHost`.** It fits coding agents, workspaces and hostile code. Its snapshots stay a cache, with one exception that needs an ADR (workspace files).
6. **The previous review's recommendation still holds and is strengthened:** the in-process executor speaking `Model/Invoke/Emit/Yield` is the single join point for all five columns.

Overall confidence: high on the repo analysis (code read at the cited lines), high on the Substrate and wazero capability statements (source read), medium on runwasi, Extism and AX (documentation only), low on every latency number (none measured).

## 1. The current Robotelos architecture and implementation

### 1.1 What is built

| Area | Evidence | State |
|---|---|---|
| Engine: claim with fence, Operation ledger, dispatch, `UNKNOWN` reconciliation | `<repo>\runtime\internal\engine\engine.go:82-98` (claim), `:751-824` (dispatch), `:950-1005` (reconcile) | Built, runs in the data plane role `engine` (`engine-and-harness.md` §6) |
| Execution Provider seam | `engine.Provider` with `Invoke` and `Lookup` (`types.go:100-103`), typed `OutcomeProvider` (`types.go:130-133`), `Config.Providers map[string]Provider // by capability id` (`types.go:181`) | Built, five in-tree providers |
| Capability contract with typed ports | `taskplanner.CapabilityDef` (`<repo>\runtime\internal\planning\taskplanner\plan.go:20-55`), `PortType` (`:60-66`) | Built, Go literals only |
| Remote capability over HTTP with receipts | `<repo>\runtime\internal\capabilities\reservation\provider.go` | Built |
| MCP client with egress policy and limits | `<repo>\runtime\internal\mcpclient\guard.go:31-34`, `client.go:43-53` (connect 5 s, call 60 s, 8 MiB) | Built, used by the control plane; no engine provider yet (ReAct plan slice 2) |
| Releases, rollouts, canary, fleet sync | `releases\compile.go` (schema 4, pure, content-addressed), ADR 0018, `fleet\types.go:65-108`, `reconcile\reconcile.go` | Built |
| Runtime pools | `AgentRuntimePool` CRD (`<repo>\operator\api\v1alpha1\types.go:47-68`), `fleet.Pool` (`fleet\types.go:126-137`) | Built as infrastructure intent |
| Harness contract | Unary `Start` and `Inspect` only (`<repo>\api\proto\robotelos\harness\v1\harness.proto:16-24`) | Prototype |
| Harness runtime | In-memory maps for receipts and epochs (`<repo>\harness\internal\runtime.go:23-28`) | Prototype; ADR 0001 says so |
| Embedded Wasm host | `<repo>\harness\wasmhost\transport.go` | Built for conformance only |
| Substrate host | `<repo>\runtime\internal\execution\hosts\substrate\host.go` | Built; one production caller, the legacy `dispatch` role (`dataplane\dispatch.go:14,39,50`) |

### 1.2 Findings that matter for this study

**F1. The catalog is code.** `capabilities.Registry()` returns three Go literals. `catalogAndProviders` wires providers from environment variables and drops any capability without a provider (`engine_role.go:294-303`). I searched `runtime/internal/controlplane` for a capability resource and found none; only agents, models, releases and scopes mention the word. ADR-MA-004 ("release-scoped typed capability catalog in PostgreSQL") proposes the fix and is still "Recommended; owner confirmation required".

**F2. `wasmhost` is not a sandbox configuration.** Verified in `transport.go`:
- line 41: `wazero.NewRuntime(ctx)` uses the default config, so no memory cap (wazero's default is 65536 pages, 4 GB per instance, `<wazero>\config.go:55-65`) and no interruption of a running guest (`WithCloseOnContextDone` is off by default, `config.go:149-170`);
- lines 86 and 95: `Start` and `Inspect` discard their `context.Context`;
- line 63: guest stderr goes to the host's `os.Stderr`;
- line 31-32: one long-lived instance, calls serialized by a mutex.
Its only importer is `harness\conformance\transports_test.go:60-66`. This matches the previous review's "not hardened" and I confirm it.

**F3. `engine.Provider` is synchronous under a 30 s lease with no heartbeat.** The lease is set only at claim (`engine.go:47-48, 87`). A provider call that outlives it lets another engine claim the run, and a re-claimed `DISPATCHING` operation becomes `UNKNOWN` (`engine.go:705-715`). This bounds what may sit directly behind `Invoke`: short calls only.

**F4. Every capability call costs several PostgreSQL commits whatever executes it.** An operation is inserted (`createOp`, `engine.go:669`), marked `DISPATCHING` in a fenced commit (`:755-766`), and recorded (`:826-907`). That is at least three transactions per call. Inference: on the durable path, the difference between an in-process Wasm call and a loopback call to a neighbour process is small against this floor. Unverified; benchmark B0 in section 8 measures the floor.

**F5. `ExecutionHost.Suspend` has no production caller.** A search for `.Suspend(` outside tests finds only `goal.Suspend` (a Goal state change, `engine\suspend.go:174`). The engine never suspends an actor.

**F6. Two empty packages name seams that do not exist.** `<repo>\runtime\internal\execution\providers\doc.go` and `...\runs\doc.go` are doc comments only. They describe an "ExecutionProvider" selection layer that ADR 0001 itself marks as withdrawn. They should be deleted or filled; today they suggest a third abstraction.

**F7. Documentation drift.** `<repo>\features\local-development.md:150` says the module is `go.ate.dev/substrate v1.0.0-rc.1`; `go.mod:29` pins `v1.0.1`. The live verification recorded there (line 157) was done against the older revision. The previous review repeated "rc.1"; that part of it is outdated.

**F8. Capability descriptions are trusted text today.** `plan.go:23-24` says the description "is written by the owner of the capability and trusted", and it goes into planner prompts. With customer-published capabilities this text becomes tenant-authored. It must stay scoped to that tenant's releases and never enter a shared catalog.

### 1.3 Mapping the owner's picture to the repo

| Box in the picture | Repo today | Gap |
|---|---|---|
| Control Plane (Definitions, Artifacts, Versions, Policies) | `controlplane/{agents,models,prompts,skills,mcpservers,releases,deploy,reconcile,fleetsync}` | No capability definitions, no binary artifacts, no per-account execution policy |
| "Agent Harness" (Goals, Tasks, Behavior Trees) = Engine | `engine`, `goals`, `tasks`, `planning`, `goalagent` | Behavior tree beyond a sequence; ReAct strategy (planned) |
| Semantic Capability Layer (Contracts, Resolution, Policy) | Contracts: `CapabilityDef`. Resolution: a Go map. Policy: `taskplanner.Policy`, "every account may use the catalog" (`engine-and-harness.md` §6) | Resolution from a pinned release; per-account policy |
| Native Go | `capabilities/reminders.go`, `platform`, `agentauthoring` | None |
| Embedded Wasm | `harness/wasmhost` (conformance only) | Hardening, artifact path, a capability provider |
| Remote Wasm | Nothing | See section 3.3: I recommend leaving it empty |
| Stateful Sandbox | `execution/hosts/substrate` | Stream contract, `agent.run`, suspend on wait |
| Remote Service | `mcpclient`, `reservation` provider | `mcptools` engine provider, connections in the data database (ReAct plan slices 2, 13, 14) |
| Security, Identity, Credential Mediation | Broker rule (ADR 0002 d.5), `secretstore`, `delegation` (ADR-MA-009), egress `Policy` | Data-plane secret resolver; sandbox egress mapping |
| Durable Execution State, Recovery | Operation ledger, fenced decisions | Heartbeat or async operation state; `PAUSED` details |

## 2. The referenced technologies and their responsibilities

### 2.1 Verified facts per project

**Agent Substrate v1.0.1** (source and docs in `<substrate>`).
- It multiplexes many actors onto fewer warm worker pods and snapshots idle actors (`README.md`, "What is Agent Substrate?").
- Sandbox classes are exactly `gvisor` and `microvm`: `+kubebuilder:validation:Enum=gvisor;microvm` in `api\infra\k8s\ate\v1\workerpool_types.go:124,209` and `sandboxconfig_types.go:141`. Each class has its own herder image (`ateworker-gvisor`, `ateworker-microvm`) that invokes `runsc` or Kata with Cloud Hypervisor (`docs\concepts\architecture.md`, "Node Supervisor" and "Sandbox Classes").
- **No Wasm.** A case-insensitive search for `wasm` or `wasi` across the whole module returns no match.
- Suspend is explicit: "Phase 3: Hibernation (`SuspendActor`). Triggered by an explicit `SuspendActor` call." I found no idle timeout in the API proto or docs. Resume is triggered by an inbound request at the router or by the API.
- Snapshot fidelity levels `VOLUMES`, `ROOTFS`, `MEMORY` (`api\ateapi\v1\ateapi.proto:372-381`); immutable snapshot tags owned by an atespace (`architecture.md`, Phase 3).
- Credentials stay outside: the egress gateway replaces a placeholder header with the real credential (`docs\guides\egress-credential-injection.md`). All actor egress except DNS goes through a policy enforcement point; other protocols are blocked; actor networking is IPv4-only (`docs\guides\network-egress.md:15-19`).
- Limits that the docs state themselves: ingress accepts any allow-listed mTLS client for any actor, "per-actor ingress authorization is not yet supported"; "The atespace is the finest boundary today" for API authorization; per-actor snapshot encryption and restore authorization are "Future"; the delete guarantee between scheduling cycles is "In Progress" (`docs\security\security.md:49-51,75`). The architecture page carries the front matter "Much of this architecture is aspirational and not yet implemented". The README of the v1.0.1 tag still says "Agent Substrate is pre-1.0. We are not making any guarantees about backward compatibility".
- Performance: "resume operations in less than 400ms", "more than 1500 activations per second", "10x higher density" are README claims, unmeasured by Robotelos. The north-star "100ms at 95th percentile" is a target, not a result. The tree contains the tooling to measure (`docs\dev\suspend-resume-phase-breakdown.md`, `benchmarking\`).

**wazero v1.12.0** (source in `<wazero>`; https://wazero.io/specs/, https://github.com/tetratelabs/wazero/releases).
- Pure Go runtime, WebAssembly Core 1.0 and 2.0, WASI `wasi_snapshot_preview1` ("wazero will not implement all WASI features").
- No Component Model and no WASI 0.2 or 0.3. The specs page does not mention them; `RATIONALE.md:439` only says wazero "will attempt to support wasip2". Whether an unreleased branch changes this is unverified.
- Limits available: memory cap per runtime (`WithMemoryLimitPages`, `config.go:55-65`), termination on context cancel or deadline (`WithCloseOnContextDone`, off by default, "comes with a bit of extra cost", `config.go:149-170`), a compilation cache shared between runtimes (`config.go:119-137`).
- No fuel or instruction metering: a search for "fuel" in its docs finds nothing. The only CPU control is a wall-clock deadline.
- Sandbox-friendly defaults: the wall clock "defaults to a fake result that increases by 1ms on each reading" and "does not default to time.Now as that violates sandboxing" (`config.go:570-586`); the random source "defaults to return a deterministic source" (`config.go:650-660`). No filesystem, environment or sockets unless configured.

**Extism go-sdk** (https://github.com/extism/go-sdk, https://pkg.go.dev/github.com/extism/go-sdk).
- A plugin layer on top of wazero (README: "Wazero (the underlying Wasm runtime)"). BSD-3-Clause.
- Adds a manifest (`AllowedHosts`, `AllowedPaths`, `Memory.MaxPages`, `Timeout`), host functions, a compiled-plugin and instance API, and an HTTP host function.
- Enforcement is wazero's: `MaxPages` maps to `WithMemoryLimitPages`, `Timeout` enables `WithCloseOnContextDone` and wraps the call in `context.WithTimeout` (`extism.go` and `plugin.go` on `main`).
- Latest release v1.7.1; its notes say "Bumped wazero to v1.9.0". pkg.go.dev dates it 2 March 2025, the GitHub release list shows 19 March, and pkg.go.dev adds that it is "not the latest version of the module" without naming a newer one. So the last tagged release is roughly 20 months old; the exact date is unverified.

**runwasi** (https://github.com/containerd/runwasi, https://runwasi.dev/).
- A Rust library and a set of containerd shims (wasmtime, wasmedge, wasmer, wamr) that let containerd, and through CRI the kubelet, run Wasm workloads. Latest listed tags: `containerd-shim-wasmtime/v0.6.1`, `containerd-shim-wasm/v1.0.1` (12 June; the year is not shown on the page).
- Kubernetes use: install the shim on each node, add a containerd runtime entry, create a `RuntimeClass`, set `runtimeClassName` on the pod (https://runwasi.dev/getting-started/quickstart.html).
- The shim "is a daemon process that serves the Task Service API"; the `Engine` path uses Youki's libcontainer for the container sandbox; modules and components are supported with optional precompilation (https://runwasi.dev/developer/architecture.html). That page also says "Process Model section to be completed".
- One published benchmark: 1000 hello-world tasks in 3.03 s with the wasmtime shim (329.85 tasks/s) against 11.8 s for runc with a wasmtime container (84.78 tasks/s), undated (https://runwasi.dev/benchmarks.html). It measures containerd task throughput, not Kubernetes scheduling.
- "A non-core containerd sub-project."

**SpinKube** (https://www.spinkube.dev/docs/overview/). CNCF sandbox. A Spin operator with a `SpinApp` CRD, a runtime-class manager and a runwasi-based shim. It runs Spin applications. Its size, startup and idle-resource statements are claims on that page.

**Wasmtime, Component Model, WASI** (https://wasi.dev/releases, https://docs.wasmtime.dev/security.html, https://github.com/golang/go/issues/65333).
- WASI 0.3 is "Stable, current", 0.2 "Stable, superseded by 0.3", 0.1 "Legacy" with "broad runtime support". Wasmtime 46 and later runs 0.3 components by default. No 1.0 date.
- Wasmtime states its goal is "to execute untrusted code in a safe manner inside of a sandbox" and lists defence in depth (guard regions, memory zeroing, Spectre mitigations with "ongoing research"). The page gives no multi-tenant guidance and does not cover resource exhaustion.
- Go: the proposal for `GOOS=wasip2` is open, milestone Backlog, not accepted, no release. The standard Go toolchain therefore produces `wasip1` modules only. TinyGo support for wasip2 is mentioned in that issue; I did not verify its state.

**Google Agent Executor (AX)** (https://github.com/google/ax, `docs/concepts.md`). An orchestration runtime on Substrate with `Task`, `Workspace`, `Model` and `Gateway` resources; Apache-2.0; "in heavy development" with "major breaking changes prior to a stable release". A task's state "mirrors the actor's state on Agent Substrate". The concepts page describes checkpointing on suspend and no event log. Inference: AX's recovery rests on Substrate snapshots. That is the opposite of ADR 0002 and confirms AGENTS.md's rule to use AX as a design reference only.

### 2.2 Who is responsible for what

| Responsibility | Native Go | wazero | Extism | runwasi / SpinKube | Substrate | MCP / HTTP |
|---|---|---|---|---|---|---|
| Executes code | Go function | Wasm module in-process | Wasm module in-process | Wasm in a pod | OCI image in gVisor or microVM | Someone else's process |
| Lifecycle manager | None | The embedding Go process | The embedding Go process | Kubernetes and containerd | ate-api-server plus Kubernetes | The service owner |
| Isolation boundary | None | Wasm memory safety inside the host process | Same as wazero | Wasm sandbox plus libcontainer | User-space kernel or VM | Network |
| State between calls | Process memory | Instance memory, lost on close | Same | Pod memory | Memory, rootfs and volume snapshots | The service's own |
| Network control | Go code | None by default (no sockets) | Host allow-list for its HTTP function | Kubernetes NetworkPolicy (assumed; not documented by runwasi) | Egress gateway, default deny | Robotelos's egress `Policy` on the client side |
| Credential mediation | Engine holds them | None; host functions decide | None; host functions decide | Not provided | Header replacement at the egress gateway | Engine injects per call (`mcpclient`) |
| Artifact format | Go binary | `.wasm` bytes | `.wasm` plus manifest | OCI | OCI | None |
| Typed contract | Go types | None (bytes) | None (bytes) | WIT if components | None | MCP tool schema (JSON Schema) |

Two rows decide the architecture. **Lifecycle manager:** runwasi and Substrate each bring one; wazero brings none. **Credential mediation:** only Substrate and the engine itself provide it.

## 3. Evaluation

### 3.1 Is Wasm justified at all?

I compare the owner's list of expected benefits against the alternatives the repo already has.

| Expected benefit | Verdict | Evidence |
|---|---|---|
| Language-independent format | Real, with a limit | Any toolchain that targets `wasip1` works with wazero. Component-level typing is not available in wazero. |
| Dynamic loading and versioning | Real, but equally true for MCP | A release already pins tool versions and server versions (`compile.go:126-131`). Wasm adds "the bytes themselves are pinned by digest", which an MCP server cannot offer. |
| Low invocation overhead embedded in Go | Unverified, and probably not decisive on the durable path | F4: at least three commits per operation. Measure B0 and B1 first. |
| Sandboxed execution of untrusted code | Partly | Memory-safe by construction; not equivalent to a VM boundary (section 5). |
| Explicit host interfaces | Real | wazero grants nothing by default (`config.go:570-586, 650-660`). |
| Less infrastructure than a container per capability | Real against container-per-capability; no difference against an MCP server the customer already runs | ADR 0014 already forbids a workload per agent. |
| Typed component interfaces (WIT) | Not available in this stack today | wazero has no Component Model; Go has no wasip2 port. |

**Where Wasm has a benefit nothing else in the repo gives:** code that must be pinned by digest, run with no network and no credentials, be deterministic, and be cheap enough to call often. That is business rules, validation, mapping, transformation, and agent-generated pure functions. For these, an MCP server is a worse fit: it is mutable behind its URL, it needs hosting, and an `UNKNOWN` outcome cannot be resolved (`REACT-STRATEGY-PLAN.md` §2: "MCP has no lookup by idempotency key").

**Where Wasm has no benefit over what exists:** third-party integrations. They need network and credentials, which means either host functions that re-implement the Broker inside the Wasm boundary, or a remote service. MCP is already built for this.

**Conclusion:** Wasm is justified as a narrow, optional execution technology for pure functions. It is not justified as the general plugin mechanism. Confidence: medium-high; it rests on the use-case split, not on a measurement.

### 3.2 wazero or Extism

Extism's manifest limits are thin wrappers over wazero options that the repo can set directly (section 2.1). What Extism adds beyond wazero:

1. Guest-side development kits in many languages, with its own byte-in, byte-out calling convention.
2. An HTTP host function with a host allow-list.
3. A module dependency with a last tagged release of about March 2025 that pinned wazero v1.9.0, while the repo pins v1.12.0.

Point 2 conflicts with ADR 0002 decision 5 ("The Broker is the single door for effects outside the sandbox"): an HTTP call made by Extism's host function is an effect that no Operation records. It would have to stay disabled. Point 3 is a maintenance risk; whether Extism v1.7.1 builds and behaves correctly against wazero v1.12.0 is unverified (smallest test: add it to a scratch module with the repo's wazero version and run its test suite). Point 1 is a real advantage only if Robotelos does not want to define a guest convention.

A guest convention that needs no development kit exists: a WASI command that reads JSON from stdin and writes JSON to stdout. Every `wasip1` toolchain supports it, and `harness\internal\stdio.go` already frames messages this way for the harness.

**Recommendation: use wazero directly; do not adopt Extism.** Confidence: medium-high. I would change it if the owner wants customers to reuse existing Extism plugins, which nothing in the repo or brief suggests.

### 3.3 Runwasi and Kubernetes-native Wasm

**Can runwasi be a Substrate sandbox backend? No, not without changing Substrate.** Substrate's sandbox classes are a closed enum of two (`workerpool_types.go:124`). A class is implemented by a herder binary inside the worker pod that drives `runsc` or Kata directly; containerd runtime handlers are not the extension point. runwasi is a containerd shim that serves the Task API to containerd. The two do not meet. A third class would mean writing an `ateworker-wasm` herder with checkpoint and restore semantics and changing the CRD upstream. Confidence: high.

**Is runwasi useful beside Substrate?** The brief rules out a pod per invocation. That leaves a long-running Wasm service in a pod. The engine would reach it over HTTP, which makes it a Remote Service: the same `mcpclient` or HTTP provider, the same egress policy, the same `UNKNOWN` rules. Robotelos would gain no new invocation path. It would gain a second lifecycle system to operate (node shims, a `RuntimeClass`, an operator or `SpinApp` resources) next to the fleet agent, the `AgentRuntimePool` operator and Substrate. The density and startup advantages go to whoever hosts the service, and the only published figure is a hello-world containerd benchmark.

**If Robotelos later wants to host customer services itself,** Substrate already covers it: its README lists "Deploy sandboxed MCP servers as Substrate Actors with per-actor identity and egress controls", with suspend when idle.

**Recommendation: do not adopt runwasi or SpinKube.** Treat "Remote Wasm" as a deployment choice of the customer inside the Remote Service column, and remove it as a separate execution model from the picture. Revisit only if a measured need appears for many always-on, platform-hosted, stateless customer services where Substrate's resume latency is too slow. Confidence: high for "not now", medium for "not later".

### 3.4 The three deployment models from the brief

| Model | Compatible | Recommended use |
|---|---|---|
| 1. Embedded Wasm in a Robotelos worker | Yes; wazero is already a dependency | Pure-function capabilities, in a worker that holds no credentials (section 5) |
| 2. Wasm workloads through runwasi | Technically independent of Robotelos | Not adopted |
| 3. Embedded Wasm inside a Substrate actor | Yes, with no Substrate change: an actor is an OCI image, and the image can contain a Go binary that embeds wazero | The hostile tier: agent-generated code, or customers who need a VM-grade boundary around their Wasm |

Model 3 is the right way to combine the two technologies: Wasm provides the artifact format and the default-deny interface, Substrate provides the boundary and the egress control.

### 3.5 Are separate Execution Provider and Sandbox Provider abstractions justified?

**Yes, both, but as they exist, and not as two layers every call passes through.**

- `engine.Provider` answers "run this Operation and tell me the outcome". All five columns can implement it.
- `hosts.ExecutionHost` answers "give me an isolated place that lives longer than one call". Only the agent-run provider needs it. A native function, an embedded Wasm call and an MCP call have no environment to provision.

A general "SandboxProvider" that every execution model must go through would be an abstraction with one real implementation. AGENTS.md forbids that: "Add an interface only where a real test or replacement seam exists."

What I would not add: a third "resolver" or "execution provider selection" layer as its own package (the empty `execution/providers`, removed 2026-11-27). Resolution is a lookup from the pinned release's binding to one of five providers (section 4.2).

### 3.6 Component Model and WIT

Not now. The reasons are verified facts, not taste:

- wazero cannot run components.
- The standard Go toolchain cannot build them.
- Running them means Wasmtime, which is Rust. Embedding it in the Go engine needs cgo or a sidecar process; the state of the Go bindings is unverified.
- The repo already has an authoritative contract: `CapabilityDef` with a JSON Schema profile (`planning/inputschema`) and semantic port types. WIT would be a second one.

If components arrive later, generate WIT from the capability contract in one direction and never author both. Triggers to revisit: wazero ships component support, Go ships `wasip2`, or a customer requires a component-only toolchain.

## 4. Recommended target architecture

### 4.1 Component view

```mermaid
flowchart TB
  subgraph CP["Control Plane"]
    DEF["Capability definitions<br/>(contract + binding)"]
    ART["Artifacts by digest<br/>(release text, wasm bytes)"]
    REL["Releases, rollouts, policies"]
  end
  subgraph FLEET["Fleet sync"]
    FA["fleet agent<br/>release store + blob cache"]
  end
  subgraph DP["Data plane"]
    GW["gateway role"]
    subgraph ENG["engine role (trusted, holds credentials)"]
      STRAT["Strategies: goal_task, react"]
      EXEC["Step executor<br/>Model / Invoke / Emit / Yield"]
      LEDGER[("Operation ledger<br/>PostgreSQL")]
      RES["Binding lookup<br/>from pinned release"]
      PN["native provider"]
      PM["mcp / http provider"]
      PW["wasm provider (client)"]
      PA["agent.run provider"]
    end
    WW["wasm worker role<br/>wazero, no credentials, no database"]
  end
  subgraph SUB["Substrate"]
    ACT["Actor: harness (repo meaning)<br/>agent code, optional wazero"]
    EGR["egress gateway"]
  end
  EXT["Customer MCP / HTTP services<br/>(any packaging, including runwasi)"]

  DEF --> REL --> FA
  ART --> FA
  FA --> RES
  GW --> STRAT --> EXEC --> LEDGER
  EXEC --> RES
  RES --> PN & PM & PW & PA
  PM --> EXT
  PW --> WW
  PA -->|"ExecutionHost: ensure, resume, suspend"| ACT
  ACT -->|"stream: Invoke, Model, Emit, Yield"| EXEC
  ACT -.->|"only if policy allows"| EGR
```

Mapping to the picture: "Agent Harness" is `STRAT` plus `EXEC`; "Semantic Capability Layer" is `DEF` plus `RES` plus the admission policy; the columns are the four providers (Remote Wasm folded into `EXT`); "Security, Identity, Credential Mediation" is the engine as Broker plus Substrate's egress gateway; "Durable Execution State" is `LEDGER`.

### 4.2 Capability layer: contract, binding, resolution

**Contract.** Keep `taskplanner.CapabilityDef` as the single authoritative contract and make it a control-plane resource. Nothing about it names a technology today, which is what the brief asks for.

**Binding.** A separate, typed part of the same resource says how it is implemented:

```yaml
kind: Capability
metadata: { name: invoice.validate }
spec:
  version: "3"
  description: Checks an invoice against the account's rules.
  inputSchema: { ... }            # the inputschema profile, as today
  outputs: [status, issues]
  outcome: { field: status, op: equals, value: "valid" }
  kind: QUERY
  retrySafe: true
  implementation:
    type: wasm                    # native | wasm | mcp | http | agent
    wasm:
      artifact: sha256:...
      abi: robotelos.stdio.v1
      limits: { memoryMiB: 64, timeoutMs: 200, maxOutputBytes: 262144 }
```

The compiler derives or checks structural facts from the binding type, so an author cannot claim what the technology cannot keep:

| Binding | Enforced at compile | `Lookup` behaviour |
|---|---|---|
| `native` | The id must exist in the engine build | Provider-specific |
| `wasm` (pure) | `kind: QUERY`, `retrySafe: true`, no credentials, no connection | Not found; re-running is safe because there is no effect |
| `mcp` | `retrySafe` only when the tool is read-only (`needsApproval = !ReadOnly`, `mcpservers.go:732`) | Not found; the `UNKNOWN` rule of the ReAct plan applies |
| `http` (receipt contract) | The provider contract of `reservation/provider.go` | By idempotency key |
| `agent` | Child run, attenuated grant, budget, deadline (ADR 0014 d.3) | The child run's state |

**Resolution happens at release compile, not at run time.** The release (schema 5 or 6) carries `capabilities[]` with contract and binding, as it carries `tools[]` today. A run pins the release, so it pins its catalog. That is ADR-MA-004. Environment-specific parts (URL, secret reference) travel the way `fleet.Connection` already does (`fleet\types.go:92-106`).

**Engine change.** `Config.Providers` is keyed by capability id (`types.go:181`). Customer capabilities need a key by binding type, with the binding handed to the provider in the call. The ReAct plan already does this for MCP with a constant capability `mcp.tool` and the tool identity in the input. A minimal shape:

```go
// engine: one more field on Call; providers keyed by binding type for bound capabilities.
type Call struct {
    // ... existing fields ...
    Binding json.RawMessage // from the pinned release; empty for native capabilities
}
```

No new interface is needed. Metric labels must use the binding type, never the tenant's capability id (`REACT-STRATEGY-PLAN.md` §0.15 found the same risk).

### 4.3 The Wasm provider

Scope of the first version: **pure functions, no host functions.** One call instantiates the compiled module, writes the input JSON to stdin, reads the output JSON from stdout, and closes the instance.

```go
// package wasmcap (new). The only interface, at the process seam of section 5.
type Runner interface {
    Run(ctx context.Context, req Request) (output []byte, err error)
}

type Request struct {
    Digest string        // sha256 of the module; the runner fetches and verifies bytes by it
    Input  []byte        // JSON, validated against the contract before the call
    Limits Limits
}

type Limits struct {
    MemoryPages    uint32        // wazero.WithMemoryLimitPages, per runtime
    Timeout        time.Duration // context deadline; needs WithCloseOnContextDone(true)
    MaxOutputBytes int
}
```

`wasmcap.Provider` implements `engine.Provider` on top of a `Runner`. `Runner` is an interface because it has two real implementations with a test seam between them: in-process wazero (development, trusted modules) and a client to the wasm worker role (production).

Details that follow from the wazero source:
- The memory cap is a runtime setting, not a module setting. Use one runtime per limit class and one shared `CompilationCache`, the pattern documented at `config.go:119-127`.
- Enable `WithCloseOnContextDone(true)`; without it a looping guest blocks its goroutine and possibly an OS thread forever (`config.go:155-158`).
- There is no CPU metering. Bound concurrency with a semaphore per account and a global one, so a tenant cannot occupy all cores until its deadlines fire.
- Leave the clock and random source at wazero's deterministic defaults. That makes a pure module deterministic, which is what justifies `retrySafe: true`.
- Discard or capture guest stderr with a byte cap; do not forward it to the process's stderr as `wasmhost` does today.

**A module that needs effects is not a capability; it is agent code.** It gets the harness message set over the same stdio framing, and every `Invoke` it sends becomes an engine Operation. That keeps one rule for all placements and is where `harness/wasmhost` belongs after hardening.

**Behavior tree actions and conditions.** A custom action is a capability Operation like any other. A custom condition evaluated inside the pure evaluator (ADR 0001: the evaluator "performs no model, storage, network, or capability calls") is the one place where in-process, microsecond-scale, deterministic Wasm would matter. Nothing requires it today; I note it as the future case that would justify in-engine embedding.

### 4.4 The stateful sandbox provider

Keep the design of `engine-and-harness.md` rule 3 with the corrections the previous review found:

- `agent.run` is a child run plus a durable wait (ADR 0014 d.3), not a blocking `Provider.Invoke`, because of F3.
- The engine opens one stream per claimed `(run, epoch)` to the actor; the harness (repo meaning) speaks `Invoke`, `Model`, `Emit`, `Yield`.
- On `Yield`, the engine commits the wait and then calls `ExecutionHost.Suspend`. Substrate does not suspend idle actors itself (section 2.1), so without this call an idle actor keeps its worker. This is F5 and it is the precondition for any density benefit.
- A heartbeat or an asynchronous operation state is required before any call may exceed the lease.

```mermaid
sequenceDiagram
  participant E as Engine (step executor)
  participant L as Ledger (PostgreSQL)
  participant H as ExecutionHost (Substrate)
  participant A as Actor (harness, repo meaning)
  participant X as External service

  E->>L: commit child run + wait (parent decision)
  E->>H: Ensure(execution), Resume(actor)
  E->>A: open stream for (run, epoch), send transcript tail
  A-->>E: handshake (last_op_key, chain)
  A->>E: Model(m1)
  E->>L: commit op m1, dispatch, record
  E-->>A: result m1
  A->>E: Invoke(m1/t0)
  E->>L: commit intent m1/t0
  E->>X: call with idempotency key and credential
  X-->>E: result
  E->>L: record fact
  E-->>A: result m1/t0
  A->>E: Yield(approval)
  E->>L: commit wait
  E->>H: Suspend(actor)
  Note over E,A: later: an answer is a fact, the run wakes
  E->>H: Resume(actor)
  E->>A: reopen stream; chain matches, send only later ops
```

### 4.5 One logical execution across technologies

A goal-path step that calls a Wasm capability:

```mermaid
sequenceDiagram
  participant E as Engine
  participant L as Ledger
  participant R as Release store
  participant W as wasm worker (wazero)

  E->>L: commit op (AUTHORIZED) with requested_digest
  E->>R: binding of capability in the pinned release
  E->>L: mark DISPATCHING (fenced by epoch)
  E->>W: Run(digest, input, limits)
  W->>W: compiled module from cache, new instance, deadline
  W-->>E: output JSON or error
  E->>L: record result, bump fact_seq
  Note over E,L: lost reply: op becomes UNKNOWN, Lookup finds nothing,<br/>capability is retry-safe, same key is dispatched again
```

The logical execution is the run row and its operations. Each operation may land on a different technology; none of them holds the run. That satisfies "must not be bound to a single physical runtime" with the mechanism the repo already has.

## 5. Security

### 5.1 Embedded Wasm is not a VM boundary, and the engine holds every tenant's credentials

The engine is the Broker: it holds "model keys, capability credentials" (`engine-and-harness.md` §2). wazero compiles guest code to machine code inside the host process by default (`NewRuntimeConfigCompiler`, `config.go:235`); its v1.10.1 notes mention "Always use W^X if possible for security". A compiler or runtime defect would give guest code the address space of whatever process embeds it. In the engine, that address space contains credentials of all accounts.

**Therefore: customer or agent-generated Wasm must not run inside the engine process in a shared pool.** I recommend three placements by trust, and building only the second one first:

| Trust class | Placement | Boundary |
|---|---|---|
| Platform-signed modules | In the engine process (in-process `Runner`) | Wasm only; acceptable because the code is ours |
| Customer modules | A `wasm` worker role of the data-plane binary: no database role, no secrets, no egress except the reply to the engine; pod-level hardening by Kubernetes | Wasm plus process plus network policy |
| Agent-generated or hostile code; customers that require it | wazero inside a Substrate actor (model 3) | Wasm plus gVisor or microVM |

The role pattern is ADR 0011's, so the worker is a deployment option of the existing binary, not a new product. The cost is one loopback or in-cluster hop per call; by F4 that is probably small against the ledger commits (unverified; B1 and B2).

wazero's interpreter (`NewRuntimeConfigInterpreter`, `config.go:242`) removes generated machine code and with it one class of defect, at a speed cost I have not measured. It is an option for the first placement, not a replacement for the process boundary.

### 5.2 Requirement by requirement

| Requirement | Mechanism | Status |
|---|---|---|
| Default-deny permissions | wazero grants no filesystem, environment, sockets, real clock or entropy unless configured | Verified in source |
| Tenant and principal isolation | One instance per call, never reused across accounts; modules resolved only from the run's pinned release; row-level security on artifact rows; for sandboxes, Substrate's per-actor segregation | Design; Substrate segregation "Met", per-actor encryption "Future" |
| Explicit host functions | None in version one. Later, the only host interface is the harness message set | Design |
| CPU, memory, time limits | Memory pages per runtime; wall-clock deadline; concurrency semaphores. No instruction metering exists in wazero | Verified; CPU fairness is weaker than a cgroup |
| Filesystem and network | None for Wasm. For sandboxes: Substrate default-deny egress through its gateway | Verified in docs |
| Credential mediation outside the workload | Engine as Broker for every `Invoke`. For code that makes its own HTTP calls in a sandbox: Substrate header replacement | Two mediators; see 5.3 |
| Artifact integrity and provenance | sha256 digest in the release, verified at publish, at fleet delivery and at load (the pattern of `fleet.VerifyDigest`, `types.go:196-202`, and the database trigger on `compiled_releases`) | Reuse; signature verification on import is new |
| Auditing and observability | Every call is a ledger row and a span; binding type as the metric label | Reuse |
| Cancellation | `endOnStop` already cancels the call context (`engine.go:772`); wazero honours it only with `WithCloseOnContextDone` | Needs the option set |
| Resource exhaustion | Input and output byte caps, module size cap, compile on publish (reject modules that fail to compile), compilation cache bounded per account | Design |

### 5.3 Two credential mediators, one rule

The engine mediates credentials for everything that goes through `Invoke`. Substrate's egress gateway mediates for code that opens its own connections (a coding agent running `git push`). Both are needed, for different workloads. The rule that keeps the ledger honest: **an effect that Robotelos must account for goes through `Invoke`; direct egress from a sandbox is allowed only to hosts a policy names, and is recorded as not accounted for by the ledger.** ADR 0002 d.5 already says a bring-your-own-code image "routes egress through a Broker-owned endpoint or is denied by network policy"; Substrate's replaceable egress enforcement point is the place to implement "Broker-owned" later. Today only header-level callouts are available there, as "experimental" (`docs\security\extensibility.md`).

### 5.4 Substrate limits to design around

- **Ingress.** Any allow-listed client may reach any actor. The engine role must be the only allow-listed identity, and tenants must never receive an ingress identity.
- **Authorization granularity.** The atespace is the finest boundary. Decide whether an account maps to an atespace (stronger separation, more objects) or all Robotelos actors share one with the engine as sole client. I recommend one atespace per dedicated-pool account and a shared one otherwise, matching ADR 0014 d.4.
- **Snapshots contain memory.** Anything in an actor's memory is in its snapshot. The harness must hold no credentials, which ADR 0002 already requires.
- **Per-actor snapshot encryption is "Future".** For regulated accounts this is a stated gap in Substrate, not something Robotelos can close.

## 6. Durability and performance

### 6.1 Durability

Nothing changes in the model: the Operation ledger is the only authority.

| Execution model | Idempotency and recovery |
|---|---|
| Native | Provider honours the key and answers `Lookup` (the `reminder.create` pattern) |
| Embedded Wasm, pure | No effect exists; `UNKNOWN` resolves by re-dispatch under the same key |
| MCP | No lookup; read-only tools retry, others stop the run with a report (ReAct plan) |
| HTTP with receipts | Lookup by key |
| Sandbox agent | Harness rebuilt from the transcript; chain handshake (ADR 0002 d.8); divergence leads to `PAUSED` |

**Substrate snapshots.** A `MEMORY` snapshot is a cache: if the chain a resumed harness reports matches the ledger, the engine sends only later operations; if not, the harness is rebuilt from the transcript. That keeps the brief's rule that snapshots must not replace logical durability.

**The exception is a workspace.** Files a coding agent wrote exist only in the actor's rootfs or volumes; the transcript cannot rebuild them. I recommend an explicit operation, for example `workspace.checkpoint`, whose recorded result is a Substrate snapshot tag (tags are immutable and outlive the actor, `architecture.md` Phase 3). Then the ledger says which workspace state belongs to which position, and a lost snapshot is a known, reportable condition (`PAUSED` with a reason) instead of silent divergence. This needs its own ADR and is only relevant once workspace agents are in scope.

### 6.2 Performance: what is known

| Question | Known | Unknown, and the test |
|---|---|---|
| Ledger cost per operation | At least three commits (F4) | Milliseconds per operation: B0 |
| wazero compile time | Cached across runtimes by design | Per-module cost for Go, TinyGo and Rust guests: B1 |
| wazero instantiate and call | Extism's README says wazero "is very fast in initializing modules" (claim) | B1; a standard-Go `wasip1` guest starts the Go runtime on every instantiation, which I expect to dominate |
| Loopback hop to a wasm worker | Not measured | B2 |
| MCP call | One session per call (`client.go:101`), so a connection and initialize handshake each time | B3; the ReAct plan defers a session cache until measured (Q8) |
| Substrate resume | "less than 400ms" (claim) | B4 with the in-tree phase breakdown tooling |
| Kubernetes pod start | Not measured; Substrate's own rationale calls "a couple of seconds" unacceptable for short work | Not needed if no per-call pods exist |
| Streaming output | The harness contract is unary; the protocol builds only `progress` ephemerals, `token_delta` is not built (`REACT-STRATEGY-PLAN.md` §0.14) | Design work, not a benchmark |

**Voice.** The voice gateway talks to the gateway role over the conversation protocol (`engine-and-harness.md` §4). The latency-critical path is turn handling and the interpreter and narrator model calls. Capability calls happen in the engine, after the turn is accepted, between model calls. Inference: no execution-model choice in this study sits on the audio path. A sandbox resume of hundreds of milliseconds would matter only if an agent run in a sandbox had to answer inside a voice turn; keep such agents off the first-response path or keep their actor resumed for the length of the call. Confidence: medium; it depends on how voice turns will use ReAct, which is not designed yet.

**Density.** Three numbers are needed before any density claim: instances per core for Wasm calls at a given deadline, actors per worker for Substrate at Robotelos's actual idle ratio (which requires suspend on `Yield`), and engine runs per replica. None exists today.

## 7. Control-plane integration

**Reuse, in the order a capability travels:**

1. **Definition.** A `Capability` resource applied with `robotelos apply -f` like `Agent` and `AgentRollout` (ADR 0018 d.14), with labels, generation preconditions and audit as every other kind. UI, CLI, MCP and API come from the same resource path.
2. **Artifact.** For Wasm: bytes stored by sha256 in the control database at publish, with a size cap. Publish compiles the module once with wazero to reject invalid or oversized modules, and rejects imports outside `wasi_snapshot_preview1`.
3. **Release.** `releases.Compile` adds `capabilities[]` with contract, binding and artifact digest to the release text. It stays pure and content-addressed; bytes are referenced by digest, never embedded.
4. **Rollout.** Unchanged. A capability change is a new agent release, so canary, blue/green, rollback and pinned conversations (ADR 0018 d.16) apply to capabilities for free.
5. **Distribution.** Fleet sync delivers the release as today. Blobs need one new path: the fleet agent fetches a blob by digest, verifies it, and stores it next to the release store. `Applied` then means "release and all its blobs are present", the same rule ADR 0014 d.5 states for images.
6. **Runtime.** The engine or wasm worker loads by digest and compiles through the cache.

**OCI registries.** The repo has no OCI client and no blob store (search for `oras`, `cosign`, `sigstore`, `objectstore` in Go sources and `go.mod`: no match). Wasm modules for pure functions are small. PostgreSQL by digest reuses row-level security, backup and the digest trigger pattern, and adds no infrastructure. I recommend OCI only as an import source later (`artifact: oci://...@sha256:...`, copied in at publish with the signature check recorded as provenance), and as the natural format for sandbox images, which Substrate pulls itself.

**Policy.** Two levels, both data: per-account policy for which binding types and limits an account may use (missing today: "every account may use the catalog"), and per-capability limits in the binding. The engine enforces the lower of the two.

**Genuinely missing in the control plane:** the `Capability` resource and its store; binary artifact storage and the blob path in fleet sync; release schema fields; per-account execution policy; a data-plane secret resolver (also needed by the ReAct plan, Q5).

## 8. Roadmap, tests and benchmarks

### 8.1 Incremental roadmap

| Phase | Content | New technology | Depends on |
|---|---|---|---|
| 0 | ReAct strategy with the in-process step executor (`Model/Invoke/Emit/Yield`), `mcptools` provider, connections and secret resolver | None | Owner's answers to the ReAct plan |
| 1 | Capability as a control-plane resource; release-scoped catalog (ADR-MA-004); bindings `native`, `mcp`, `http`; per-account policy | None | Phase 0's provider-by-binding pattern |
| 2 | Measurements B0 to B3; spikes S1 to S3 | None | Nothing; can start now |
| 3 | Pure-function Wasm capabilities: artifact store, blob path, `wasmcap` with in-process runner for tests, wasm worker role for production | wazero (already present) | Phases 1 and 2 |
| 4 | Harness stream as a transport of the step executor; heartbeat or async operation; `agent.run` as child run; Substrate provider with suspend on `Yield`; hardened `wasmhost` under the extended conformance suite | Substrate (already present) | Phase 0 |
| 5 | Workspace agents with recorded checkpoints; platform-hosted MCP servers as actors; wazero inside an actor for hostile code | None new | Phase 4 and an ADR |
| Later, on evidence only | Component Model; runwasi | Wasmtime or runwasi | A named trigger from sections 3.3 and 3.6 |

After phase 1 a customer can already publish a capability without a core change, through MCP or HTTP. Phase 3 adds the digest-pinned pure function. That ordering tests the owner's hypothesis cheaply: if phase 1 covers the demand, phase 3 can wait.

### 8.2 Experiments I could not run

| Id | Smallest test | Pass criterion |
|---|---|---|
| B0 | Engine scenario on PostgreSQL with a no-op provider, 1,000 operations | Median and p99 per operation; this is the floor for every execution model |
| B1 | Go benchmark: wazero v1.12.0, shared compilation cache, three guests (standard Go, TinyGo, Rust) that echo 1 KiB of JSON; measure compile, instantiate plus call, with and without `WithCloseOnContextDone` | Numbers per guest; decide whether standard-Go guests are acceptable |
| B2 | Same call through a loopback gRPC hop to a second process | Added latency against B1 and against B0 |
| B3 | `mcpclient.CallTool` against `mcpmock`, one session per call, 1,000 calls | Decide ReAct Q8 (session cache) |
| B4 | Substrate suspend and resume with the harness image on the kind cluster, using `docs/dev/suspend-resume-phase-breakdown.md` | p50 and p95 against the 400 ms claim, on v1.0.1 |
| S1 | Hostile modules against the runner: infinite loop, `memory.grow` to the cap, 1 GiB of stdout, deep recursion, a module importing an unknown host function | Each ends within its limit; the process survives; other calls are unaffected |
| S2 | A long-lived bidirectional stream through `atenet-router` across idle periods and across suspend and resume | Either it survives or the reopen path is proven (ADR 0002 open question, spike S4 there) |
| S3 | Determinism: the same module and input 1,000 times on two machines | Identical output bytes |

### 8.3 Representative end-to-end scenarios

1. **Publish and use without a core change.** Apply a `Capability` bound to an MCP tool, publish an agent version, roll out; a conversation's plan uses it; the engine binary is unchanged.
2. **Pure Wasm in a goal plan.** A plan step calls `invoice.validate` (Wasm); the fact it produces satisfies a typed input of the next step (an MCP action).
3. **Crash between dispatch and record on a Wasm operation.** The run completes after restart; the ledger shows two attempts and one result.
4. **Hostile module.** S1 through the whole stack; the run stops with a report; another account's calls on the same worker are within their latency bound.
5. **Rollback.** A canary release with a new module digest is aborted; pinned conversations keep the candidate, new ones get the stable digest.
6. **Mixed execution.** One run uses a native capability, a Wasm capability, an MCP tool and a delegated sandbox agent; killing the engine, the wasm worker and the actor at different points never repeats a recorded effect.
7. **Suspend on wait.** A sandbox agent yields for approval; the actor is `SUSPENDED` in Substrate within a bound; the answer resumes it; the chain handshake sends only later operations.
8. **Snapshot loss.** Delete the actor's snapshot while it waits; the run recovers from the transcript, or pauses with a reason if a workspace checkpoint is missing.
9. **Credential never in the workload.** A scan of the wasm worker's memory and of an actor snapshot finds no secret used during the run.
10. **Tenant isolation.** A release of account A that references the digest of account B's module is refused at compile and again at load.

## 9. Architecture Decision Records (proposed)

Consolidation note, 2026-11-25: ADR-X1 to X8 below are the study's proposals in the study's words. They were accepted with section 12 and are now recorded as ADR 0019 (X2, limited to `goal_task`) and ADR 0022 (X1, X3 to X8); see the table at the top. Cite the numbered ADRs, not the X ids.

**ADR-X1: `engine.Provider` is the Execution Provider; `hosts.ExecutionHost` is the Sandbox Provider and sits only behind agent runs.**
Alternatives: a sandbox layer for all models; a provider-selection package. Rejected: one implementation each, and AGENTS.md forbids such seams. Consequence: delete or fill `execution/providers` and `execution/runs`.

**ADR-X2: Capability contracts are control-plane resources; bindings are resolved into the release.**
Confirms ADR-MA-004. Alternatives: run-time discovery (not reproducible), catalog in code (today; blocks the objective). Consequence: release schema change; providers keyed by binding type.

**ADR-X3: Embedded Wasm uses wazero directly, `wasip1`, JSON over stdio, no host functions in version one.**
Alternatives: Extism (its HTTP function bypasses the Broker; stale release; own calling convention), Wasmtime (Rust; cgo or sidecar). Trade-off accepted: no typed interface at the Wasm boundary; validation happens in the engine against the contract.

**ADR-X4: Customer Wasm does not run in the credential-holding engine process.**
A `wasm` worker role without credentials runs it; hostile code runs inside a Substrate actor. Trade-off: one hop per call, to be measured (B2).

**ADR-X5: No runwasi, no SpinKube, no "Remote Wasm" execution model.**
A Wasm service in a pod is a Remote Service. Runwasi is not a Substrate backend. Revisit on a measured need for platform-hosted always-on stateless services.

**ADR-X6: Component Model and WIT are deferred; JSON Schema plus port types stay the only authoritative type system.**
Triggers to revisit are listed in section 3.6. If adopted, WIT is generated, not authored.

**ADR-X7: Substrate snapshots are a cache; workspace state is recorded by an explicit checkpoint operation.**
Alternatives: treat snapshots as truth (AX's apparent model; contradicts ADR 0002), forbid workspaces. Consequence: an ADR for workspace agents before phase 5.

**ADR-X8: Wasm artifacts are stored by digest in PostgreSQL and delivered through fleet sync; OCI is an import source.**
Alternatives: an OCI registry as a required dependency (new infrastructure, no client in the repo). Trade-off: a size cap on modules.

## 10. Back to the ReAct plan

Consolidation note, 2026-11-25: read this section together with 10.1. Owner decision O2 supersedes its two statements that share a provider between the ReAct path and the capability layer.

**Where the ReAct loop sits.** It is a strategy inside the Engine, the owner's "Agent Harness" box, beside `goal_task`. It is platform code and needs no sandbox; `REACT-STRATEGY-PLAN.md` §2b reached the same conclusion and I agree.

**Where its tools sit.**
- MCP tools are the Remote Service column, through the `mcptools` provider over `mcpclient`. Each call is an Operation `m<k>/t<i>`.
- Skills are not an execution model. They are pinned instruction text in the release (Control Plane: Definitions and Versions), and `fetch_skill` is a settled operation with no external call. A skill that ships executable scripts would belong to the Stateful Sandbox column; that is out of scope in the plan and should stay so until phase 5.
- A future Wasm capability appears to the ReAct loop as one more tool whose binding type is `wasm`. Nothing in the loop changes.

**Does the previous recommendation still hold?** Yes, with higher confidence. This study adds three reasons:
1. The message set is the only host interface a Wasm guest with effects should ever get (section 4.3). Building the executor first means the Wasm harness and the Substrate harness later plug into something that already works.
2. The executor is where binding-based provider lookup lives, so phase 1 of this roadmap builds directly on ReAct slices 2 and 4.
3. The remote path needs the heartbeat or asynchronous operation state (F3), suspend on `Yield` (F5) and a stream contract that does not exist (the proto is unary). None of that is needed for the first ReAct answer.

One correction (rewritten by the consolidation, 2026-11-25): an earlier revision of the ReAct plan cited the Substrate pin as `v1.0.0-rc.1` in a section "§2b" that revisions 3 and 4 no longer have. `go.mod:29` pins `go.ate.dev/substrate v1.0.1`, and the ReAct plan now says so (its section 2, fact 2). The stale text that remains is `features/local-development.md:150` ("`go.ate.dev/substrate v1.0.0-rc.1`"), as F7 says. The statements about Substrate made here (no Wasm class, explicit suspend) were verified on v1.0.1.

One addition to the ReAct plan (**superseded, see 10.1**): make the tool operation's provider key the binding type from the start (`mcp`), not a ReAct-specific constant, so that customer capabilities in the goal path and tools in the ReAct path share one provider and one policy check.

### 10.1 Effect of owner decision O2 on this section (consolidation, 2026-11-25)

After this study the owner decided (O2, recorded as ADR 0020): **`react` and `goal_task` are two separate strategies that must stay comparable.** `react` uses Skills and MCP tools only and never sees semantic capabilities or the capability catalog. `goal_task` owns the capability layer of section 4.2. A capability may be implemented by an MCP tool inside the goal path through its own binding.

What this changes in the study, without changing its analysis:

| Text of this study | Status after O2 |
|---|---|
| Section 10: "make the tool operation's provider key the binding type from the start (`mcp`) ... so that customer capabilities in the goal path and tools in the ReAct path share one provider and one policy check" | **Superseded.** ReAct keeps its own tool provider, registered under the key `mcp`, with its own input format and its own policy check; the catalog stays separate too. What is shared since owner decision O14 is below the providers: server resource and binding, serving connection, secret resolver, client and the runner of one call (ADR 0020 decision 9) |
| Section 10: "A future Wasm capability appears to the ReAct loop as one more tool whose binding type is `wasm`. Nothing in the loop changes." | **Superseded.** A Wasm capability is a capability binding and therefore `goal_task` only. The ReAct loop sees only the pinned MCP tools and `fetch_skill` |
| Section 10, reason 2: "The executor is where binding-based provider lookup lives, so phase 1 of this roadmap builds directly on ReAct slices 2 and 4" | **Superseded for the lookup.** The binding lookup of capabilities is the goal path's and is designed in ADR 0019. The step executor and its message set (ADR 0021) stay as recommended |
| Section 4.2: "The ReAct plan already does this for MCP with a constant capability ... and the tool identity in the input" as the pattern for `Config.Providers` keyed by binding type | The observation stands as a description of ReAct's own provider. It is no longer a shared pattern: how capability providers are keyed is ADR 0019's matter |
| Section 4.1, diagram: both strategies reach the four providers through "Binding lookup from pinned release" | Read it for `goal_task`. A ReAct run goes from the step executor to its own `mcp` provider and reads `tools[]` of the pinned release, not a capability binding |
| Section 8.1, phase 1: "Depends on: Phase 0's provider-by-binding pattern" | The dependency is gone. Phase 0 (ReAct) and phase 1 (capabilities as resources, `goal_task`) are independent tracks |
| Section 8.3, scenario 6 (mixed execution in one run) | A goal-path scenario: its MCP step runs through the goal path's own MCP binding |

What stays as written: the ReAct loop is a strategy inside the Engine and needs no sandbox; MCP tools are the Remote Service column; Skills are pinned instruction text and not an execution model; the in-process step executor comes before any remote harness (reasons 1 and 3 above).

What O2 adds and the study did not consider: the two strategies are to be **compared on the same tasks**. That needs shared measurement (the same instruments and ledger fields for tokens, model calls and outcomes) and a paired scenario, not a shared provider. It is planned in `REACT-STRATEGY-PLAN.md` section 3.14 and phase I, under the measurement authority `docs/architecture/measurement-design.md` (ADR 0028). The question how both reach one external system was answered by owner decision O14: through one MCP server and the shared connection layer, once ADR 0019 stage 2 (a capability implemented by an MCP tool) exists.

## 11. What already exists and what is missing

**Reuse as is:** `engine.Provider` and `OutcomeProvider`; the Operation ledger and `UNKNOWN` rules; `CapabilityDef` with port types; `mcpclient` with egress policy and limits; `reservation` as the HTTP receipt contract; `releases.Compile`; rollouts and canary; fleet sync and digest verification; `AgentRuntimePool`; `hosts.ExecutionHost` and the Substrate adapter; the harness conformance suite; the stdio framing; `delegation` for acting for a person.

**Reuse after change:** `harness/wasmhost` (limits, context, stderr, per-call instances); the harness proto (stream messages); `Config.Providers` (key by binding type); `catalogAndProviders` (read from the release instead of code).

**Genuinely missing:** the `Capability` resource; release-scoped catalog; binary artifact storage and blob delivery; per-account execution policy; data-plane secret resolver; the step executor with the message set; lease heartbeat or async operations; `agent.run` as a child run; suspend on wait; the wasm worker role; workspace checkpoint semantics; every measurement in section 8.2.

## 12. Decisions the owner must take

Consolidation note, 2026-11-25: the owner accepted all fourteen as recommended on 2026-11-25. The table is kept as the study presented it; the ADR that carries each decision is named in the table at the top. Decision 1 was narrowed afterwards by O2: the capability layer belongs to `goal_task` only (ADR 0019, ADR 0020; section 10.1).

| # | Decision | Recommendation | Confidence |
|---|---|---|---|
| 1 | Make capabilities control-plane resources resolved into the release (accept ADR-MA-004) before any Wasm work? | Yes. It is the precondition for the whole objective | High |
| 2 | Keep two abstractions as they exist (`engine.Provider`, `ExecutionHost`) and add no third? | Yes; remove the two empty packages | High |
| 3 | Adopt runwasi or SpinKube? | No. Remove "Remote Wasm" as an execution model from the picture | High for now, medium long-term |
| 4 | Extism or wazero directly? | wazero directly | Medium-high |
| 5 | Scope of embedded Wasm version one: pure functions without host functions? | Yes; code with effects is agent code and uses the message set | Medium-high |
| 6 | May customer Wasm run inside the engine process? | No. Use a credential-less wasm worker role; hostile code inside a Substrate actor | High on the risk, medium on the cost until B2 is measured |
| 7 | Component Model and WIT now? | No; JSON Schema plus port types remain the only type system | High |
| 8 | Wasm artifact storage: PostgreSQL by digest, or an OCI registry? | PostgreSQL first, OCI as import source later | Medium |
| 9 | Substrate for stateful sandboxes, with snapshots as cache only? | Yes, behind `agent.run` as a child run, with suspend on `Yield` from the first slice | Medium-high; resume cost unmeasured |
| 10 | Are workspace agents (coding, browser) in scope, which requires the checkpoint ADR? | Not before phase 4 is done; decide then | Medium |
| 11 | Account-to-atespace mapping in Substrate | Shared atespace with the engine as the only ingress client; own atespace for dedicated-pool accounts | Medium |
| 12 | In-process step executor with the harness message set before any remote harness? | Yes; unchanged from the previous review | High |
| 13 | Run benchmarks B0 to B3 before committing to phase 3? | Yes. If B0 shows the ledger dominates, "low invocation overhead" is not an argument for in-engine embedding | High |
| 14 | Rename the "Agent Harness" box in the picture to "Engine" to end the clash with `harness/`? | Yes | High |

### Critical Files for Implementation

Paths are relative to the repository root.

- `runtime/dataplane/engine/types.go` (the `Provider` seam, `Call`, `Config.Providers`)
- `runtime/dataplane/engine_role.go` (`catalogAndProviders`: where the compiled-in catalog must become release-driven)
- `runtime/internal/controlplane/releases/compile.go` (release schema: capabilities, bindings, artifact digests)
- `harness/wasmhost/transport.go` (the wazero host that needs limits, context handling and per-call instances)
- `runtime/dataplane/internal/execution/hosts/contracts.go` (`ExecutionHost`: the Sandbox Provider, including the unused `Suspend`)
