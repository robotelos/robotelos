# Repository structure by deployment unit: plan

> Status: PLAN | 2026-12-03 | Verified: package counts and per-binary footprints were measured with `go list -tags=devtools` on 2026-12-03; the import rules were read in `.golangci.yml` and `internal/architecture`. The link footprint of every `runtime/` package was measured on 2026-12-04 (section 8); test imports and the `integration` tag are measured in section 8.1. Nothing here is built.

This plan proposes a layout in which each deployment unit has its own directory, so that "which unit may import which" is a rule about directories. It extends [ADR 0033](../adr/0033-monorepo-application-boundaries.md) and [project-structure.md](project-structure.md); it does not replace them. ADR 0033 says to move packages only when the move enforces a boundary. Every move below names the boundary it enforces.

## 1. What is true today

- One Go module, 214 packages. `runtime/` holds 121 of them (about 57 %); `protocol` 29, `voice` 15, `operator` 8, `api` 7.
- `runtime/` serves three deployment units and the CLI. Measured with `go list -deps`: the control plane links 64 module packages (35 of them under `runtime/internal/controlplane`), the data plane 65, the MCP server 11, and the `robotelos` CLI 89 (it links both planes plus the evaluation tooling).
- The data plane links four packages of `runtime/internal/controlplane`: `apiidentity`, `delegation`, `executions` (the control plane links these three as well) and `dispatch` (data plane only, so it belongs to the data plane, not to shared code; measured with `go list -deps` on 2026-12-03). The only way to allow that today is a Depguard exception (`.golangci.yml`, data-plane rule). The three shared packages have no home of their own.
- Rules live in three places, all keyed by top-level directory: Depguard blocks in `.golangci.yml`, a `forbidden` map in `internal/architecture/architecture_test.go`, `go list -deps` release tests in `internal/architecture/release_test.go`, and import tests for the agent strategies in `internal/architecture/react_test.go`. They work, but a new rule needs edits in several files.
- Go's `internal/` rule only protects the parent of the `internal` directory. `runtime/internal/...` is open to everything under `runtime/`, so the control plane's internals are visible to the data plane's code. The compiler cannot express "the API of B yes, the internals of B no" for them.
- Mains are spread over `cmd/` (6) and `runtime/cmd` (9), `protocol/cmd` (4), `voice/cmd` (3), `harness/cmd` (2), `operator/cmd` (2), `apps/console`.
- About 30 top-level directories mix deployables, libraries, clients and non-Go material (`ui`, `site`, `design`, `features`, `stress`, `tooling`, `assistant`).

## 2. Evidence from outside (primary sources, fetched 2026-12-03)

- Go's layout guide: server logic in `internal/`, commands in `cmd/<name>/main.go`, a root `internal` for packages shared by all commands; keep packages in `internal` as much as possible (<https://go.dev/doc/modules/layout>). No `pkg/` is needed: it only signals "importable", and nothing outside imports this module.
- One `go.mod` at the root is the Go team's "simplest approach"; more modules are for code that needs independent versions (<https://go.dev/doc/modules/managing-source>). Kubernetes uses many modules because it publishes them to external consumers (<https://github.com/kubernetes/kubernetes/blob/master/staging/README.md>). This repository has no such consumer. A committed `go.work` is discouraged unless the modules are tightly coupled (<https://github.com/golang/go/issues/45713>).
- `golang-standards/project-layout` says of itself that it is not an official standard; the Go team disagrees with its `pkg/` convention (<https://github.com/golang-standards/project-layout/issues/117>).
- Depguard supports per-rule `files` globs, allow and deny lists and `list-mode` (<https://golangci-lint.run/docs/linters/configuration/#depguard>). go-arch-lint (components plus `mayDependOn`) and arch-go (`shouldNotDependsOn`) are declarative alternatives; their maintenance status is not verified. Kubernetes keeps an allowlist file per directory (`import-restrictions.yaml`).
- Not found in a primary source: where generated protobuf code should live, package-by-component against package-by-layer, hexagonal layout in Go. The rules below on those points are this plan's inference, not documented practice.

## 3. Target layout (proposal)

One module stays. Each deployment unit becomes a top-level component with the same inner shape:

```
cmd/<binary>/           thin mains, one per deployable image (composition roots only)
api/                    public contracts: proto, generated Go, OpenAPI, scopes (unchanged)
client/ sdk/ ui/        public clients (unchanged)
kernel/                 working name: foundation for all components (config, httpserver, obs, entity names), filled only with what steps 3 and 4 need. `platform/` is taken: it is the Platform API client and stays.
<component>/
  <component>.go ...    the public surface other components may import (kept small)
  internal/...          everything else (compiler-enforced)
controlplane/           control-plane service (today runtime/internal/controlplane, minus the shared packages)
dataplane/              data-plane service (today runtime/internal/{dataplane,engine,gateway,planning,...})
domain/                 code both planes use; each package names its consumers and an owner
evalkit/                evaluation and e2e tooling for the CLI. Step 4a (done) made `runtime/internal/evalkit` the parent directory of `e2e`, `e2ecli`, `evals`, `judge`, `personas`, `simuser`, `trials` and `reportstore`, with the classification package as its root; a top-level `evalkit/` waits for steps 4b and 4c
fleet/ fleetlink/ releasestore/ otelsetup/   unchanged: public paths named in ADR 0033; out of scope for this plan
operator/               stays its own component: ADR 0034 gives it separate ownership and credentials
voice/  harness/  protocol/   already components; keep
```

Rules that follow from this:

1. A component imports another component only through that component's public surface, never through its `internal/`. Nested `internal/` makes the compiler enforce it.
2. `controlplane` and `dataplane` do not import each other. What both need moves to `domain/`. The Depguard exception disappears.
3. `domain/` and `kernel/` may not import any service component. Each `domain/` package states its consumers; an unused consumer is a reason to move it back.
4. `cmd/` is a composition root: it imports each component's public composition package (today `runtime/app/*`), never a component's `internal/`; the compiler enforces the second half. Nothing imports `cmd/`.
5. No `util`, `common`, `shared` or `pkg` directories.
6. Developer tools (stress, fault kit, scripts) are not deployment units: they stay outside the deployable components and never appear in a release binary (already tested by `release_test.go`). Step 6 may group them under one directory.

Which `runtime/internal` package goes where is measured in section 8 for every package linked by a binary; the names above are working names.

## 4. Enforcement

One declarative file, for example `internal/architecture/components.yaml`: components (path globs), their public surface, and `mayImport`. One test reads it with `go list` and reports every violation with the importing and the imported package. It replaces the hand-written `forbidden` map and the per-component Depguard blocks step by step. Depguard stays for third-party bans (pgx, Kubernetes clients) and for tests. The release `go list -deps` tests stay, with one addition: a guard test that every rule (each `components.yaml` entry, each Depguard `files` glob, each hard-coded package path in `release_test.go`, for example lines 143 and 152) still matches at least one package. Without it a move turns these checks into passes that check nothing.

Alternative: adopt go-arch-lint instead of an own test. It has the same model but adds a dependency whose maintenance is unchecked. Decide after a spike in step 0, using the same file as input.

## 5. Steps

Each step is one pull request with a green gate and no behaviour change. Steps 0 to 2 do not depend on the final names in section 3; later steps do. A step that would move more than one component is split (the smallest-slice rule of AGENTS.md).

| # | Step | What it enforces | Cost |
|---|---|---|---|
| 0 and 0b (done, sections 8 and 8.1) | Measure: generate the package import matrix inside `runtime/` (with and without tags `devtools`, `voice_native`, `console`), list every package with its consuming binaries, mark each as control-plane, data-plane, both, tooling. Produce a **move order, dependencies first**, and name the public surfaces the CLI (`runtime/app/cli`) and `devstack` will use after the moves | Decides section 3 with data | Small, read-only |
| 1 | Add `components.yaml`, its test and the guard that every rule still matches a package, describing **today's** layout, with the known exceptions as explicit, dated entries | Rules in one place; no move | Small |
| 2 | Replace the 45-odd tests that reach files with `../../..` (among them `pgtest.go:37` and `platformtest.go:42`) by a `repo.Root()` helper | Later moves do not touch these files | Small, mechanical |
| 3 (done, narrower than first planned) | Moved `dispatch` to `runtime/internal/dataplane/dispatch` and `apiidentity`, `delegation`, `executions` to `runtime/internal/domain/`; added the component `rt-domain` to `components.yaml` and removed the four dated exceptions and the three data-plane Depguard allow entries. The e2e test `substrate_e2e_test.go` of `executions` moved to `runtime/internal/dataplane/` (it needs `dispatch`, `hosts/substrate` and `pgtest`), and the dead `executions/main_integration_test.go` was deleted. **Not done here, left to later steps:** `admission` and `selector` did not move in step 3 itself (they stayed in the `rt-shared` component); **moved** by step 3 of robotelos/robotelos#690 to `runtime/internal/domain/{admission,selector}`, together with `intakegrant`, and the component `rt-domain` now covers them, and the nine test imports of section 8.1 item 1 are not fixed | Control plane and data plane no longer import each other in non-test code | Medium |
| 4a (done) | Moved `e2e`, `e2ecli`, `evals`, `judge`, `personas`, `simuser`, `trials` and `reportstore` (with `reportstoretest` and `e2e/testdata`) to `runtime/internal/evalkit/<name>/`; the existing classification package stays as the root of that directory and moved from `rt-tools` to the new component `rt-evalkit` (mayImport: `api`, `protocol`, `rt-dataplane`). **Known exception:** `rt-evalkit` imports `runtime/internal/catalog` (`e2ecli`) and `catalog` imports `evals`, so `rt-cli` and `rt-evalkit` depend on each other (no Go import cycle); `catalog` stays in `rt-cli` until a later step (**resolved** by step 1 of robotelos/robotelos#690: `catalog` moved to `runtime/internal/evalkit/catalog`, component `rt-evalkit`, and the exception was removed). `reportstoretest` stays in `rt-testsupport` by its longer path. A top-level `evalkit/` waits for steps 4b and 4c | The CLI.s tooling is a component of its own | Medium, mechanical |
| 4b (done, at `runtime/dataplane/`) | Moved the whole data plane to `runtime/dataplane/`: public packages directly below it (`app`, `capabilities`, `compose`, `conversations`, `engine`, `gateway`, `goalagent`, `inspect`, `interaction`, `models`, `narrator`, `planning/{inputschema,taskplanner}`, `prompts`, `react`, `steps`, root package `dataplane`, `cmd/dataplane`), and the packages only the plane uses under `runtime/dataplane/internal/` (`configprovider`, `dispatch`, `releaseagent`, `releasestore`, `split`, `goals`, `planning/behavior`, `execution/hosts`). `capabilities/sandbox` (rt-cli) and `models/modelstest` (rt-testsupport) stay in `runtime/internal/` (**moved** by step 4 of robotelos/robotelos#690: `sandbox` is now `runtime/dataplane/capabilities/sandbox`, component `sandbox`, and `modelstest` is `internal/modelstest`, still in `rt-testsupport`). `rt-dataplane` in `components.yaml` is now `runtime/dataplane` and `cmd/robotelos-data-plane`; the Depguard rules that named `runtime/internal/{dataplane,gateway,engine}` name `runtime/dataplane`, which widens them on purpose to the whole plane (no control-plane, CLI or domain non-test code imports it). **Lesson:** a top-level `dataplane/` cannot import the shared packages `runtime/internal/{obs,persistence,platform,domain,admission,selector,...}`: Go's `internal` rule lets only code below `runtime/` import them, so they would have to leave `runtime/internal` first. The plane therefore moved below `runtime/` and keeps its own `internal/` there. 4c (control plane) follows the same shape (`runtime/controlplane/` with `internal/`), and the top-level `dataplane/`, `controlplane/` and `kernel/` waits until the shared packages have moved out of `runtime/internal` | Compiler enforces its internals | Medium, mechanical |
| 4c (done, at `runtime/controlplane/`) | Moved the whole control plane to `runtime/controlplane/`: public packages directly below it (`accounts`, `agents`, `apiserver`, `authoring`, `bearerauth`, `core` with `core/page`, `deploy`, `fleets`, `fleetsync`, `models`, `platformapi`, `releases`, `testfixtures`, `mcpclient`, `app`, `cmd/controlplane`, `platformtest/stack`), and every package no code outside the plane imports under `runtime/controlplane/internal/` (`accountapi`, `apiaccess`, `audit`, `channels`, `conversationaccess`, `e2e`, `fleetevents`, `fleetstatus`, `intakegrants`, `keycloakadmin`, `mcpservers`, `obstest`, `platformadmin`, `prompts`, `reconcile`, `secretintake`, `secretstore`, `server`, `signingkeys`, `skills`, `voicecatalog`, `credentialseal`, `entityname`, `promptcontract`, `web`, `platformtest/{fakes,k8s,oracle}`). The `platformtest` root package stays at `runtime/internal/controlplane/platformtest` (it imports no control-plane code and data-plane tests use it). The top-level `controlplane/` and the shared-package move still wait; the telemetry scope name of `deploy` follows its new package path | Compiler enforces its internals | Medium, mechanical |
| 5 (done 2026-12-07) | Moved all deployable mains to the top-level `cmd/<name>/` (last: `robotelos-migrate`, `robotelos-load`, `voice-gateway`); tooling mains stay with their tool and are declared with a reason in `internal/architecture/mains.yaml`. Guard test `internal/architecture/mains_placement_test.go` fails on a `package main` outside `cmd/<name>/` that is not declared. **Rule:** deployable mains live only in `cmd/<name>/` (thin, composition root); tooling mains are declared in `mains.yaml` with a reason. **Lesson:** a main in `cmd/` cannot import a component's `internal/`, so `runtime/internal/migratecmd` moved to the public `runtime/app/migratecmd`; `harness/cmd/harness` stays a declared tool because it imports `harness/internal`. The logic of `cmd/robotelos-load` and `cmd/voice-gateway` then moved to `protocol/app/loadcmd` and `voice/app/gatewaycmd`, so both mains are thin | One place lists the deployment units | Medium |
| 6 | Optional: group non-Go directories (`design`, `features`, `stress`, `tooling`, `assistant`) | Tidiness only | Small |

Each move is `git mv` plus a scripted rewrite of the import prefix, then `gofmt`, build, vet and tests. `gopls` rename and `gomvpkg` can move packages; their reliability for large moves was not verified here, so the script is the default.

## 6. What a move touches (from the survey)

Makefile (about 60 lines: binaries, e2e package paths, 40 fuzz targets, proto and site paths), `.testcoverage.yml` (16 path patterns), `.golangci.yml` (Depguard globs), the CI workflows (path filters, Go version, coverage, voice, UI), Dockerfiles (`deploy/app`, `deploy/runtime`, `deploy/gateway`, `deploy/harness`, `voice`), `scripts/helm-check.sh` and `scripts/k8s-install.sh`, three `go:embed` sites (`db`, `apps/console`, `runtime/dataplane/prompts`), generated code under `api/robotelos/`, and `dependabot.yml`. The module path does not change. ADR 0033 keeps public import paths stable: the moves touch only packages under `runtime/` and mains; `api`, `client`, `protocol`, `otelsetup`, `fleetlink`, `releasestore`, `fleet` and `operator/app/fleetagent` keep their paths. Whether `runtime/app/*` counts as public is a decision (section 8).

## 7. Risks

- Open branches and worktrees conflict with moves. Do steps 3 to 5 in a quiet window and merge each pull request the same day.
- The coverage gate keys floors by path; a move without updating `.testcoverage.yml` silently drops a floor. Check the floors before and after each step.
- Voice builds with cgo and its own Dockerfile (its base image still names Go 1.25 while `go.mod` says 1.27); that mismatch is not part of this plan.
- A shared package with no clear owner becomes the new `common`. Rule 3 is the guard; review it in each pull request.

## 8. Step 0 result: who links which `runtime/` package

Measured on 2026-12-04 with `go list -deps` for all 27 `package main` under tags `devtools` and none (`voice_native` and `console` not measured; the voice gateway and the console are outside `runtime/` anyway). 121 `runtime/` packages; a package counts for a binary when the binary links it. "Tools" are the mains under `runtime/cmd` and other tool directories.

| Linked by | Packages | What they are |
|---|---|---|
| Control plane only | 34 | `controlplane/*` (accounts, agents, apiserver, fleets, releases, secretstore, ...), `credentialseal`, `entityname`, `mcpclient`, `promptcontract`, `web/auth`, `app/controlplane` |
| Data plane and CLI | 27 | `engine`, `gateway`, `goalagent`, `goals`, `react`, `steps`, `planning/*`, `capabilities*`, `dataplane/*`, `execution/hosts*`, `conversations/postgres`, `compose`, `interaction`, `models`, `narrator`, `prompts`, `inspect`, `controlplane/dispatch` |
| CLI only | 15 | `app/cli`, `devstack`, `cliauth`, `cliconfig`, `catalog`, `controlagents`, `e2e`, `e2ecli`, `evals`, `judge`, `personas`, `simuser`, `trials`, `reportstore`, `capabilities/sandbox` (now `runtime/dataplane/capabilities/sandbox`, robotelos/robotelos#690 step 4) |
| Control plane, data plane and CLI | 12 | `admission`, `selector`, `migrate`, `obs`, `persistence`, `persistence/postgres`, `platform/{config,httpserver,roles}`, `controlplane/{apiidentity,delegation,executions}` |
| Control plane and CLI | 4 | `controlplane/{core,deploy,fleetsync,reconcile}` |
| MCP server | 2 (+`platform/netaddr`, linked by all four; now `internal/netaddr`, robotelos/robotelos#690 step 4) | `mcpapi`, `app/mcpserver` (**moved** by step 5 of robotelos/robotelos#690 to the top-level deployment unit `mcpserver/` and `mcpserver/mcpapi`, component `rt-mcp`; `cmd/robotelos-mcp-server` stays the thin main) |
| Data plane only | 1 | `app/dataplane` |
| Tools only | 12 | the `runtime/cmd/*` mains, `evalkit`, `mcpmock`, `retention` |
| No main | 13 | test helpers and packages no main links: `controlplane/{authoring,e2e,obstest,platformtest/*}`, `testkit`, the `*test` helpers, `dashboards`, and three that nothing imports under any tag: `scenarios` (an integration test suite), `mcptools` and `mcpconn` (`mcpconn` is imported only by `mcptools`; whether this is dead code is a question for step 0b) |

What this settles:

1. **No non-test import crosses from a control-plane-only to a data-plane-only package or the reverse.** This follows from how the packages are grouped (a package that imported across would be linked by both binaries and land in the shared row), so it shows that the shared set is the 12 packages of the fourth row plus `platform/netaddr`, not that the planes are clean. **Test imports do cross** (checked by the acceptance review): without tags `dataplane/configprovider/release_parse_test.go:16` imports `controlplane/releases`; with `-tags=integration` (which `make check` uses) the tests of `platformapi` import `engine`, `capabilities/platform` and `agentauthoring`, and the tests of `gateway` import `controlplane/{models,releases}`. Step 3 must resolve these too, for example by moving the fixtures into `domain/` or the test into the owning plane.
2. **`kernel/` and `domain/` are small and clear for non-test code.** (Step 3 as done moved `apiidentity`, `delegation` and `executions` to `domain/`; step 3 of robotelos/robotelos#690 later moved `admission`, `selector` and `intakegrant` there too.) Kernel (infrastructure, no product meaning): `obs`, `migrate`, `persistence`, `persistence/postgres`, `platform/{config,httpserver,roles,netaddr}`. Domain (product rules both planes apply): `admission`, `selector`, `controlplane/apiidentity`, `delegation`, `executions`. Step 3 is 14 packages including `dispatch`, not the 121 of step 4.
3. **Move order inside the shared set for non-test imports**, leaves first: `admission`, `apiidentity`, `migrate`, `obs`, `persistence`, `platform/*`, `selector`; then `delegation` (needs `apiidentity`) and `persistence/postgres` (needs `migrate`, `obs`, `persistence`); last `executions` (needs `admission`, `persistence`). The longest import chain inside `runtime/` is 10 packages deep (11 with `runtime/cmd/robotelos`). The order is **not final**: with `-tags=integration` there are 128 packages (`pgtest`, `platformtest`, `migraterace`, `pgtap` and three more are missing from the 121), and their tests import across the group boundaries (`executions` tests import `dispatch`, `hosts/substrate` and `pgtest`; `obs` and `selector` tests import `controlplane/platformtest`; `migrate` and `persistence/postgres` tests import `pgtest`). The test helpers need homes and a place in the order (step 0b).
4. **The CLI links the whole data plane** (27 packages) because `devstack` runs it in process, and it links four control-plane packages (`core`, `deploy`, `fleetsync`, `reconcile`). After steps 4b and 4c `devstack` and `app/cli` can only reach these through a public surface of `dataplane/` and `controlplane/`. That surface is the main design work of step 4 and is not designed yet.
5. **The CLI is the largest consumer outside the planes** (15 own packages plus the 27 it shares with the data plane): the evaluation tooling for `evalkit/` is `e2e`, `e2ecli`, `evals`, `judge`, `personas`, `simuser`, `trials` and `reportstore`. `scenarios` is an integration test suite and stays with the tests. The tooling reaches `engine` mostly through `goals`, so it follows step 4b.
6. **Not measured:** the import graph of the four packages of the root `internal/`. Test imports and the `integration` tag are in section 8.1; they change items 1 and 3.

The method is reproducible: one `go list -deps` per main, joined with `go list -f '{{.Imports}}'`. Step 1 should turn it into the test described in section 4.

### 8.1 Step 0b result: test imports and the `integration` tag

Measured on 2026-12-04 with `go list -tags=integration,devtools` (the tags `make check` uses): 128 `runtime/` packages, 27 mains. Imports of test files and external test packages are included.

1. **Nine imports cross a plane or the MCP boundary, all in test files:**
   - `controlplane/platformapi` tests import `engine`, `capabilities/platform`, `capabilities/agentauthoring` (data plane).
   - `dataplane/configprovider` tests import `controlplane/releases`; `gateway` tests import `controlplane/models` and `controlplane/releases` (control plane).
   - `mcpapi` tests import `controlplane/accounts`, `apiserver`, `bearerauth` and `apiidentity` (which the MCP server binary does not link). (Step 5 of robotelos/robotelos#690: the `apiidentity` imports now go through the read-only contract `bearerauth.Caller` and `bearerauth.CallerFromContext`, which cannot attach a caller; `mcpserver/mcpapi` left `runtime/internal` and is guarded by `internal/architecture/importers_test.go` instead.)
   No non-test import crosses. These tests are end-to-end style tests; each one either moves to a test suite that may see both planes (for example the existing `controlplane/e2e` style) or gets a fixture in `domain/`.
2. **Seven more packages appear (20 with no main, not 13):** `pgtest`, `pgtap`, `migraterace`, `controlplane/platformtest`, `platformtest/k8s`, `platformtest/stack`, `dataplane/releasestore`. They are test infrastructure and need homes:
   - `pgtest` (PostgreSQL container for tests) is imported by tests in 17 packages across both planes and the shared set, and by `platformtest`. It belongs in `kernel/` as a test-support package.
   - `controlplane/platformtest` is imported by 28 packages (tests, and `platformtest/stack` in non-test code), including data-plane packages (`dataplane/{configprovider,releasestore,split}`, `gateway`) and the shared `obs` and `selector`. As long as it sits under `controlplane/`, it makes the data plane's tests depend on the control plane. It needs to move to a shared test-support place before step 4b.
   - `obs/obstest`, `models/modelstest`, `testkit`, `reportstore/reportstoretest` are small helpers used by one or two components each; they move with their owner. (`models/modelstest` moved to `internal/modelstest` in step 4 of robotelos/robotelos#690.)
3. **Tests change the move order of the shared set (step 3 as done moved the `executions` e2e test to the data plane, which resolved its dispatch/substrate/pgtest test dependency; the other crossings stay open), and the graph with test edges has cycles.** Six of the 14 packages have tests that import outside the set: `executions` (imports `dispatch`, `execution/hosts/substrate`, `pgtest`), `dispatch` (`execution/hosts`), `obs` (`platformtest`, `obstest`), `selector` (`platformtest`), `migrate` and `persistence/postgres` (`pgtest`). Cycles found by the review: `pgtest` imports `migrate` while `migrate`'s integration tests import `pgtest`; `obs` with `obs/obstest`; `reportstore` with `reportstoretest`; and 23 packages around `controlplane/platformtest/stack`. A package in a cycle cannot move first or alone: `pgtest` and `migrate` move together, as do each package and its own test helper, and the `platformtest` group moves as one unit. The order of section 8 item 3 holds for non-test imports only. `executions` keeps a test dependency on the data plane (`dispatch`, `substrate`): its test either moves with the data plane or loses the dependency.
4. **`mcptools`, `mcpconn` and `scenarios` are linked by no binary.** `mcptools` is imported only by `scenarios` (`react_world_test.go`), `mcpconn` only by `mcptools` (non-test code) and `scenarios`, and `scenarios` by nothing. No main reaches them: they are test-world support for the integration suite `scenarios`. Whether they are still needed is a question for their owner; the plan moves them with `scenarios` into a test-suite component or leaves them.
5. **The longest chain is 10 packages without tests (11 with the main).** With test edges the graph has cycles (item 3), so a single depth number has no fixed meaning; a depth-first search over them reached 18 only from a main. The move order must come from a script that groups cycles into units and orders the units, not by hand: step 1 produces it as part of the component test.

## 9. Decisions needed

1. Keep one module (recommended) or allow more.
2. Dissolve `runtime/` into components (step 4) or stop after steps 0 to 3. Step 3 alone already puts the plane boundary into compiler-checkable form; step 4 is the large part and needs the design of the CLI and `devstack` surfaces first.
3. Own declarative test or go-arch-lint (decide after the step 0 spike).
4. Whether step 6 is wanted.
5. Names: `kernel/` and `evalkit/` are working names (`runtime/internal/evalkit` exists already).
6. Whether `runtime/app/*` moves with its component (step 4c) or keeps its path.
