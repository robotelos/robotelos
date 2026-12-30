# ADR 0022: Execution providers, sandboxes and WebAssembly

- **Status:** Accepted, 2026-11-25. The project owner accepted decisions 2 to 11 and 13 of `EXECUTION-INFRASTRUCTURE-STUDY.md` section 12 as recommended. The study ran no experiment; the measurements that decision 9 names are a condition of building, not of this decision.
- **Implemented:** partly. The two abstractions exist and are used. Nothing of the Wasm provider, the wasm worker role, `agent.run` or suspend on wait is built. The two empty packages still exist. Checked against the code on 2026-11-25 (read, not run).
- **Date:** 2026-11-25
- **Scope:** Which abstractions execute an Operation and provision an isolated environment, where WebAssembly is used and where not, and how Agent Substrate is used. Not the capability resource (ADR 0019), not the message set (ADR 0021).
- **Depends on:** ADR 0001 (Runtime, Harness, host), ADR 0002 (Broker rule, ledger), ADR 0014 (pools, delegation as an engine operation).
- **Records:** ADR-X1 and ADR-X3 to ADR-X8 of the study, section 9. ADR-X2 is ADR 0019.
- **Evidence:** read on 2026-11-25, nothing executed: `runtime/dataplane/engine/types.go` (`Provider`, `OutcomeProvider`), `runtime/dataplane/internal/execution/hosts/contracts.go` (`ExecutionHost`), `runtime/internal/execution/providers/doc.go` and `runtime/internal/execution/runs/doc.go` (both removed 2026-11-27), `harness/wasmhost/transport.go`, `go.mod` (wazero v1.12.0, Substrate v1.0.1); the study sections 1 to 6. Statements about wazero, Substrate, runwasi, Extism and the Component Model are the study's: wazero and Substrate from their source in the module cache, the others from documentation only.

## In short

**Problem.** The owner's target picture showed five execution columns (native Go, embedded Wasm, remote Wasm, stateful sandbox, remote service). The code had two abstractions, and the question was whether a third layer was needed.

**Options.**

- A sandbox layer every execution passes through
- A provider-selection package
- Two abstractions: execution provider and sandbox provider

**Decision.** There are two abstractions and no third. An execution provider runs one Operation. A sandbox provider manages an isolated environment that outlives a call, and only agent runs in a sandbox use it. A native function, a Wasm call or a remote call need no environment and don't pass through it.

## Context

The owner's target picture shows five execution columns (native Go, embedded Wasm, remote Wasm, stateful sandbox, remote service) under a capability layer. The study compared it with the repository and with the technologies named. Its findings, as far as they were verified in the code: `engine.Provider` (`Invoke`, `Lookup`) runs one Operation; `hosts.ExecutionHost` (`Ensure`, `Resume`, `Suspend`, `Inspect`, `Endpoint`) manages an isolated place that outlives a call; `ExecutionHost.Suspend` has no production caller; two packages (`execution/providers`, `execution/runs`, removed 2026-11-27) contain a doc comment only and describe a selection layer that ADR 0001 withdrew; `harness/wasmhost` runs wazero with the default configuration (no memory cap, no interruption of a running guest, guest stderr to the process's stderr) and is imported only by the conformance test.

## Decision

1. **Two abstractions, no third (ADR-X1).** `engine.Provider` is the Execution Provider. `hosts.ExecutionHost` is the Sandbox Provider, and it sits behind exactly one provider family: agent runs in a sandbox. A native function, a Wasm call and a remote call have no environment to provision and do not pass through it. No provider-selection package is added; `runtime/internal/execution/providers` and `runtime/internal/execution/runs` are removed.

2. **Embedded Wasm uses wazero directly (ADR-X3).** Guest target `wasip1`; JSON on stdin, JSON on stdout; no host functions in the first version. Its scope is pure functions: validation, mapping, transformation, business rules. A module that needs effects is agent code and gets the harness message set (ADR 0021) as its only host interface.

3. **Customer Wasm does not run in the engine process (ADR-X4).** The engine holds the credentials of every account. Customer modules run in a wasm worker role of the data-plane binary that has no database role, no secrets and no egress except its reply. Agent-generated or hostile code runs inside a Substrate actor. Platform-signed modules may run in process.

4. **No runwasi, no SpinKube, no "Remote Wasm" execution model (ADR-X5).** A Wasm service in a pod is a remote service from the engine's side and is reached like any other. "Remote Wasm" is removed from the picture as a column.

5. **Component Model and WIT are deferred (ADR-X6).** JSON Schema in the planner profile plus port types stay the only authoritative contract. If components are adopted later, WIT is generated from the capability contract and never authored beside it.

6. **Wasm artifacts are stored by digest in PostgreSQL and delivered through fleet sync (ADR-X8).** An OCI registry is an import source later, not a required dependency.

7. **Substrate is the stateful sandbox, behind `agent.run`.** An agent run in a sandbox is a child run with a durable wait (ADR 0014 decision 3), not a blocking provider call. On `Yield` the engine commits the wait and then suspends the actor.

8. **Substrate snapshots are a cache, never the record (ADR-X7).** The Operation ledger stays the only authority; a resumed harness is checked against the ledger and rebuilt from the transcript when it differs. Workspace files, which a transcript cannot rebuild, need an explicit checkpoint Operation whose recorded result is a snapshot tag. Workspace agents are out of scope until the sandbox provider is done, and need their own ADR then.

9. **Measure before building the Wasm path.** The benchmarks B0 to B3 of the study (ledger cost per Operation, wazero compile and call, a loopback hop, an MCP call with one session per call) run before any Wasm provider is built. If the ledger's cost dominates, low invocation overhead is not an argument for embedding in the engine.

10. **Substrate tenancy.** One shared atespace with the engine role as the only ingress identity; an atespace of its own for an account with a dedicated pool (ADR 0014 decision 4).

## Alternatives considered

- **A sandbox layer every execution model passes through, or a provider-selection package.** Rejected: each would be an abstraction with one implementation, which the repository rule forbids ("add an interface only where a real test or replacement seam exists").
- **Extism in place of wazero.** Rejected. Its HTTP host function would make effects that no Operation records, against the Broker rule of ADR 0002 decision 5; its last tagged release pinned an older wazero than the repository's; it brings its own calling convention. Its real advantage, guest development kits in many languages, is not needed for JSON over stdio. Whether Extism builds against wazero v1.12.0 was not tested.
- **Wasmtime, for the Component Model.** Rejected now: it is a Rust runtime, so embedding it in the Go engine needs cgo or a sidecar process; wazero cannot run components and the standard Go toolchain cannot build them. The capability contract already is the authoritative type system.
- **runwasi as a Substrate sandbox class, or beside Substrate.** Rejected. Substrate's sandbox classes are a closed set implemented by a herder binary that drives `runsc` or Kata; a containerd shim is not its extension point (read in the Substrate v1.0.1 source). Beside Substrate it would add a second lifecycle system and no new invocation path.
- **Customer Wasm inside the engine process.** Rejected: wazero compiles guest code to machine code in the host process, so a defect in the compiler or runtime would expose the address space that holds every account's credentials. The cost of the alternative is one hop per call, unmeasured (B2).
- **Snapshots as the truth for a sandboxed agent.** Rejected: it contradicts ADR 0002, where the ledger is the only authority.
- **An OCI registry as a required store for Wasm modules.** Rejected for now: new infrastructure, and the repository has no OCI client or blob store. PostgreSQL by digest reuses row level security, backup and the digest check. Its cost is a size cap on modules.

## Consequences

- Embedded Wasm is a narrow, optional technology for pure functions. It is not the plugin mechanism; third-party integrations stay remote services, because they need network and credentials.
- Wasm is not scheduled before capabilities are control-plane resources (ADR 0019 stage 2) and before B0 to B3 exist. A customer can publish a capability through MCP or HTTP first.
- `harness/wasmhost` is conformance code. Before any other use it needs a memory limit, context cancellation (`WithCloseOnContextDone`), one instance per call and captured stderr.
- wazero has no instruction metering. CPU fairness comes from deadlines and concurrency limits and is weaker than a cgroup.
- An idle actor keeps its worker until the engine suspends it; without suspend on `Yield` Substrate gives no density benefit.
- Any call behind a provider that can outlive the lease needs a heartbeat or an asynchronous Operation state first (ADR 0024 decision 5 covers the `react` case without one).
- Substrate's per-actor snapshot encryption is listed as future work upstream; for regulated accounts that is a stated gap Robotelos cannot close.

## Verification

Nothing of the target is built, so nothing proves it yet. What must exist before it is called implemented:
- B0 to B4 and the spikes S1 to S3 of the study, section 8.2 (hostile modules end within their limits and the process survives; a stream survives suspend and resume or the reopen path is proven; the same module and input give identical bytes);
- the end-to-end scenarios of the study, section 8.3, for whichever part is built (crash between dispatch and record on a Wasm Operation; suspend on wait; snapshot loss; no secret in a worker's memory or a snapshot);
- for decision 1: the two packages are gone and `internal/architecture` still passes.
All latency statements in the study are upstream claims or inferences; none was measured.

## Open points

1. Removal of the two empty packages is a code change that has not been made.
2. The wasm worker role, the blob path in fleet sync, the size cap of a module and signature verification on import are not designed.
3. Workspace agents (coding, browser) and the checkpoint Operation: decide when the sandbox provider is done (study decision 10).
4. Substrate behaviour (suspend and resume latency, a long-lived stream through its router) is unverified on a live cluster with v1.0.1; `features/local-development.md` records a verification against an older revision.
