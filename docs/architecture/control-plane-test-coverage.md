# Control plane test coverage: unit only and with the integration tests

> Status: HISTORICAL (record) | 2026-11-25 | Coverage measurement of 2026-11-19; the numbers were not rerun. The gate itself is `.testcoverage.yml` and the section "Coverage" of `AGENTS.md`. Path pinned by `.testcoverage.yml`.

Measured on 2026-11-19 on `feat/web-on-control-plane` (the steps 2 to 5 of the port).

**Since 2026-11-19 the gate counts the integration tests** (owner decision). `make coverage` runs
`go test -tags=integration -covermode=atomic -coverpkg=./... -coverprofile=cover.out ./...` and checks the floors of
`.testcoverage.yml` in shards, with `GOFLAGS=-tags=integration` so the checker can load the packages that exist only
with the tag. It needs Docker (Testcontainers) or `ROBOTELOS_TEST_DATABASE_URL`, like `make test-integration`. Wall clock on a
laptop: about 3 minutes before (unit tests only), about 10 minutes now (8 for the tests, 2 for the floors).
The result of that run: total 89.9 % (floor 75 %), every package at or above its floor.

What stays excluded, and why: generated code (`*.pb.go`, `*.pb.gw.go`, `api/robotelos/*/v1`), the command entry points
(`cmd/`), the Test SDK and the end-to-end tests (`controlplane/platformtest`, `controlplane/e2e`), and
`controlplane/accounts`, which is not excluded for lack of a database but because with its integration tests counted it
stands at 46 % (50 % is the floor): `invitations.go` has no test at all and `members.go` half of one. That needs tests,
not an exclusion; the exclusion goes when they exist.

## Why the numbers below differ (the situation before the change)

The gate used to run `go test` without `-tags=integration`. The tests of the services that need PostgreSQL carry that
tag, so it compiled and counted none of them, and those packages were excluded from the gate by regex for that
reason. The integration tests exist (real PostgreSQL, the locks, the permissions in row level security, the API, the
MCP tools and the CLI) and they cover most of the code once they are counted.

## The command

```bash
# unit tests only
go test -count=1 -covermode=atomic -coverpkg=./... -coverprofile=unit.out ./...
# unit and integration tests (needs Docker for the PostgreSQL containers)
go test -tags=integration -count=1 -p 2 -covermode=atomic -coverpkg=./... -coverprofile=all.out ./runtime/...
go tool cover -func=all.out
```

Statements per package, a block counted once however many test binaries run it (`-coverpkg=./...`, so a test in
another package counts for the code it drives). The figures are not the gate's per-shard figures.

| Package | Unit only | Unit and integration |
|---|---:|---:|
| `controlplane/models` | 15.3 % | 84.7 % |
| `controlplane/prompts` | 15.6 % | 86.2 % |
| `controlplane/skills` | 9.8 % | 85.9 % |
| `controlplane/mcpservers` | 10.1 % | 84.5 % |
| `controlplane/secretintake` | 0.5 % | 86.1 % |
| `controlplane/secretstore` | 76.8 % | 76.8 % |
| `controlplane/platformapi` | 7.4 % | 77.8 % |
| `controlplane/core` | 12.5 % | 85.0 % |
| `controlplane/authoring` | 60.0 % | 100.0 % |
| `controlplane/releases` | 94.3 % | 95.2 % |
| `controlplane/promptpatch`, `skillpatch` | 90.0 %, 100 % | 90.0 %, 100 % |
| `promptcontract` | 91.7 % | 91.7 % |
| `mcpapi` | 89.6 % | 89.6 % |
| `mcpclient` | 92.3 % | 92.8 % |
| `cmd/robotelos` | 63.2 % | 80.5 % |

## What is least covered with the integration tests

No function of the five services is below 50 %. The ones below 70 %: `nameTaken` of prompts, models and MCP servers
(the branch that is not the unique violation), `secretintake.linkFailure`, `secretstore.Delete` (the branch for a file
that is gone), `mcpservers.nonNil`, `prompts.insertVersion`, the constructors `New` of prompts and skills (their
refusal of a missing pool) and `models.readStored`. Below 85 % there are the `Delete` and `duplicateOnce` paths, the
`finish` and `load` helpers and the fingerprints (`versionFingerprint` and `rowFingerprint`, whose error branch cannot
be reached with a valid spec).

## What this means for the gate

Counting the integration tests would put every one of these services above the floor of 50 % per package without
any exclusion. That changes how the gate runs (a PostgreSQL container in the coverage job and a merge of the
profiles), so it needs the owner's decision; it is not done here.
