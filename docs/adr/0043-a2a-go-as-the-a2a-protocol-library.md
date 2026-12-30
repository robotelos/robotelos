# ADR 0043: a2a-go as the A2A protocol library, behind one package

- **Status:** Proposed, 2026-12-05. Decision D4 of [a2a-migration-plan.md](../architecture/a2a-migration-plan.md). Needs the owner's answer.
- **Implemented:** no.
- **Date:** 2026-12-05
- **Scope:** Whether and how Robotelos uses `github.com/a2aproject/a2a-go/v2` to serve and call A2A 1.0. Not the mapping of A2A to goals and runs (the plan, section 4), and not where a call's conversation comes from ([ADR 0044](0044-a2a-task-calls-use-a-direct-conversation.md)).
- **Depends on:** [ADR 0002](0002-engine-owned-progression-and-operation-ledger.md), [ADR 0006](0006-opentelemetry-api-in-core-packages.md), [ADR 0008](0008-license-strategy.md), [ADR 0009](0009-genkit-for-model-access-tools-and-skills.md).
- **Evidence:** Centrifugo documentation read on 2026-12-05 through a subagent (two long pages only partly); spike tests in a scratch module (see Open questions); a2a-go v2.9.0 (2026-11-17): `go.mod`, `STABILITY.md`, `CHANGELOG.md`, `LICENSE`, GitHub tags and releases, read on 2026-12-05. A scratch module outside the repository built the packages `a2a`, `a2aclient`, `a2asrv` and `a2agrpc/v1` with Go 1.27.4. This repository's `go.mod` (Go 1.27.0, gRPC v1.85.0, protobuf v1.36.12, otel v1.47.0, x/sync v0.25.0, x/net v0.62.0) and `scripts/dependency-licenses.ps1` (allowed list) were read. Not run: `go mod tidy` and the license tool in this repository, `make check`. Genkit Go has no A2A support that I found by search; ADK Go's A2A launcher is tied to its agent loader and session service (quickstart read, its source not).

## In short

**Problem.** Robotelos wants to speak A2A, a protocol for calls between agents. Writing its bindings, cards and streams by hand is work the project avoids, but a library that owns task state would compete with the engine.

**Options.**

- Write the protocol by hand
- Use a2a-go for the wire only (chosen)
- Use Genkit or ADK Go for A2A

**Decision.** a2a-go translates the messages, and only one package imports it. A task is a goal and its run, so the engine's ledger stays the record of its state. Streams follow the conversation journal in PostgreSQL, not the queues of the library.

## Context

Robotelos wants A2A for task-based agents ([plan](../architecture/a2a-migration-plan.md)). A2A 1.0 has three bindings, a card with signatures, streaming, push notifications and a tenant field. Writing that by hand is the work the project decided not to repeat for models (ADR 0009). The engine must stay the owner of progression, fencing and the ledger (ADR 0002); a library that owns task state or the loop would compete with it.

## Decision

1. **Use a2a-go as the library for the A2A wire.** Server: `a2asrv` with one `AgentExecutor` that translates into engine commands. Client: `a2aclient` for outbound calls. Card signing and verification: `a2acrypto` if it meets the card tests of the plan (M1), otherwise a small Go package.
2. **One package imports it.** The binding lives in its own package (working name `a2abinding`) outside `protocol/`, `protocol/server` and `protocol/client`. Nothing else imports a2a-go. The core packages keep their rule of ADR 0006. `internal/architecture` gets a test that fails if another package imports it.
3. **The engine's ledger is the source of truth for task state.** a2a-go's task store, work queue and event queue are used only as in-process plumbing or as a read view, never as the record of a task. A task is a goal and its run (plan, section 4).
4. **Pin an exact version** and read `CHANGELOG.md` for each upgrade, because behaviour changes may land in minor releases (v2.9.0 lists several). Use `A2AGODEBUG` only as a temporary opt-out, as its policy allows for two minor releases.
5. **Conditions before the first merge:** run `pwsh scripts/dependency-licenses.ps1` and `make check` with the dependency added; record the result in this ADR; confirm `go mod tidy` leaves no downgrade of an existing module.
6. **No Genkit or ADK Go for A2A.** Genkit has no A2A support found; ADK Go's A2A path assumes its runner and sessions.
7. **Streaming and re-attach run on the conversation journal, not on a2a-go's queues.** `SendStreamingMessage` and `SubscribeToTask` follow the task's conversation journal in PostgreSQL from a cursor, woken by the same commit `NOTIFY` that MCoP streams use (`runtime/internal/conversations/postgres`), and translate journal events into A2A status and artifact events. Any gateway or engine node can serve any stream, and a stream that ends can be resumed on another node. The executor only starts work and follows the ledger; it holds no state that another node needs.
8. **No Centrifugo for A2A delivery.** It would add a second delivery path next to the journal, with weaker guarantees (see Alternatives). Revisit only if A2A needs fan-out to very many browser or mobile viewers of one task.

## Merge conditions: results so far (2026-12-05, branch `feat/a2a-binding`)

- `pwsh scripts/dependency-licenses.ps1`: all dependency licenses are on the allowed list.
- `go mod tidy`: adds `github.com/a2aproject/a2a-go/v2 v2.9.0` and `golang.org/x/mod v0.42.0` (indirect); no existing module is downgraded.
- `go test -race` of `runtime/dataplane/internal/a2abinding` and `internal/architecture`, and `golangci-lint` on both: pass. `make check` was not run.
- The import guard of decision 2 exists: `internal/architecture/a2a_import_test.go`.
- This ADR is still Proposed; the branch must not merge before the owner accepts it.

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
- **Centrifugo (or similar pub/sub server) for A2A streams.** Rejected, from its documentation (not tested). Between its nodes delivery is at-most-once, and its history is described as a cache, not a source of truth; recovery returns the whole gap or nothing, so a durable journal and cursor replay would still be needed. Its PostgreSQL broker is marked experimental. It speaks its own client protocol, while A2A clients expect JSON-RPC events over SSE, so a proxy would be needed. It is one more service to run, and several features (per-namespace engines, rate limits, token revocation) are in the paid PRO edition. Our Postgres path already gives durable, cursor-resumable streams on any node.
- **a2a-go's cluster mode** (work queue, event queue manager, task store). Rejected as the record: experimental, and it would make a second store of task state next to the ledger (decision 3).
- **Vendor or fork a2a-go.** Not needed while the pin and the single import point hold.

## Open questions

- **Spike result, 2026-12-05 (scratch module, not in the repository, a2a-go v2.9.0 default non-cluster handler):** an executor that follows an external ledger streams intermediate artifacts over JSON-RPC and stays open until the engine finishes (passes). After a simulated process loss, a second handler sharing the task store reports the task as `WORKING` forever; its `SubscribeToTask` returns one snapshot and ends, and nothing resumes or completes the task (fails). a2a-go's experimental `WithClusterMode` was not tested. Decision 7 removes the dependency on it.
- **Two-process spike, 2026-12-05 (scratch module, not in the repository; models the MCoP pattern with its own `journal` table and `pg_notify`, not the real store):** PostgreSQL 16, one engine process and three gateway processes, each serving A2A 1.0 JSON-RPC/SSE with a2a-go and overriding `SendStreamingMessage`, `SubscribeToTask` and `GetTask` to fold and follow the journal from a cursor; the nodes share no task store. After `kill -9` of node A at step 2, `SubscribeToTask` on node B returned a snapshot with steps 1 and 2, then live steps 3 to 5 and `COMPLETED`: exactly 1 to 5, no gap, no duplicate. A node that never saw the task returned `COMPLETED` with 5 artifacts from `GetTask` after the work finished with no node attached. Two subscribers on different nodes saw the same ordered sequence. Live events arrived about 1 ms after the insert, so `NOTIFY` woke the streams, not the 5 s poll. Not covered: the real store, cursors, fencing and authorization (M3); lost notifications; load; separate hosts. Findings for M3: the library's executor and task store are not used, so three `RequestHandler` methods are ours; a2a-go's client does not resubscribe by itself after a dropped stream, so the caller must call `SubscribeToTask` again.
- `a2acrypto`: its own test suite passes (ES256, Ed25519, JCS canonicalization, tampered card, JWKS resolver, golden signatures). It supports only ES256, RS256 and EdDSA. Whether this meets the card cases of the plan is not yet checked against the plan's list.
