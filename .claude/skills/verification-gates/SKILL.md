---
name: verification-gates
description: "How robotelos's quality gates behave — make check locally, the CI jobs that run on each pull request, the PostgreSQL and benchmark steps, and what each one does and does not prove. Use when a check fails or is slow, before saying something is verified, or when asking why a file was not linted or checked."
---

# Verification gates (robotelos)

## Local

| Command | What it runs | Notes |
|---|---|---|
| `make check` | `generate-check`, `build`, `coverage`, `vet`, `lint` | The full gate. Run before reporting a change as done. |
| `go test ./...` | The platform module's tests | Add `-race` in CI; locally it needs cgo. |
| `make test-integration` | PostgreSQL tests (build tag `integration`) | Needs Docker or Podman, or `ROBOTELOS_TEST_DATABASE_URL`. |
| `make test-telemetry` | The OpenTelemetry end-to-end test against a Grafana stack | Opt-in. Fails since usage series joined its list (robotelos/robotelos#851). |
| `make test-telemetry-participation` | The dashboard and the alert rules of `robotelos-participation` against the same stack | Opt-in. |
| `make generate` | Regenerates protobuf code | Never edit generated files by hand. |
| `go -C apps/console test ./...` | The Console module's tests | Separate module, not in `make check`. |
| `pwsh scripts/check.ps1` | Build, test, vet on Windows without make | |
| `pwsh scripts/license-headers.ps1 -Fix` | Adds SPDX headers to new Go and proto files | |
| `pwsh scripts/dependency-licenses.ps1` | Checks that Go dependencies are permissive | Needs `go-licenses` v2.0.1. |

Coverage floors live in `.testcoverage.yml`. The gate counts unit and integration tests (`-tags=integration`), so `make check` needs Docker or `ROBOTELOS_TEST_DATABASE_URL`. Never lower a floor. Add tests that assert behaviour;
a test that only runs code does not count.

## CI on each pull request

`test`, `race detector` (two jobs), `golangci-lint`, `govulncheck`, `integration (PostgreSQL via Testcontainers)`,
`protobuf generation`, `reuse lint`, `source headers`, `dependency licenses`. Read a failing job's
log with `gh api repos/robotelos/robotelos/actions/jobs/<id>/logs` when `gh run view --log` returns
nothing.

## What a green result does not prove

- `make check` builds and tests the code. It does not run the engine against a live cluster.
  Substrate tests are opt-in and need a live cluster (`features/local-development.md`).
- A passing test is worth nothing until you have seen it fail for the right reason. For a bug fix,
  write the failing test first.
- A flaky test can pass or fail for reasons unrelated to the change. Rerun before deciding; if it
  fails intermittently, find the race (for example, an asynchronous span ending after the response)
  instead of raising a timeout.
- A speed-up claim needs the `benchstat` comparison (`make bench-save`, `make bench-compare`).

## Race detector

CI runs `go test -race`. Locally on Windows without cgo, the race detector is unavailable. Say so in
the report if you could not run it, and let CI be the evidence.
