# ADR 0038: a2a-go as the A2A protocol library, behind one package

- **Status:** Proposed, 2026-12-05. Decision D4 of [a2a-migration-plan.md](../architecture/a2a-migration-plan.md). Needs the owner's answer.
- **Implemented:** no.
- **Date:** 2026-12-05
- **Scope:** Whether and how Robotelos uses `github.com/a2aproject/a2a-go/v2` to serve and call A2A 1.0. Not the mapping of A2A to goals and runs (the plan, section 4), and not where a call's conversation comes from ([ADR 0039](0039-a2a-task-calls-use-a-direct-conversation.md)).
- **Depends on:** [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md), [ADR 0006](0006-opentelemetry-api-in-core-packages.md), [ADR 0008](0008-license-strategy.md), [ADR 0009](0009-genkit-for-model-access-tools-and-skills.md).
- **Evidence:** a2a-go v2.9.0 (2026-11-17): `go.mod`, `STABILITY.md`, `CHANGELOG.md`, `LICENSE`, GitHub tags and releases, read on 2026-12-05. A scratch module outside the repository built the packages `a2a`, `a2aclient`, `a2asrv` and `a2agrpc/v1` with Go 1.27.4. This repository's `go.mod` (Go 1.27.0, gRPC v1.85.0, protobuf v1.36.12, otel v1.47.0, x/sync v0.25.0, x/net v0.62.0) and `scripts/dependency-licenses.ps1` (allowed list) were read. Not run: `go mod tidy` and the license tool in this repository, `make check`. Genkit Go has no A2A support that I found by search; ADK Go's A2A launcher is tied to its agent loader and session service (quickstart read, its source not).

## Context

Robotelos wants A2A for task-based agents ([plan](../architecture/a2a-migration-plan.md)). A2A 1.0 has three bindings, a card with signatures, streaming, push notifications and a tenant field. Writing that by hand is the work the project decided not to repeat for models (ADR 0009). The engine must stay the owner of progression, fencing and the ledger (ADR 0002); a library that owns task state or the loop would compete with it.

## Decision

1. **Use a2a-go as the library for the A2A wire.** Server: `a2asrv` with one `AgentExecutor` that translates into engine commands. Client: `a2aclient` for outbound calls. Card signing and verification: `a2acrypto` if it meets the card tests of the plan (M1), otherwise a small Go package.
2. **One package imports it.** The binding lives in its own package (working name `a2abinding`) outside `protocol/`, `protocol/server` and `protocol/client`. Nothing else imports a2a-go. The core packages keep their rule of ADR 0006. `internal/architecture` gets a test that fails if another package imports it.
3. **The engine's ledger is the source of truth for task state.** a2a-go's task store, work queue and event queue are used only as in-process plumbing or as a read view, never as the record of a task. A task is a goal and its run (plan, section 4).
4. **Pin an exact version** and read `CHANGELOG.md` for each upgrade, because behaviour changes may land in minor releases (v2.9.0 lists several). Use `A2AGODEBUG` only as a temporary opt-out, as its policy allows for two minor releases.
5. **Conditions before the first merge:** run `pwsh scripts/dependency-licenses.ps1` and `make check` with the dependency added; record the result in this ADR; confirm `go mod tidy` leaves no downgrade of an existing module.
6. **No Genkit or ADK Go for A2A.** Genkit has no A2A support found; ADK Go's A2A path assumes its runner and sessions.

## Consequences

- Wire types, JSON-RPC, REST, gRPC framing, SSE and card caching are not written here.
- A dependency that moves every one to three weeks. The pin and the single import point keep the cost of a breaking change to one package.
- a2a-go adds uuid, x/mod and x/sync for the server and client; the gRPC handler adds gRPC and protobuf, which Robotelos already uses at equal or newer versions (read from `go.mod`, not built together).
- Go 1.26 or later is required by a2a-go; Robotelos is on 1.27. Its policy allows raising the minimum to any upstream-supported Go release, which can tie our toolchain.
- The README of a2a-go is out of date on the gRPC package path (`a2agrpc/v1`, not `a2agrpc`); code, not README, is the reference.

## Alternatives considered

- **Write the A2A wire ourselves.** Rejected for now: a large surface (three bindings, signatures, streaming, push) for a protocol that is still moving; revisit only if a2a-go cannot be fenced behind one package.
- **ADK Go.** Rejected: its A2A launcher takes ADK's loader and session service; ADR 0009 rejected ADK for owning the loop.
- **Genkit Go.** No A2A support found.
- **Vendor or fork a2a-go.** Not needed while the pin and the single import point hold.

## Open questions

- Streaming and intermediate responses (`SendStreamingMessage`, `SubscribeToTask`) are required, and the library supports them natively: `AgentExecutor.Execute` returns an `iter.Seq2[a2a.Event, error]`, and events reach the task store and subscribers. The remaining check for the M0 spike is narrower: `Execute` must stay open and yield events from the ledger while the engine works, possibly in another process, and after the serving process dies another process must re-attach by task id and continue from the ledger instead of restarting the run. Not tested.
- Does `a2acrypto` meet the card signing and verification cases of the plan? Not tested.
