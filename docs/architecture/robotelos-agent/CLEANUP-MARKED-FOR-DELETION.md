# Cleanup: documents and code packages marked for deletion

> Status: PLAN | 2026-11-27 | Partly executed: only D1 to D11 of section 1 were deleted, on 2026-11-27 (not committed); nothing in sections 2 to 6 was executed. Earlier text (2026-11-25): each deletion waited for the owner's confirmation. Every inbound reference below was found by a text search over the worktree at HEAD `e286e104` plus the uncommitted consolidation documents (`git grep` and `grep -r`, generated `site/public` excluded); "no importer" means no Go file imports the package path. (The commands of section 1 were run on 2026-11-27 for D1 to D11 only.)

The owner allowed marking documents and packages for deletion (consolidation decision O13). Deletion happens only after the
final review and the owner's confirmation, one row at a time. Each row says why the item is no longer needed, where its
still-valid content lives, what else must change in the same commit, and the command to run.

How to use a row: (1) make the edits of the column "Must change in the same commit"; (2) run the command; (3) run the check
named under "Risk"; (4) remove the row from this file and the item's line from [`docs/README.md`](../../README.md).
`git rm` refuses a file with uncommitted changes (on 2026-11-26 this held for D1, D2, D3 and D11): commit those changes first.

Code symbols and further files found on 2026-11-26 are in section 6, "Code" (ids C1, C2, ...).

## 1. Deleted on 2026-11-27

Deleted on 2026-11-27: D1 to D11, in the order D1-D3, D5-D9, D4, D10, D11. The rows are removed from this table. The deleted paths were:

- D1 `docs/architecture/robotelos-agent/CLAUDE-HANDOFF.md`
- D2 `docs/architecture/robotelos-agent/NEXT-SESSION-PROMPT.md`
- D3 `docs/architecture/claude-handoff-personas-mock-users.md`
- D4 `execution-sdk/` (`README.md`, `robotelos/execution/provider.go`, `conformance/verify.go`, `conformance/verify_test.go`)
- D5 `runtime/internal/execution/providers/doc.go`, `runtime/internal/execution/runs/doc.go`
- D6 `runtime/internal/tasks/doc.go`, `runtime/internal/effects/doc.go`
- D7 `runtime/internal/durability/doc.go`
- D8 `harness/internal/behavior/evaluator/doc.go`
- D9 `runtime/dataplane/internal/planning/behavior/compiler/doc.go`
- D10 `api/proto/robotelos/execution/v1/provider.proto`, `api/robotelos/execution/v1/provider.pb.go`
- D11 `docs/architecture/robotelos-agent/DESIGN-EARLY-GOAL.md`

Kept (not deleted): `runtime/dataplane/internal/execution/hosts`, `api/robotelos/execution/contracts.go`, `agent-sdk/`.


Executed 2026-11-27 in that order. Deletions are staged with git rm; edits are not committed.

## 2. Considered and not marked

These were candidates in the documentation audit or in a writer's change log. They stay, with the reason.

| Path | Why it stays | Action taken instead |
|---|---|---|
| `docs/architecture/goal-planner-behavior-plan.md`, `web-slices-on-control-plane.md`, `observability.md`, `engine-and-harness.md`, `planner-design.md`, `protocol-slice-multimodal.md`, `hybrid-control-plane-prd.md`, `robotelos-agent/DESIGN-TASK-CONTRACT.md`, `robotelos-agent/DESIGN-MULTI-GOAL.md` | **Not deletable and not movable.** Each is cited by path from an applied migration (six, five, two, one, one, one, one, three and one migrations; `DESIGN-TASK-CONTRACT.md` also from `db/tests/engine-obligations.test.sql`). The migration runner refuses a file whose checksum changed, so the citation cannot be corrected. | Status banner in place. |
| `docs/architecture/robotelos-agent/ROBOTELOS-AGENT-ADRS.md` | The ids `ADR-MA-001` to `009` are cited by code, tests and the applied migration `db/control/migrations/20261122180000_claimed_role.sql`. | Becomes an index of the ids (default B-Q7). |
| `docs/architecture/robotelos-agent/DESIGN-HTP-METHODS.md` | Superseded as a design by `DESIGN-DETERMINISTIC-PLANNING.md`, but cited by five code files (`engine/planning.go`, `taskplanner/select.go`, `select_test.go`, `derive_test.go`, `scenarios/bindings_test.go`) and it holds the record of what H1 to H4 built. | HISTORICAL banner with a pointer. |
| `docs/architecture/e1-real-composition-plan.md`, `docs/architecture/slice-3-plan.md` | Executed plans; they record what was built and why (default A-Q1). Referred to by `engine-and-harness.md`, `planner-design.md`, `protocol-slices.md`. | HISTORICAL (record) banner. |
| `docs/architecture/deployment-units.md` | Superseded in part by ADR 0011, but cited by `runtime/dataplane/gateway/config.go` and nine documents. | HISTORICAL banner. |
| `docs/architecture/robotelos-agent/STUDY-TOD-ROBUSTNESS-AND-BENCHMARKS.md` | Evidence: ten papers and the τ-bench repositories read in full, with a list of what could not be verified. Cited by `PROPOSAL-EVAL-PLATFORM.md`. | HISTORICAL (record) banner; no move (default A-Q8). |
| `docs/architecture/learnings-*.md` (six), `earlier-version-analysis.md`, `feature-candidates.md`, `robotelos-agent/EXECUTION-INFRASTRUCTURE-STUDY.md` | Evidence and reasoning behind ADR 0002, 0003, 0022 and others. | HISTORICAL (record) in the index; no move (default A-Q8). |
| `agent-sdk/` | Owner decision O5: not a supported surface until the remote harness defines code authoring. It is not marked for deletion. No importer today. | Stated in `sdk-strategy.md` and `project-structure.md` section 10. |
| `runtime/internal/domain/executions`, `dataplane/dispatch`, `persistence`, `persistence/postgres`, `admission`, `execution/hosts`, `execution/hosts/substrate`, `api/proto/robotelos/runtime/v1`, `db/migrations/20261113120000_durable_dispatch.sql` | The first execution slice (legacy list of `docs/README.md`). It is still compiled and wired: the control plane role `executions` and the data plane role `dispatch` (the default when `ROBOTELOS_DATAPLANE_ROLES` is empty) use it, and `devstack`, `cmd/robotelos` and `cmd/migrate` import its store. The migration is applied and cannot be removed. Removing the code is a runtime change with its own plan, not a cleanup. | None. OPEN, section 5 question 3. |
| `features/durable-substrate-slice.md` | Outside `docs/`. Cited by `AGENTS.md`, ADR 0001, `fault-injection-strategy.md`, `features/README.md`; `AGENTS.md` keeps it as background for the Substrate lifecycle. | None. `features/README.md` still calls it the "Active feature" (audit finding M8). |
| `docs/architecture/robotelos-agent/PROPOSAL-EVAL-PLATFORM.md` | Owned by another session; not part of this consolidation. | None. |

## 3. Where the content of the session notes lives

The three session notes were deleted on 2026-11-27 (D1 to D3). The tables below record where their content lives.

### 3.1 `CLAUDE-HANDOFF.md` (D1)

| # | Content | Still valid? | Where it lives |
|---|---|---|---|
| 1 | New releases use schema 4 and pin their strategy; releases of schemas 1 to 3 keep running as `goal_task`; a `state_machine` agent that chooses no strategy compiles and runs as `goal_task` | Yes, built | `fleet.ReleaseStrategy` (`fleet/types.go`); ledger rows P03 and P05 with their rerun commands; ADR 0020 decisions 1 and 8; `ROBOTELOS-AGENT-ADRS.md` section 3 |
| 2 | Only `goal_task` and `react` matter; `state_machine` is dormant | Yes | ADR 0020 (decision 8 and open item 4); default B-Q8 |
| 3 | The ReAct runtime uses the existing data-plane tables and adds none | **No, superseded** | ADR 0024 (the Operation ledger, a new `serving_connections` table); default A-Q6 |
| 4 | "Do not delete data or add destructive cleanup/migration behavior. Existing data remains in place; schema changes are additive and forward-only." | Yes | `ROBOTELOS-AGENT-ADRS.md` section 3 (table "Owner decisions of 2026-11-22 ..."), recorded there during the consolidation as "In force; no numbered ADR". No numbered ADR and no `AGENTS.md` rule states it; `db/README.md` says only that an applied migration is never edited. Section 5 question 1 |
| 5 | The built-in Robotelos Agent follows Goal Manager, Task Planner and Behavior Tree; a customer ReAct agent is a separate mode | Yes | ADR 0020 decision 3; ADR 0030; `ROBOTELOS-AGENT-ADRS.md` section 3 |
| 6 | "Use Sol for independent review and Luna for implementation" | Session arrangement | Not carried over. The review rule itself is in `AGENTS.md`, "Development workflow" |
| 7 | Evidence table (typed strategy, ReAct admission, E2E reader, release compiler, fleet, PostgreSQL receipt tests) | As history | Ledger rows P01 to P08 and I01, each with its command |
| 8 | Four reviewer findings (ReAct activation through a candidate release; fixtures on schema 3; warm release cache without metadata check; create receipt lost when the agent is deleted) | Fixed, by the ledger | Ledger rows P03 ("CannotBeReadAsItClaims"), P04 ("refuses `react` and unreadable releases"), I01 ("revoked read, deletion"); `TestAdmissionRefusesReActUntilItsRuntimeIsWired`. I did not rerun them and did not find a ledger line that names finding 3 (warm cache) by itself |
| 9 | Windows failure of `fleet.TestFileCacheRoundTripsAndReplacesAtomically` | Environment fact | `personas-mock-users-slice.md` (verification section) names the same failure |

### 3.2 `NEXT-SESSION-PROMPT.md` (D2)

| # | Content | Still valid? | Where it lives |
|---|---|---|---|
| 1 | How the owner wants the work done (design agreed first, test first, no word checks in code, say what was not run) | Yes | `AGENTS.md` "Development workflow"; the rule against hard-coded language is consolidation decision O12 and is stated in the target architecture |
| 2 | Commits `05db01e`, `97f1d08`, `d265d50`, `02fe3c0` and what they hold | History | The git history; ledger rows I25, P30, L08, L09, E01 |
| 3 | Bounded retry of a failing system report (`engine.MaxReportAttempts` = 5, back-off up to 30 seconds) | Yes, built | Code (`runtime/dataplane/engine/engine.go`) and `TestAReportThatCannotBeWrittenIsGivenUpAndDoesNotStarveOthers`. **The ledger does not name the constant**; note for the ledger owner, section 5 question 4 |
| 4 | Open design question: should a person always be told, in fixed words, when a stop report is given up? | Answered | Decision O12: no hard-coded natural-language text in code |
| 5 | "Run all 26 live edge cases once more" | Done | Ledger row E24 and the edge specs under `runtime/internal/evalkit/e2e/testdata/edge` |
| 6 | Open items of the voice-quality plan (Q1b, Q4 to Q10, Q12, Q13) | Open | `docs/architecture/voice-quality-test-plan.md` |
| 7 | τ²-bench first for a public score | Proposal | `STUDY-TOD-ROBUSTNESS-AND-BENCHMARKS.md` section 5.4; the decision is ADR 0028 and `measurement-design.md` |
| 8 | Known model limits (`qwen3.8:27b` fails the question-first answer-and-change path; `qwen3:8b` reads a bare "no" wrongly) | Yes, as measured then | Ledger (both are named there) |
| 9 | Two Windows-only test failures (`controlplane/e2e`: test binary built without `.exe`; `conversations/postgres`: goleak flags a go-winio goroutine) | Environment facts | The go-winio case is in the ledger. The `.exe` case is in no other document; it is not architecture and is dropped with the file unless the owner wants it in `CONTRIBUTING.md` |
| 10 | The `voice` module needs libopus and libsoxr | Yes | `voice/README.md` |

### 3.3 `claude-handoff-personas-mock-users.md` (D3)

Everything except the working-tree note of 2026-11-23 is in `personas-mock-users-slice.md`: API and schema, the decision not to
invent a `party_id`, the linked-principal rules, the verification list with the pgTAP count (21 assertions), the review findings
and their fixes, and the two open items (Radix Dialog import mismatch that blocks the browser suite; `pnpm typecheck` without a
TTY).

## 4. Candidates reported by the other writers

Read on 2026-11-25 at the end of the consolidation: the change logs of all seven other writers (W1, W2, W3a, W3b, W4a, W4b,
W4c). None was missing.

| Writer | What it reported | Where it is in this list |
|---|---|---|
| W1 (indexes, banners) | Set the `HISTORICAL (record)` banners on the three session notes, each pointing here. No further candidate. | D1 to D3 |
| W2 (target architecture, current state) | Names the doc-only packages `runtime/internal/{tasks,effects,durability}` and `execution/{providers,runs}` for the code owners. No document candidate. | D5 to D7 |
| W3a (SDK design) | `execution-sdk/` (whole directory), with its inbound references; `agent-sdk/` explicitly not marked, but its `README.md` still calls it "the public Go authoring surface". | D4; `agent-sdk` in section 2 |
| W3b (ADRs) | The owner decisions of `CLAUDE-HANDOFF.md` are now in `ROBOTELOS-AGENT-ADRS.md` section 3; `tasks/doc.go` and `effects/doc.go` contradict ADR 0026; `execution/providers/doc.go` and `runs/doc.go` contradict ADR 0022. | D1 (section 3.1), D5, D6 |
| W4a (ReAct plan, study, implementation plan) | Nothing deleted or renamed; no candidate. The implementation plan keeps its 2026-11-21 milestone list in a historical section. | none |
| W4b (planning design) | `DESIGN-EARLY-GOAL.md` as a deletion candidate. Explicitly not candidates: `DESIGN-HTP-METHODS.md`, `DESIGN-TASK-CONTRACT.md`, `DESIGN-MULTI-GOAL.md`, `DESIGN-LANGUAGE-FREE-DAYS.md`, `DESIGN-FACT-CHANGE-ENDPOINT.md`, `DESIGN-ONE-SCENARIO-SUITE.md` (each cited by code, a migration or another document). | D11; section 2 |
| W4c (measurement, ledger) | No candidate. | none |

Two writers (W4a, W4b) also report natural-language text that is hard-coded in code against decision O12
(`protocol/server/approvals.go`, `runtime/dataplane/goalagent/bind.go`, `runtime/dataplane/narrator/narrator.go`). Its removal is decided (O12-fix; planning tasks 27 to 29 of
`PLANNING-IMPROVEMENTS-TASKS.md`). It is a code change, not a deletion, and is not listed here.

## 5. Open questions for the owner

1. **OPEN: the "no data deletion, additive and forward-only schema changes" decision of 2026-11-22** is now recorded in `ROBOTELOS-AGENT-ADRS.md` section 3 as "in force; no numbered ADR". It is a standing rule for every migration, and an index of superseded ADR ids is not where a coding agent looks for one. ADR 0026 task T1 (purging engine rows of an expired conversation, as ADR 0004 requires) needs the owner's agreement against it. Recommendation: state the rule once where migrations are written (`db/AGENTS.md`), with the exception for retention under ADR 0004, before D1 is deleted.
2. **ANSWERED: D10, deleted with this change.** May `api/proto/robotelos/execution/v1` go together with `execution-sdk`? Recommendation: yes; it has no importer and it is the wire form of the withdrawn provider. It needs a `make generate-check` run first.
3. **OPEN: the first execution slice** (`domain/executions`, `dataplane/dispatch`, `persistence`, the role `dispatch`, `api/proto/robotelos/runtime/v1`). It is called legacy but it is the default role of the data plane program. Recommendation: do not delete now; decide in the execution-provider work (ADR 0022) whether the Substrate dispatch path is rebuilt behind `agent.run` or removed, and change the default role then.
4. **OPEN: ledger.** A row that names the bounded report retry (`MaxReportAttempts`) and its test would make section 3.2 row 3 traceable. Recommendation: add it when the ledger is next edited.
5. **ANSWERED: D9, deleted with this change** (with D5 to D8). It had no decision behind it.
6. **ANSWERED: D11.** The owner decided that `DESIGN-EARLY-GOAL.md` is marked for deletion (superseded by `DESIGN-TASK-CONTRACT.md`). It is listed once, as D11.

## 6. Code

Searched on 2026-11-26 at HEAD `21057269` with the uncommitted work of that moment. Nothing was deleted or changed, no removal
command was run, and nothing was built or tested after a removal. `runtime/cmd/robotelos` and
`runtime/internal/{e2e,e2ecli,evals,trials,scenarios}` were treated as in use: nothing in them is listed, including the
`robotelos` subcommands.

Method:

- Import graph: `go list -e -tags integration,devtools,k8se2e,k8sinstall,telemetry,live,envtest -f '{{.ImportPath}} {{.Imports}} {{.TestImports}} {{.XTestImports}}' ./...` in the modules `.`, `apps/console`, `operator` and `voice`, with `GOOS=windows` and `GOOS=linux`; reachability from every main package.
- Symbols: a throw-away `go/parser` pass over all Go files (exported names with no use) and a `go/types` pass over the `go list -export -deps -test` output (uses per declaration). The second pass was incomplete for some test packages of `voice`, so no row rests on it alone.
- Every "no caller" below was confirmed with `git grep --untracked -nw <name>` (Go, TypeScript, scripts, YAML, Dockerfiles). Names reached by reflection, or by users outside this repository, are not visible to these searches.

The commands run in Git Bash from the repository root. The `sed` ranges were checked with `sed -n ...p` on 2026-11-26; print
them again before deleting, then run `gofmt -l .` and the check under "Breaks".

### 6.1 Candidates

| Id | Path or symbol | Why it is not needed (evidence) | Planned use | Breaks on removal, and check | Confidence | Command |
|---|---|---|---|---|---|---|
| C1 | `apps/console/console` | A built binary in git: mode `100755`, 24,776,978 bytes, Mach-O header `cf fa ed fe`, added by `97bc41be` (`git ls-files -s`, `od -c`). `git grep -nE 'console/console'` finds no user. `.gitignore:11` ignores only `console.exe`. | None; it is build output. | Nothing known. The history keeps the blob. Add `/apps/console/console` to `.gitignore` in the same commit. | high | `git rm apps/console/console` |
| C2 | `mcpapi.ModelToolForMethod` (`runtime/internal/mcpapi/mcpapi.go:55-65`) | `git grep --untracked -nw ModelToolForMethod` finds only the declaration (`:55`, `:57`). The Models tools take their names from `AuthoringToolForMethod["Models/..."]` (`mcpapi/models.go:22-23`, `:233`), which the parity tests read. | None found. | Nothing known. `go test ./runtime/internal/mcpapi`. | high | `sed -i '/^\/\/ ModelToolForMethod maps/,/^}/d' runtime/internal/mcpapi/mcpapi.go` |
| C3 | `reconcile.WithBatchSize`, `reconcile.WithClock` (`runtime/controlplane/internal/reconcile/reconcile.go:147-154`) | `git grep --untracked -nE 'reconcile\.With(BatchSize\|Clock)'` finds nothing; inside the package only the declarations. The `WithClock` calls elsewhere belong to other packages. | None found. | The fields `batch` and `now` keep their defaults and become fixed. `go test ./runtime/controlplane/internal/reconcile`. | high | `sed -i -e '/^\/\/ WithBatchSize sets/,/^func WithBatchSize/d' -e '/^\/\/ WithClock sets/,/^func WithClock/d' runtime/controlplane/internal/reconcile/reconcile.go` |
| C4 | `obs.KeyWaitID`, `obs.KeyPrompt` (`runtime/internal/obs/obs.go:76`, `:83`) | `git grep --untracked -nwE 'KeyWaitID\|KeyPrompt'` finds only the declarations; `git grep -nE 'robotelos\.wait\.id\|"robotelos\.prompt"'` finds no other use. | None found in `observability.md`, `measurement-design.md` or the planning and ReAct tasks (text search). | Nothing known. `go test ./runtime/internal/obs`. | high | `sed -i -e '/^\tKeyWaitID /d' -e '/^\tKeyPrompt /d' runtime/internal/obs/obs.go` |
| C5 | `testpki.ValidFor` (`internal/testpki/testpki.go:77-80`) | `git grep --untracked -nw ValidFor` finds only the declaration. | None found. | Nothing known. `go vet ./internal/testpki`. | high | `sed -i '/^\/\/ ValidFor issues/,/^}/d' internal/testpki/testpki.go` |
| C6 | `cliconfig.File.ServerOf` (`runtime/internal/cliconfig/config.go:405-413`) | `git grep --untracked -nw ServerOf` finds only the declaration. | None found. `cmd/robotelos` is being changed by another session: search again first. | Nothing known. `go test ./runtime/internal/cliconfig`. | high | `sed -i '/^\/\/ ServerOf returns/,/^}/d' runtime/internal/cliconfig/config.go` |
| C7 | `(*Listener).Received` (`runtime/dataplane/conversations/postgres/listener.go:103-104`) | `git grep --untracked -nw Received -- '*.go'` finds only the declaration, no test either. | None found. | The field `received` (`:41`, "for tests and diagnosis", written at `:271`) then has no reader; remove both by hand. `go test ./runtime/dataplane/conversations/postgres`. | high | `sed -i '/^\/\/ Received is how many/,/^func (l \*Listener) Received/d' runtime/dataplane/conversations/postgres/listener.go` |
| C8 | `postgres.WithBusShards` (`conversations/postgres/bus.go:79-80`), `postgres.WithDefaultRetentionClass` (`store.go:104-109`), both under `runtime/internal` | `git grep --untracked -nwE 'WithBusShards\|WithDefaultRetentionClass'` finds only the declarations. The defaults stay (`DefaultBusShards` = 64, `bus.go:26`; `"content-1y"`, `store.go:138`). | No plan names the options. They are tuning knobs that scale-out (ADR 0003) or retention (ADR 0004) work could want. | Nothing known. `go test ./runtime/dataplane/conversations/postgres`. | medium | `sed -i '/^\/\/ WithBusShards changes/,/^func WithBusShards/d' runtime/dataplane/conversations/postgres/bus.go && sed -i '/^\/\/ WithDefaultRetentionClass sets/,/^}/d' runtime/dataplane/conversations/postgres/store.go` |
| C9 | `fleet.DialClient` (`fleet/grpcclient.go:87-94`) | `git grep --untracked -nw DialClient` finds only the declaration. Callers use `fleet.Dial` (tests) and `fleet.DialAll` (`fleetlink/dial.go:135`). | None found. | `fleet` is a public package of the root module (`project-structure.md` section 7): an outside importer would break. `go build ./... && go -C operator build ./...`. | medium | `sed -i '/^\/\/ DialClient is/,/^}/d' fleet/grpcclient.go` |
| C10 | `telemetry.Attrs` (`protocol/telemetry/telemetry.go:237-238`) | `git grep --untracked -nw Attrs -- '*.go'` finds only the declaration. | None found. | `protocol` is the public SDK tree: an outside importer would break. `go build ./protocol/...`. | medium | `sed -i '/^\/\/ Attrs makes/,/^func Attrs/d' protocol/telemetry/telemetry.go` |
| C11 | `(*Hub).VoiceGateway` (`apps/console/voice.go:83-84`) | A Wails-bound method. `git grep -lw VoiceGateway -- apps/console/frontend/src` finds nothing; the UI imports `VoiceStart` and `VoiceStop` only (`App.tsx:2`). | None found. The function `voiceGateway()` (`:44`) is used and stays. | The generated bindings `frontend/wailsjs/go/main/Hub.js:49-51` and `Hub.d.ts:28` must be regenerated or edited. `go -C apps/console test ./...` and the frontend type check. | medium | `sed -i '/^\/\/ VoiceGateway reports/,/^func (h \*Hub) VoiceGateway/d' apps/console/voice.go` |
| C12 | `apps/web/src/components/project-agents.tsx` and the `ProjectAgents` branch of `ui/app/legacy-routes.tsx:5`, `:9` | `ui/app/workspace/[account]/agents/page.tsx` serves the only path of that branch; by Next.js route precedence it wins over the catch-all `ui/app/[[...path]]` (read from the code, not tried in a browser). Other importer: `apps/web/src/main.tsx:8`, `:18`. | Its removal is planned (`web-ui-status.md` (the sign-in page and the removal of `apps/web`)); no planned use. | Edit `legacy-routes.tsx` and `main.tsx` in the same commit. Confirm that Task 7 is accepted as done (`web-ui-status.md` records it as done). `pnpm typecheck` and `pnpm build` in `ui/` and `apps/web/`. | medium | `git rm apps/web/src/components/project-agents.tsx` |
| C13 | Exports that only tests call: `taskplanner.Compile` (`planning/taskplanner/plan.go:178`), `Revise` (`revise.go:30`), `NextPlanning` and `NextRevisionFor` (`next.go:59`, `:110`), `engine.OpenApproval` (`engine/approvals.go:93`), `reservation.New` (`capabilities/reservation/provider.go:46`), `capabilities.RegistryWithAuthoring` (`capabilities/registry.go:133`), all under `runtime/internal` | `git grep -nE` for each name outside `_test.go` finds only the declaration and comments. Production uses `NextPlanningFor` (`engine/planning.go:87`), `NextRevisionStale` (`engine/replan.go:340`), `reservation.NewFor` (`dataplane/engine_role.go:282`). | `planner-design.md` describes `NextPlanning`. `agent.create_draft` is built, so `RegistryWithAuthoring` may be waiting for wiring: not checked. | Many tests, among them `runtime/internal/scenarios` (in use by another session). Each test must move to the production function first. `go test ./runtime/...`. | low | No command: rewrite the callers first, then delete the declaration. |

### 6.2 KEEP: looks unused today, but planned, public or still wired

| Id | Path or symbol | Why it looks unused (evidence) | Why it stays | Confidence that it could go |
|---|---|---|---|---|
| C14 | `apps/web/` as a whole, including the files only its own shell imports (`conversation-workbench.tsx`, `invite-acceptance.tsx`, `project-members.tsx`) | Its README calls it temporary; those three are imported only by `apps/web/src/main.tsx`. | `ui/app/legacy-routes.tsx:3-4` still imports `AuthLanding` and `AuthenticatedConversation`; CI and `ui/Dockerfile:11-12` install it; its Playwright tests are still to be copied (`web-ui-status.md`). Deleted whole as `web-ui-status.md` records. | KEEP |
| C15 | `(*Models).RequestTools` (`runtime/dataplane/models/tools.go:65`) | No production caller. | The ReAct plan builds on it (`REACT-STRATEGY-PLAN.md` item 3 and `ri/models/react.go`). | KEEP |
| C16 | `runtime/dataplane/internal/configprovider`, `dataplane/split` | No main package reaches them; `split` is imported by `configprovider`, which only its tests import. | Required wiring: `REACT-STRATEGY-PLAN.md` slices 13 to 19 (`ROBOTELOS-AGENT-ARCHITECTURE.md`, R-DYN). | KEEP |
| C17 | `voice/agent`, `voice/agent/grant`, with `Worker.ActiveJobs` and `Gate.ClaimsFor` | No main package reaches them. | Slice W1 of `voice-livekit-integration.md` (built); W2 onwards use it. | KEEP |
| C18 | `harness/wasmhost`, `harness/conformance`, `harness/cmd/harness-wasm` | `wasmhost` is imported only by the conformance tests. | `harness/AGENTS.md` requires the suite; ADR 0021 and 0022 (wazero). | KEEP |
| C19 | `agent-sdk/` | Nothing imports it. | Owner decision O5 (section 2). | KEEP |
| C20 | The first execution slice and `api/proto/robotelos/runtime/v1` (paths in section 2) | Superseded by the engine of ADR 0002. | Verified again: it is wired, and `dispatch` is the default data plane role (`runtime/dataplane/roles.go:25`). Section 5, question 3. | KEEP |
| C21 | `engine.RequestFactChange`; `engine.ObligationChoice` and `ObligationApproval` (`engine/obligation.go:28-29`); `behavior.LoweringVersion` (`planning/behavior/behavior.go:29`) | No production reference. | `DESIGN-FACT-CHANGE-ENDPOINT.md` (parked); obligation kind `choice` (`PLANNING-IMPROVEMENTS-TASKS.md` 23c); `LoweringVersion` 2 (task D2 there). | KEEP |
| C22 | Public surface with test-only or no in-repository callers: `protocol/client` (for example `UpdateCapabilities`, `ReadAfter`, `Follow`), `protocol/client/robotelos` options, `protocol/server` and transport options, `protocol.ObligationKindApproval` (`protocol/obligation.go:34`), `protocoltest`, `conformance` | No production caller inside the repository. | External users import them (`sdk-strategy.md`: Client, Server, Test and Conformance SDKs; `protocol/client` "is kept"). | KEEP |

`protocol/mockagent` is not a candidate: `runtime/dataplane/gateway/agents.go`, `apps/console` and two protocol commands use it.

### 6.3 Packages no binary reaches, protobuf, tables, settings

- **Used by nothing (no importer):** `agent-sdk` (C19), `execution-sdk` (D4, deleted 2026-11-27), `api/robotelos/execution/v1` (D10, deleted 2026-11-27), the doc-only packages of D5 to D9 (deleted 2026-11-27), `dataplane/configprovider` (C16, own tests only), `voice/agent/grant` (C17). `faultkit` itself holds only the package documentation of a used toolkit. No further unreached package was found.
- **Used only by tests, by design:** `faultkit/{proc,proxy,record,wait}`, `internal/{architecture,testpki}`, `harness/conformance`, `harness/wasmhost`, `operator/envtest`, `protocol/{conformance,e2e,protocoltest}`, `protocol/server/{faulttest,storetest}`, `protocol/transport/lane/lanetest`, `controlplane/{authoring,e2e,obstest,platformtest}`, `models/modelstest`, `obs/obstest`, `pgtap`, `pgtest`, `reportstore/reportstoretest`, `dataplane/releasestore` (tests of the root `releasestore`), `scenarios`, `voice/agent/agenttest`, `voice/lktest`.
- **Public packages** are listed in C9, C10 and C22; "no caller here" does not make them dead.
- **Main packages:** each is named by a Makefile target, script, deployment file or document.
- **Protobuf:** only `robotelos/execution/v1` has no Go consumer (D10, deleted 2026-11-27). Checked per generated package, not per message or RPC.
- **Tables (not candidates, additive-only):** `agent_version_prompts` is named by no Go file (only migrations, row-level security and pgTAP tests). `robotelos_execution_events`, `robotelos_goal_events` and `robotelos_engine_plan_revisions` are written, and read only by tests. The search was textual (`FROM`, `JOIN`, `USING`, `UPDATE` before the name).
- **Environment variables:** no dead one is listed. Names that appear only outside code were documents, planned settings or Compose variables. Not checked: whether each variable the code reads is set or documented anywhere.
