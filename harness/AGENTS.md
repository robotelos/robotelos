# AGENTS.md (harness)

Instructions for working in `harness/`. The Harness contract is `api/proto/robotelos/harness/v1/harness.proto`. Do not hand-edit generated code under `api/robotelos/harness/v1/`.

## Design rules

- The harness holds no authoritative state. Durable progress lives in the engine's PostgreSQL records (ADR 0002). Do not add in-memory state that must survive a restart or a restore.
- After a restore, rebuild state from the recorded transcript, not from memory.
- On replay divergence, follow ADR 0002: pause the execution with a reason. Do not fail it silently.

## Verify

- Every new transport implementation must pass the shared conformance suite in `harness/conformance`.
- The conformance suite also builds and runs the WASI transport. A standalone check: `GOOS=wasip1 GOARCH=wasm go build -o <scratch path outside the repo> ./harness/cmd/harness-wasm`.
