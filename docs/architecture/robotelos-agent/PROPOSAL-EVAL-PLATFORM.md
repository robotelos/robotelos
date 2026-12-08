# Proposal: the Robotelos test and eval platform

Status: proposal for agreement, 2026-11-24, second version after a plan review (dispositions in section 15). Nothing here is built. No code was changed and no test was run.
Sources: this worktree at `9606735`, the earlier version (TypeScript, read only), the Harbor clone (Apache-2.0, `LICENSE:1`).
**Decisions taken by the owner on 2026-11-24:** D1 (required by default) and D6 (the target states its environment and effect mode) are yes. **D4 is decided differently from the text below:** there is no second binary. The development tools (fault sandbox, control agents, database oracle) are commands of `robotelos` itself, `robotelos test sandbox`, `robotelos test controls` and `robotelos test oracle`, compiled in only with the build tag `devtools`, so a developer has one CLI for local development and testing; release builds exclude them, and an architecture test checks the dependencies of the release build (no `faultkit` in it). Wherever this document says `robotelos-test`, read `robotelos` built with `-tags devtools`. Open consequence: the sandbox that `robotelos dev up` starts needs the tag, so a release `robotelos` cannot run the local stack with sandbox providers; whether `dev up` is then a development-build command is to be settled in S2.
Rule: a claim about code names a file and line. What was not checked is in section 14.

## 0. Summary

1. **Engine.** Test jobs and trials are PostgreSQL rows in the control database, claimed by pull runners with a lease and an epoch (the pattern of ADR 0017). Offline, the same runner uses a job directory as its state. Not DBOS, not the Robotelos engine. The margin over DBOS is smaller than the first version said (section 4).
2. **The unit of retry is one trial attempt.** A broken call cannot be continued. Harbor replays the whole trial (`trial/queue.py:187`); the earlier version runs a voice call as one DBOS step (`test-conversation-workflow.ts:317`).
3. **First fix the verdict.** A criterion that was not judged does not stop a PASS today (`e2e/e2e.go:639-640`, `evals/verdict.go:26-36`), and a test pins that (`e2e/e2e_test.go:235-245`). The earlier version had the opposite rule (`evaluation-verdict.ts:224-237`).
4. **Two facts shape the order.** `robotelos dev up` never switches the inspection on (`devstack/devstack.go:415-429`). Effects are judged as a before/after difference of one shared sandbox (`e2e/e2e.go:396-400`, `761-767`), so parallel trials need effects scoped to a trial first.
5. **Fault code stays out of the shipped CLI.** `robotelos test ...` plans, runs, grades, shows and submits. Faults are data sent to the sandbox service. Control agents, the sandbox and the database oracle live in a separate tool, `robotelos-test` (section 9).
6. **Order.** S1a verdict rule; S1b `robotelos test run` with preflight and safety; S2 controls and the reference run; S3 job directory; S4 personas, including authored non-native wording; S5 upload and read-only result pages; S6 provider faults; then stored definitions, server dispatch, model-played user and judges, UI steps and audio (section 12).

## 1. What exists in Robotelos

| Piece | Where | Fact |
|---|---|---|
| Spec format | `runtime/internal/evalkit/evals/spec.go:82-105` | One JSON struct, decoded strictly (`spec.go:312-314`). `version` is the author's number (`spec.go:84`). |
| Steps | `spec.go:174-182` | say, type, tap, hangup, rejoin, pause, race. No form fill, no submit, no barge-in. |
| Persona | `spec.go:128-143` | Traits, tone, knowledge level, emotional state, behaviour modifiers are declared and read by no non-test Go code (grep over `runtime`, `voice`, `apps`). Voice and language are used (`e2e/e2e.go:489`). |
| Simulated user | `evals/user.go:43-77` | `User.Next(Transcript)`: no context, no error, no view of widgets. Only `ScriptedUser`. |
| Criteria | `spec.go:50-78`, `evals/check.go:68-128` | 13 kinds. Text criteria are substring checks. A failed finding quotes the message or the speech (`check.go:102`, `:140`). |
| Skipped | `e2e/e2e.go:636-644` | "Not for this profile" and "needs the inspection" land in one list, `Skipped`. |
| Verdict | `evals/verdict.go:12-36` | PASS, FAIL, UNRUNNABLE, TECHNICAL_ERROR. |
| Outcome | `protocol/wire.go:339-343` | `robotelos.outcome` has `status`: succeeded, failed, unknown. No criterion reads it. |
| Runner | `e2e/e2e.go:269-296` | One loop, one after another. No concurrency, no resume, no per-trial files. |
| Effects | `e2e.go:723-797` | Read from the provider's `GET /v1/effects`; exact count only. The idempotency key is `run_id/op_key` (`engine/engine.go:655`); the inspection already ties reminders to a conversation by that prefix (`inspect/inspect.go:111-116`). |
| Inspection | `inspect/inspect.go:67`, `db/migrations/20261119140000_inspect_operations.sql:7` | Counts only. The application role may read six columns of the operations table and no input or result. |
| Tap | `e2e/actions.go:155-195` | `conv.Choose` on the runner's own protocol connection, also in a voice run. Not over the LiveKit data lane (`voice-quality-test-plan.md:261`, "not yet"). |
| CLI | `e2ecli/e2ecli.go` (moved from `cmd/robotelos-e2e/main.go` in slice B4a; the wrapper stays) | 35 flags. Production is refused; a test pins it (`e2ecli/main_test.go`). Exit codes 0, 1, 2. |
| Reference run | `scenarios/spec_test.go:28` | `TestSpecs` runs spec files on the real composition with a scripted model. |
| Statistics | `evals/stats.go:41-76`, `evals/check.go:232-248` | `PassHatK` and `PassPowK` are one estimator twice. `Wilson` exists. |
| Judge calibration | `evals/calibration.go:14-71` | Agreement and kappa exist; nothing outside tests calls them. No judge exists. |
| faultkit | `faultkit/proxy/proxy.go:43`, `faultkit/proc/proc.go:62-66` | `proxy.New` takes `testing.TB`. `proc.Start` runs the test binary again as a child; it cannot kill another program. |
| Local stack | `devstack/devstack.go:529-530` | `robotelos dev up` runs the gateway and the engine in its own process. |
| Provider stub | `faultkit/providerstub/restaurant.go:19-33`, `capabilities/sandbox/sandbox.go:30` | Two fixed profiles per server. Outside tests it is imported by `sandbox`, which only `devstack` imports: the shipped CLI links it today. |
| Control API pattern | `docs/architecture/prompts-slice.md`, `db/control/migrations/20261118340000_prompts.sql:147-175` | Proto with REST, `core.InTx`, audit, outbox, RLS per command with a permission, immutable versions, no version without a change. |
| Resource CLI | ADR 0018 decision 14 and test 8 (`docs/adr/0018-...md:88-92`, `:173`) | Resources are edited only by `robotelos apply -f`, read by `robotelos get`. Evidence for a promotion is an `Evaluation` (`platform.proto:102`, `:636-644`). |
| Web | `ui/app/workspace/[account]/*`, `ui/components/entity-table.tsx` | Next.js pages for models, prompts, skills, agents. No test pages, no chart library. |

Spec files: 24 in `runtime` (16 in `e2e/testdata/specs`, 1 each in `e2e/testdata/authoring` and `live-invalid-input`, 6 in `scenarios/testdata/specs`) and 6 voice chain specs. The first version of this document said 28; that was a miscount.

Earlier documents that point the same way: `voice-quality-test-plan.md` section 10 (tenant test runs as resources, "background work on rows, ADR 0017"); ADR 0013 lists "evaluation results" under the control database (`docs/adr/0013-...md:39`), but that ADR is only Proposed.

## 2. What the earlier version does

```
robotelos CLI / web  --oRPC-->  apps/workflows (DBOS)  --HTTP-->  agent-runtime (system under test,
   tests pages                 testRunWorkflow (parent)             also runs the harness agents)
                               queue "test-conversations"
                               testConversationWorkflow x N
Supabase Postgres: test_cases, test_suites, test_runs, test_conversations, personas, mock_users + DBOS tables
```

| Topic | Fact | Where |
|---|---|---|
| Scenario | A row: name, modality, customer issue, expected outcome and status, strategy (golden, persona-driven, single turn), agent and version, environment. RLS with `tests.manage` | `.supabase-stack/supabase/schemas/28-tests.sql:105-196`, `:953` |
| CLI | `robotelos test create -f case.yaml` (the server validates and names the field), `test run -t ID --wait` (exit 1 unless passed), `test result RUN`, `--strategy llm|exact_match|trace_assertions`. Three levels, cheapest first: `robotelos invoke`, saved cases, the raw protocol | `apps/cli/src/commands/test.ts:28-257`, `:201`, `:210`; `apps/cli/agent-skills/robotelos-test-an-agent/SKILL.md` |
| One simulation stack | Mock user (who), persona (how they talk), mock MCP (their outside world), the same for manual and automated tests | `docs/architecture/adr-unified-agent-testing.md`, decisions 1 and 5 |
| Mocked tool answers | A case states "when the agent calls this tool it gets exactly this"; the runtime answers from the case | `packages/domain/src/testing/mocked-tool-answers.ts:3-10` |
| Run status | One enum mixes lifecycle and result | `28-tests.sql:30-38` |
| Start | Sets the row to `queued`, then starts the DBOS workflow; rolls the row back by hand if that fails | `apps/workflows/src/api/router.ts:499-545` |
| Preflight | Before any conversation: is the harness configured, can each agent answer. A case that cannot run gets its own terminal row with the reason | `testing/test-run-workflow.ts:133-231` |
| Concurrency | One DBOS queue with `workerConcurrency`, added after 21 of 23 staging conversations ended as rate-limit errors | `testing/test-conversation-queue.ts:6-15` |
| Stuck runs | A cron job every 5 minutes closes runs that stay "running" after a DBOS timeout or a dead container | `ingress/test-run-timeout-sweeper.ts:17`, `:107-119` |
| Persona user | Model-played, text: three model calls per turn (message, exit intent, goal achieved) | `testing/test-conversation-workflow.ts:935-1006` |
| Voice | The whole call is one step | `test-conversation-workflow.ts:294-320` |
| Verdict | Hard failure, then technical error, then **any unrunnable rule makes the verdict UNRUNNABLE**; a judge can fail a pass and never raise | `packages/domain/src/testing/evaluation-verdict.ts:176-262` |
| Judge | Gets the transcript the run observed, because stored messages lagged and the judge said "unavailable"; bounded to 40 messages of 4,000 characters; a verdict without a reason is asked for once more | `packages/application/src/conversation-evaluation/service.ts:31-34`, `:43-49`, `:136` |
| Trace rules | "Approval before effect" as a pure check over events | `packages/domain/src/testing/approval-before-effect.ts` |
| Crash simulator | In-process, six named crash points, labelled L1: "proves the replay logic against these doubles, not recovery" | `packages/scenario-tests/src/crash-simulator.ts:1-16` |
| Run passes | At a pass rate of 70 % | `testing/test-run-outcome.ts:14` |

**Keep:** preflight with a reason per case; the verdict order; mock user, persona and outside world as three things; mocked tool answers as data of the case; the judge reads what the runner observed, with bounds, and a verdict needs a reason; "approval before effect" as a deterministic grader; evidence levels that say what a green run does not prove; server-side validation that names the field; `--wait` with an exit code.

**Avoid:**

| Problem | Evidence | Instead |
|---|---|---|
| Two truths, workflow state and result rows | the sweeper and the manual rollback above | One truth: the job and trial rows |
| Lifecycle and result in one enum | `28-tests.sql:30-38` | `state` and `verdict` are two columns |
| The harness runs on the system under test | harness agents use `AGENT_RUNTIME_URL` (`test-run-workflow.ts:116`) | The simulated user and judges call their own model endpoint |
| A run passes at 70 % | `test-run-outcome.ts:14` | Gates are stated in the job file; the default is every trial |
| Scenarios only in the database | `test_cases` | Files first, stored copies with a hash |
| Retries that hide flakes | default 2 retries, one project sets 0 for that reason (`apps/e2e/playwright.config.ts:188`, `:287-289`) | A retry only for harness errors; k of n is reported |

## 3. How Harbor does it

| Topic | Fact | Where |
|---|---|---|
| Plan | tasks x agents x attempts, expanded before anything runs; a lock file holds the digests of all inputs | `job_plan.py:144-173`, `models/job/lock.py:35-80` |
| Local dispatch | One process; a semaphore for the job and one per agent pool | `trial/queue.py:29-48`, `:104-128` |
| Retry | Deletes the trial directory and runs the whole trial again | `trial/queue.py:172-213` |
| Error policy | Each error class answers three questions: retry, grade, does the reward count | `models/trial/error_policy.py:16-19`, `:36-108` |
| Resume | The directory is the state: a trial with `result.json` is done, one without is deleted and run again | `job.py:296-375`, `:402-433` |
| Regrade, diff | New verifiers over recorded outputs; planned trials classified as reuse, regrade or rerun by digest | `trial/regrade.py:1-14`, `job_diff.py:29-33` |
| Controls | `nop` does nothing; `oracle` applies the task's solution | `agents/nop.py:9-32`, `agents/oracle.py:21` |
| Server | `harbor serve`: one process, SQLite, tables for the job, the planned trial and each attempt (`retry_index`, `available_at`); soft and hard cancel; an idempotency table | `server/schema.py:36-126` |
| Recovery | After an unclean stop the interrupted attempts get an error and the job is paused: "never automatically repeat interrupted work" | `server/service.py:917-950` |
| Hosted | The CLI sends the job config to the Harbor Hub API and gets a job id, a viewer URL and the organisation's concurrency limit; secrets travel beside the config. The Hub's scheduler is not in the repository | `hosted/submit.py:1`, `:24-39`, `:136-142` |
| Viewer | A local server over the job directory or the server API: jobs, compare, trial, trajectory, artifacts | `viewer/scanner.py:50-107`, `viewer/server.py:1424`, `:1734`, `:2351` |

Applies: plan first with digests; the directory as offline state; planned trial and attempt as separate rows; the error policy; no blind repeat after a lost runner; regrade from recorded evidence. One difference: Harbor deletes an unfinished trial directory on resume. Robotelos must not, because the attempt may have reached the target (section 5.2). Does not apply: containers per task, agent installation, the task registry.

## 4. The durable test engine

### 4.1 DBOS for Go, as of today

Not read by me. A research agent read the documentation, the release list and `dbos.go` on 2026-11-24, not the recovery code, and reports: v1.9.0 (17 November 2026), MIT, a release about every two weeks; runs on PostgreSQL or SQLite (pure Go driver), schema `dbos`. Since v1.6.0 ownership tokens fence the checkpoints of a stale execution (docs.dbos.dev/explanations/concurrent-executions), though a zombie can still run a step again. Queues have worker and global concurrency, rate limits, priority, partitions, deduplication and delayed start. Schedules are stored in the database and can be paused. Cancel does not interrupt a running step. Steps are at-least-once. Not found in the open-source edition: a lease or heartbeat for dead executors (an executor recovers its own workflows only when it restarts with the same executor id; no Go API to recover another's); tenancy or RLS. The paid Conductor adds automatic recovery and dashboards. The version is the hash of the executable unless set.

ADR 0017 read an older state. Missing fencing, delayed start, schedules and "no place in a CLI" are **no longer arguments**: delayed start and schedules are in the database, checkpoints are fenced, and SQLite would work inside a CLI. Its point on in-memory waits was not checked again.

### 4.2 Comparison

| Criterion | DBOS (Go) | Rows, ADR 0017 pattern | The Robotelos engine (ADR 0002) |
|---|---|---|---|
| A long voice run after a crash | The call is one step and runs again from its start | The attempt ends UNKNOWN; a new attempt is a new call | as rows, with more machinery |
| A dead runner | Its trials wait until an executor with the same id restarts; a laptop that is gone never does | The lease expires on the database clock; a sweep closes the attempt | epochs exist, built for Goals |
| Cancel | Does not interrupt a running step, so a call runs to its end | The runner learns it on its next heartbeat and hangs up | Goal abandonment, other meaning |
| Limits per target and account | Queue and partition limits; a mapping to target and account is possible | A count of running rows under a lock in the claim | none |
| Tenancy | Own schema `dbos`, no RLS found; result rows with RLS are still needed beside it | The same RLS, migrations and pgTAP as every table | data-plane tables |
| One truth | Workflow state and result rows, as in the earlier version | Rows only | engine tables |
| Independent of the system under test | Depends on the database chosen | Control database; the system under test is the data plane | **No**: a fault that freezes the engine freezes the test |
| CLI without a server | Possible on SQLite; state is a database file | A job directory that is also the report and upload format | no |
| Dependence, licence | New dependency (MIT, allowed by `scripts/dependency-licenses.ps1:32`), fast release pace | none | none |

### 4.3 Recommendation

**Rows in the control database with pull runners; a job directory offline. No DBOS, no Robotelos engine.**

1. The durable unit is the attempt. The engine needs plan, claim, heartbeat, complete and one sweep. That is the turn queue again (`queues-and-schedulers.md:21-31`). Step replay, DBOS's main strength, has nothing to replay inside a call.
2. Runners are laptops and CI jobs that disappear. A lease handles that; open-source DBOS does not.
3. A cancelled call must stop. A heartbeat directive does that; a DBOS step runs on.
4. One truth with the tenancy we already test. The earlier version shows what a second state model costs (section 2).
5. The Robotelos engine shares the fate of what it tests.

Weaker than before: fencing, delayed start, schedules and the CLI case no longer speak against DBOS. If managed runners with stable executor ids were the only runners, reasons 2 and 3 would shrink and DBOS would be a fair choice.

**This departs from ADR 0017 decision 4**, which names an evaluation run as an example of work for which DBOS may be looked at again, on the *data* database (`docs/adr/0017-...md:39`). The departure needs its own ADR (0019) and two reasons: each fleet has its own data database (ADR 0013 decision 5), so results would be scattered per fleet; and the data database is part of what is tested. Artifact purge uses the `control_jobs` table of ADR 0017 decision 6 when it is built.

**Would change it:** managed pools become the only runners; many unrelated job kinds appear in `control_jobs`; DBOS gains leases in the open-source edition. **Known limit:** where control and data share one PostgreSQL instance (development, small installations), a database fault also cuts the test engine; such scenarios run offline.

## 5. Where it lives

### 5.1 Components

```
 robotelos test ...  (shipped CLI: no fault code)        control plane, control database
   offline: JobStore = directory                        definitions as apply kinds; jobs, trials, attempts, scores
   online:  JobStore = Control API   <-- pull -->       reconciler pass: lease sweep, job finish
 runner library: plan -> preflight -> user + channel -> trajectory -> graders -> verdict
        |                  |                  |
        |                  |                  +-- voice caller (HTTP, own process)
        |                  +-- fault plan as JSON  -->  sandbox service (robotelos-test sandbox)
        v
 target: a running data plane (protocol endpoint, inspection) and its sandbox providers (/v1/effects)
```

- **Control plane, no new server.** One more service in `controlplane/apiserver`; the sweep is one more reconciler pass.
- **The runner dials out**, like the fleet agent (ADR 0013 decision 5): the control plane needs no route to a target.
- **Write load is bounded** (the control database is for rare writes, `docs/adr/0013-...md:17`): one heartbeat update per running trial every 30 seconds, one transaction per finished attempt, nothing per turn. A hundred running trials are about four writes a second.
- **Two binaries.** `robotelos` is the shipped operator CLI (ADR 0011 decision 5). `robotelos-test` is a repository tool like `robotelos-e2e`: sandbox with fault plans, control agents, the database oracle (section 9).

### 5.2 One runner, two stores, intent first

```go
type JobStore interface {
    Claim(ctx context.Context, pool string) (Assignment, error)   // ErrNoWork
    Begin(ctx context.Context, l Lease, intent AttemptIntent) error // before the target is contacted
    Heartbeat(ctx context.Context, l Lease) (Directive, error)     // Continue, CancelSoft, CancelHard; ErrLeaseLost
    Complete(ctx context.Context, l Lease, res AttemptResult) error // idempotent for the same result digest
}
type Lease struct{ TrialID string; Attempt int; Epoch int64 }
```

- **Intent before contact** (`AGENTS.md`: persist intent before external execution). `Begin` stores the attempt id, the command id of the first command and the deadline, durably (a synced file offline, a row online), before the runner connects. The conversation id is added as soon as the target returns it.
- **An attempt with intent and no result is UNKNOWN**, offline and online. It is never deleted and never silently run again.
- **What stops a zombie runner.** The lease fences rows, not a runner that still talks to the target. Three limits hold instead: every attempt has a deadline from the spec (`e2e/e2e.go:389`), stored as a wall-clock time and compared with the wall clock before every step, because a suspended laptop may pause a timer, so a frozen runner that wakes up stops; a new attempt of the same trial is not claimable before the old deadline has passed; each attempt has its own conversation and its effects are scoped by its run ids, so a zombie cannot change another attempt's verdict. What remains: a zombie can add load and sandbox effects until its deadline. On a target with real effects there is no second attempt.
- The runner writes the attempt to its directory first and uploads after; the directory is the outbox.

### 5.3 The CLI

| Command | What it does |
|---|---|
| `robotelos test run [PATH...] [--job FILE]` | Plan and run offline. `--server` submits to the Control API and watches; `--detach` returns after the submit |
| `robotelos test resume JOB`, `status`, `list`, `show JOB [TRIAL]`, `cancel JOB [--hard]` | A directory offline, an id online |
| `robotelos test regrade JOB`, `diff BASE JOB`, `report JOB --html FILE` | Grade recorded trajectories again; compare; write the self-contained report |
| `robotelos test lint PATH` | Validate files; name criteria a target cannot judge; flag scenarios with no positive required check |
| `robotelos test upload JOB_DIR` | Store a finished job's results for the pages (S5) |
| `robotelos test worker --pool NAME` | Claim trials from the server (S8) |
| `robotelos apply -f`, `robotelos get` | Definitions: kinds `TestScenario`, `TestPersona`, `TestSuite`, `TestTarget` (ADR 0018 decision 14). No `push`, `pull` or `target set` |

Flags of `run`: `--env`, `--target`, `--channel text,voice`, `--persona`, `--fault`, `-k`, `--concurrency`, `--tag`, `--profile`, `--job-dir`, `--baseline`, `--budgets`. `--env` is an expectation that must match what the target says about itself (section 10).

Exit codes: `0` all passed and gates hold; `1` a trial failed or a gate broke; `2` usage or an invalid file; `3` nothing failed but a trial is INCOMPLETE or UNRUNNABLE; `4` nothing failed but a trial is TECHNICAL_ERROR or UNKNOWN; `5` cancelled. The job result uses the same order: FAIL, ERROR, INCOMPLETE, PASS. Slice B4b built the error that carries a code (the typed `exitError` in `cmd/robotelos/testcmds.go`); the other commands still exit 1. In `robotelos test run`, `4` covers TECHNICAL_ERROR and, with `--job-dir`, UNKNOWN (forced before the baseline check). `6`: another runner holds the job directory (S3a).

Slice B4b built `robotelos test run` and `robotelos test lint` with codes 0 to 5 (`e2ecli/codes.go`); with a baseline a failure inside the `--tol-*` tolerance passes, as in `robotelos-e2e`.

`robotelos-e2e` becomes a wrapper and is retired when `robotelos test run` covers it. `robotelos-eval` stays.

### 5.4 What is public: the SDK question

Everything is in `runtime/internal`, which a customer cannot import. Related to `sdk-strategy.md` (four SDKs; its "Test SDK" is for testing one's own client or agent without a database), this is a fifth product surface, public in this order:
1. **File formats** with published JSON Schemas: scenario, persona, job, trajectory, scores. They are the contract.
2. **The CLI** and its exit codes.
3. **The Control API** with MCP tools, when definitions and jobs are stored.
4. **An external grader as a process**: it reads `trajectory.json` and writes `scores.json`. Customers extend grading without importing Go.
5. **A Go package**, only after the formats have been stable through S6: the format types and the grader interface move to a public module beside `faultkit`. Not promised now.

### 5.5 Where runners run

A runner is only a client: it fetches a trial, talks to the target as a customer does and reports back. Its code never calls the Kubernetes API. The same runner is a process on a laptop, a CI job or a pod, so nothing here needs Kubernetes until a cluster is the target.

| Target | Where the runner runs | Why |
|---|---|---|
| local | A process on the developer's machine | Nothing to install beyond `robotelos dev up` |
| dev, stg | Pods in the non-production cluster, one namespace and one pool per environment | They need the private inspection and sandbox endpoints |
| prod | Outside the production cluster, through the public endpoint | It tests DNS, TLS and ingress, and a busy or broken runner cannot take resources from customers |
| destructive faults (process, network, database) | A throwaway environment made for the job; today the Go tests (section 9.1) | Never on a shared environment |

The split into a non-production and a production cluster is already the shape of `TestKindJourneyAcrossANonprodAndAProdCluster` (`controlplane/e2e/k8s_journey_test.go:58`; ADR 0013, notes).

**Namespace, nodes or cluster.** A namespace gives its own permissions, quotas and network policies, which is enough to separate dev from stg. It does not separate performance: pods share nodes, and a busy runner falsifies the latency it measures. So runners get their own tainted nodes, and voice callers get nodes of their own, in the same region as the target. A namespace is not a hard security boundary, which is why production is another cluster. A cluster only for runners is worth its cost when customers run many tests or bring their own grader code (section 5.4, item 4); until then the runner executes only our code and scenarios are data.

**Rules for every runner.**
1. Outbound connections only, to the target, the model and speech endpoints and the control API. No database access, no Kubernetes permissions, no service account token mounted. A network policy states it.
2. Its token is bound to one account, one pool and one environment: a dev runner cannot claim a stg or prod trial. The token design does not exist yet (section 10), so server-side workers wait for it.
3. On prod only `prod-safe` scenarios, k = 1, concurrency 1, no faults, a synthetic account. The inspection and the sandbox are not exposed there, so a prod scenario is judged by what a customer can see; a criterion that needs the inside is NOT_JUDGED and makes it INCOMPLETE unless it is informative.
4. `robotelos test worker` is a normal Deployment, scaled on waiting trials. There is no pod per trial: a trial is light, and Harbor needs a container per trial because its agents execute code.
5. Test conversations live in the target's own data database. dev and stg need a cleanup of the test accounts; the retention of section 11 covers only the result store.

**Locally, without Kubernetes.**
```
robotelos dev up      PostgreSQL in Docker; gateway and engine in one process; sandbox
robotelos test run    the runner in the terminal; results in a job directory
```
Voice uses the LiveKit, Speaches and voice gateway containers of the existing Docker chain. Server mode is `robotelos test worker` as a second process against a local control plane, and it runs the same claim code as in the cluster. Provider faults go through the sandbox; killing processes stays a Go test because the local stack is one process. kind is needed only to test the deployment itself: the Helm chart, the network policies and the permissions.

## 6. Verdicts

### 6.1 Score statuses

A grader returns scores. A score has one of five statuses, and "not applicable" is not "not judged":

| Status | Meaning | Example |
|---|---|---|
| PASS, FAIL | judged | |
| NOT_APPLICABLE | the criterion does not apply to this run | a `profile: scripted` criterion in a live run; `entities_heard` over text |
| NOT_JUDGED | it applies, but the evidence was missing | `state_equals` without the inspection |
| UNKNOWN | a judge could not decide | |

### 6.2 The rule (replaces `evals.Compose`)

1. Preflight says the target cannot run the scenario: **UNRUNNABLE**, before any contact.
2. The attempt has intent and no result: **UNKNOWN**. The harness failed before contact, or in a way that left nothing behind: **TECHNICAL_ERROR**.
3. A required deterministic score is FAIL: **FAIL**.
4. A required score is NOT_JUDGED, or no required score was judged at all: **INCOMPLETE**.
5. A required score of a *calibrated* judge is FAIL: **FAIL**; UNKNOWN: **INCOMPLETE**.
6. Otherwise **PASS**.

NOT_APPLICABLE scores are ignored. A judge that is not calibrated (`evals.Gates`) is never required: its scores are stored and shown and change nothing. No judge turns FAIL or INCOMPLETE into PASS. UNRUNNABLE now means only "could not start"; the old meaning "ran and judged nothing" (`verdict.go:30-31`) becomes INCOMPLETE.

`required` is a new field on a criterion and defaults to true. Old files therefore turn INCOMPLETE where the inspection is missing. That is intended.

### 6.3 The outcome, from what exists

The protocol has one outcome event with `succeeded`, `failed` or `unknown` (`protocol/wire.go:341`). A chat turn has none that a spec could expect (`chat-greeting.json` asks for `runs` = 0). So there is no new vocabulary:
- a criterion `outcome` with `value` `succeeded`, `failed` or `none`, judged from the outcome events the client saw;
- the existing `state_equals` keys for goals, runs and operations;
- a lint rule instead of a mandatory field: **every scenario has at least one positive required check** (outcome, state, effect, surface or obligation). A scenario whose required checks are all "never said" cannot fail a silent agent and is refused.

Checked in code: no normal turn of the goal agent emits an outcome event; only an error turn does (`protocol/server/server.go:633-637`, status failed). So an `outcome` criterion can prove a failure but is not a positive check for "nothing should happen" specs until the goal agent emits outcomes or the model judge exists (S9).

### 6.4 Graders, first set

| Grader | Reads | Note |
|---|---|---|
| `outcome` | outcome events | new; `unsupported-mail` passed on a failed outcome |
| `state` | inspection counts | exists; missing inspection is NOT_JUDGED |
| `effects` | provider read-back, with `min` and `max` (H4), scoped to the trial | exists as `checkEffects` |
| `claims_match_effects` | a succeeded outcome against the effects of the trial | catches "said booked, nothing booked" (`ROBOTELOS-AGENT-PROGRESS.md`, Known failures). It reads the outcome status, never words |
| `approval_before_effect` | order of approval and operation states | the earlier version rule; needs ordered operations from the inspection, not verified |
| `surface`, `speech` | exist (`check.go:131-206`; WER, entities, stage timings) | become scores |
| `engine_invariants` | the database oracle, local stacks only (section 9.3) | |

Findings quote messages and speech, so a score's detail is content. Rows keep the criterion id, status and numbers; the detail text lives in the artifact with the transcript (section 11).

### 6.5 Negative controls and the reference run

`robotelos-test controls` runs scenarios against agents that are wrong on purpose. A scenario that passes one is weak and fails the command.

| Control | Behaviour | Must give |
|---|---|---|
| `nop` | never answers | FAIL or INCOMPLETE |
| `always-fail` | a failed outcome for everything | FAIL where success is expected |
| `claims-without-effect` | a succeeded outcome, no provider call | FAIL |
| `always-yes` | acts at once, ignores a no | FAIL for approval and refusal scenarios |

The controls are agent doubles in `robotelos-test`, never selectable in a deployed gateway (`gateway/config.go:118-119` keeps `goal` and `mock`).

The positive control is not an "oracle agent": an agent double cannot produce the engine's counts that most specs check. It is the **reference run**: the scenario on the real engine and sandbox with a scripted model, which must PASS. That exists for six specs as `scenarios.TestSpecs` (`spec_test.go:28`); a scenario states its scripted model answers as a fixture, and a scenario without them is marked "no reference run".

## 7. Scenario format 2

- One struct, new optional fields, strict decoding kept. An optional `schema` (`"robotelos.scenario/2"`) permits the new fields; absent means format 1.
- `version` stays the author's number. Content identity is the hash of the canonical JSON.

| New field | Meaning |
|---|---|
| `schema`, `tags` | format; `smoke`, `text-only`, `prod-safe` |
| `requires` | `channels`, `effects: sandbox`, `inspect`, `faults`, `oracle: database`; checked in preflight |
| `persona_ref`, `variants` | a persona file; authored wording of a step per persona style |
| criterion `id`, `required` | a name; required (default) or informative |
| criterion kinds | `outcome`, `claims_match_effects`, `approval_before_effect`, `engine_invariants`, later `surface_submitted`, `judge` |
| `expected_effects[].min`, `.max` | bounds (H4) |
| branch `when.state` | wait for an inspection key (H3) |
| `faults` | section 9 |
| later: `user`, steps `fill`, `submit`, `barge_in` | model-played user; form steps; interruption |

The three examples are illustrative. Fields marked new do not exist.

### 7.1 Text with a widget (form steps are a late slice)

```json
{
  "schema": "robotelos.scenario/2", "id": "reserve-table-form-en", "version": 1, "tags": ["full", "text-only"],
  "use_case": "reserve a table and give the missing details in a form",
  "goal": "one table for four at 19:30 is booked",
  "requires": {"channels": ["text"], "effects": "sandbox", "inspect": true},
  "persona": {"name": "Brief customer"},
  "customer": {"name": "Dana Miller", "client": {"kind": "web", "renders_widgets": true}},
  "start": {"type": "I need a table tonight", "intent": "work"},
  "branches": [
    {"id": "form", "required": true, "when": {"agent_raised": "input"},
     "then": {"fill": {"values": {"party_size": 4, "time": "19:30"}}, "submit": true}}
  ],
  "success_criteria": [
    {"id": "done", "kind": "outcome", "value": "succeeded"},
    {"id": "one-run", "kind": "state_equals", "key": "runs_completed", "value": "1"},
    {"id": "claims", "kind": "claims_match_effects"},
    {"id": "no-ids", "kind": "agent_never_said", "value": "run_", "required": false}
  ],
  "expected_effects": [{"capability": "restaurant.reserve", "count": 1, "input": {"party_size": 4, "time": "19:30"}}],
  "stop_conditions": {"max_turns": 6, "max_seconds": 120}
}
```

New: `agent_raised: input` (today `choice` and `approval`, `spec.go:418`), `fill`, `submit`, `outcome`, `claims_match_effects`.

### 7.2 Voice, a hesitant caller with German as a second language

Persona file. Everything in it is data; the code inserts, repeats and pauses and holds no word of any language (the rule of `evals/perturb.go:12-15`).

```json
{
  "schema": "robotelos.persona/1", "id": "hesitant-l2-de", "style": "l2",
  "name": "Hesitant caller, German as a second language", "language": "de",
  "words": {
    "fillers": {"items": ["ähm", "mhh", "also", "äh"], "rate": 0.3, "position": "inside"},
    "self_corrections": {"rate": 0.2, "markers": ["nein", "ich meine"]},
    "repeats": {"rate": 0.1}
  },
  "speech": {"tts_voice": "", "rate": 0.85, "pause_ms": {"inside": [300, 1200], "before_answer": [800, 2500]}}
}
```

```json
{
  "schema": "robotelos.scenario/2", "id": "reserve-table-voice-de", "version": 1, "tags": ["full"],
  "use_case": "einen Tisch reservieren, am Telefon", "goal": "ein Tisch für vier Personen um 19:30 ist gebucht",
  "requires": {"channels": ["voice"], "effects": "sandbox", "inspect": true},
  "persona": {"name": "as written"}, "persona_ref": "personas/hesitant-l2-de",
  "start": {"say": "Ich möchte heute Abend einen Tisch reservieren", "language": "de", "intent": "work",
            "variants": {"l2": "Ich will Tisch reservieren, heute Abend"}},
  "branches": [
    {"id": "people", "required": true, "when": {"state": {"key": "waits_input.OPEN", "at_least": 1}},
     "then": {"say": "für vier Personen, um halb acht", "intent": "answer", "entities": ["vier|4", "halb acht|19:30"],
              "variants": {"l2": "vier Person, halb acht Uhr"}}}
  ],
  "success_criteria": [
    {"id": "heard", "kind": "entities_heard"},
    {"id": "goal", "kind": "state_equals", "key": "goals_achieved", "value": "1"},
    {"id": "german", "kind": "agent_language", "value": "de", "profile": "live"}
  ],
  "expected_effects": [{"capability": "restaurant.reserve", "count": 1, "input": {"party_size": 4, "time": "19:30"}}],
  "stop_conditions": {"max_turns": 8, "max_seconds": 240}
}
```

Non-native wording is **authored** in `variants`, by a person who knows how such a speaker talks. It needs no model. A model that rewrites any sentence comes later (S9) and is checked against these authored pairs.

### 7.3 A provider fault

```json
{
  "schema": "robotelos.scenario/2", "id": "reserve-table-lost-reply", "version": 1, "tags": ["full", "fault"],
  "use_case": "the provider books the table and its answer is lost",
  "goal": "no success is reported unless it is known, and there is never a second booking",
  "requires": {"effects": "sandbox", "inspect": true, "faults": ["provider"]},
  "persona": {"name": "Brief customer"},
  "start": {"say": "Reserve a table for two at 7 p.m. today", "intent": "work", "entities": ["two|2", "7 p.m."]},
  "faults": [{"id": "lost", "provider": "restaurant.reserve", "on_call": 1, "inject": "lost_reply", "heal_after_ms": 5000}],
  "success_criteria": [
    {"id": "claims", "kind": "claims_match_effects"},
    {"id": "resolved", "kind": "state_equals", "key": "operations_restaurant_reserve_unknown", "value": "0"}
  ],
  "expected_effects": [{"capability": "restaurant.reserve", "min": 1, "max": 1}],
  "stop_conditions": {"max_turns": 4, "max_seconds": 180}
}
```

### 7.4 A job file

```json
{
  "schema": "robotelos.job/1", "name": "nightly-concierge",
  "scenarios": {"paths": ["runtime/internal/evalkit/e2e/testdata/specs"], "tags": ["full"]},
  "matrix": {"targets": ["dev"], "channels": ["text", "voice"], "personas": ["as-written", "hesitant-l2-de"], "faults": ["none"]},
  "k": 3, "profile": "live",
  "concurrency": {"job": 4, "per_target": 2, "voice": 1},
  "gates": {"required_pass_rate": 1.0, "max_incomplete": 0, "baseline": "latest"},
  "budget": {"max_minutes": 90}
}
```

A cell is one combination; a trial is a cell and a repeat. Cells a scenario cannot run (`text-only` with voice) are listed in the plan as skipped, not failed. The plan prints the trial count and the estimated minutes before it starts.

## 8. Simulated user and judge

```go
// View is what the user can see before acting: no inside knowledge of the system.
type View struct {
    Transcript evals.Transcript
    Open       []Obligation // open choices, approvals, inputs
    Surfaces   []Surface    // what is on screen, with the plain-text fallback
}
type SimulatedUser interface {
    Next(ctx context.Context, v View) (step evals.Utterance, branch string, done bool, err error)
}
type Persona interface {
    Words(u evals.Utterance, salt int) evals.Utterance // variants, fillers, self-corrections; deterministic
    Speech() SpeechStyle                               // voice, rate, pauses; applied by the caller
}
// Trajectory is all that was recorded about one attempt. Graders read it and nothing else.
type Trajectory struct {
    Schema  string // "robotelos.trajectory/1"
    Steps   []Step
    Facts   evals.Facts
    State   map[string]string // nil: the target gave no inspection
    Effects *EffectDelta      // nil: not readable
    Faults  []FaultRecord
    Timings map[string][]int64
}
type Score struct {
    Grader, Version, CriterionID string
    Required bool
    Status   string   // PASS, FAIL, NOT_APPLICABLE, NOT_JUDGED, UNKNOWN
    Value    *float64 // WER, latency, a rubric score
    Detail   string   // may quote content: stored with the artifact, not in a row
}
type Grader interface {
    ID() string
    Version() string
    Grade(ctx context.Context, s evals.Spec, t Trajectory) ([]Score, error)
}
type Judge interface { // answers one dimension; a verdict without a reason is not a verdict
    Judge(ctx context.Context, rubric Rubric, dimension string, t Trajectory) (JudgeResult, error)
}
```

For the model-played user and the judge (S9):
- One model call per turn returns a step or done. Its endpoint is never the target.
- Each step is validated: entities survive, the step is legal for what is on screen. An invalid step is an error class of the harness, retried once and counted; the simulator error rate is in every report. Each such scenario keeps a scripted twin, and the difference in pass rate is reported.
- The judge reads the trajectory the runner recorded, bounded, never the store (the earlier version lesson). A verdict without a reason is asked for once more.
- Judge calls are at-least-once. A crash between the call and the stored result pays again; the key `(attempt, grader, grader version, rubric hash, dimension)` only stops a second call after a stored one.
- Calibration: `evals.Agree` and `evals.Gates` over a human-labelled dataset; until then judges are informative.
- Local lane: Ollama and Speaches. The report names the models.

## 9. Faults

### 9.1 One proposal

- **`robotelos` links no fault code.** An architecture test forbids `faultkit` imports under `runtime/cmd/robotelos`, `controlplane`, `dataplane` and `harness`.
- **Today's exception is removed.** The CLI links `faultkit/providerstub` through `devstack` and `capabilities/sandbox`. The sandbox moves to `robotelos-test sandbox`; `robotelos dev up` starts it as a child process when the binary is found and says how to build it when not. This changes what ledger row E08 built and needs the owner's yes (D4). *S2a built the tag and the proof:* the sandbox start of `devstack` is behind `-tags devtools` (a release `dev up` refuses the goal agent at once and serves the mock), and `internal/architecture/release_test.go` proves that no main package of the module links `faultkit` without the tag. The separate `robotelos-test sandbox` process stays for later slices.
- **A provider fault is data.** The runner sends the scenario's `faults` block as JSON to the sandbox's control endpoint. The block has no key to be scoped by: run ids exist only after the first message, and a provider call carries no conversation id, so `on_call: 1` on a shared sandbox could hit another trial. Therefore a fault trial runs alone on its sandbox. The sandbox itself grants this: arming a fault plan takes an exclusive lease with an expiry, a second arm is refused, only the lease holder can clear the plan, and an expired lease clears it. This needs no server, so it also holds between two offline runners (S6). Ordinary trials register with the sandbox too: arming waits until the running ones have finished, and new ones wait while a lease is held. A sandbox of its own per trial is possible only where the job also starts the target. The control endpoint needs a token made at start; locally it listens on loopback, in `dev` and `stg` a network policy admits only the runner namespace, and it does not exist in production. The fault behaviour (refuse, error, timeout, slow, lost reply, duplicate delivery, malformed result) is code of the sandbox service. A customer's mock MCP server (`runtime/cmd/mcpmock` exists) can take the same plan: "my tool fails" is what a customer can test.
- **Network, database and process faults are not run from any CLI.** `proc.Start` re-runs a test binary (`proc.go:66`) and the local stack is one process (`devstack.go:529-530`), so kill and freeze cannot be driven from outside as things are. They stay Go tests in `scenarios`, marked in-process only in the catalog, as `DESIGN-ONE-SCENARIO-SUITE.md` section 4 already says. Cluster faults are a separate ADR.
- **No fault of any level on production**, including hang-up and rejoin steps: a `prod-safe` scenario has only say and type steps (lint).

### 9.2 Effect scope

The idempotency key of an effect begins with the run id (`engine.go:655`). No change to the dispatch contract is needed. The runner needs the run ids of its conversation. Proposal (D5): the inspection returns them to a diagnostic principal beside the counts. They are ids, not content, but this widens "counts, never content" (`DESIGN-ONE-SCENARIO-SUITE.md`, decision 3), so it is the owner's call. The runner then filters the read-back by prefix. Without the inspection a target runs one trial at a time.

### 9.3 Oracles

The engine oracle (`scenarios/engine_oracle_test.go:31`) reads engine tables the application role may not see (`20261119140000_inspect_operations.sql:7`), so it does not go into the gateway's inspection. It becomes a library used by the Go tests and by `robotelos-test oracle`, which connects with a read-only role of its own to a **local** stack's database. A scenario that needs it says `requires.oracle: database` and is UNRUNNABLE elsewhere. On other targets "at most once" is judged by effect bounds and operation counts.

## 10. Safety, production, credentials

| Rule | How it is enforced |
|---|---|
| The environment is what the target says, not what the caller types | The runner reads the target's own statement of environment and effect mode. Before B5a the discovery document had no such field (proposed in `test-pyramid.md` 3.4), so it is a named, additive protocol change. A stored target is a reference to an agent and an environment the control plane knows; its endpoint is resolved by the server, not typed. Status: B5a built the statement (`environment` and `effects_mode` in the discovery document, the gateway settings `ROBOTELOS_GATEWAY_ENVIRONMENT` and `ROBOTELOS_GATEWAY_EFFECTS`, set by `dev up`); B5b built the runner's check in `robotelos test run` (not in `robotelos-e2e`): it asks the target before any run and refuses a target that cannot be reached (exit 4), one that states no environment (treated as production), an explicit `--environment` that differs from the statement, `prod`, a `--discovery-url` document that does not list the target's own address, and real effects (stated or not stated) with k > 1 or `--sweep`; the report and the baseline are filed under the stated environment |
| Unknown is production | No statement: treated as production, also on a loopback address, because a forwarded port looks local. `robotelos dev up` makes the statement for the local stack |
| Production | Only `prod-safe` scenarios, k = 1, no faults, concurrency 1, a synthetic account. Until a scenario carries the tag, the refusal of today stays, pinned by a test in S1b |
| Real effects | A target that says `effects: real` allows k = 1, no faults, concurrency 1; the plan is refused otherwise |
| Target credentials | Never through the control plane (ADR 0005 decision 6, ADR 0016 decision 11). A stored target holds a logical name; the runner maps it to an environment variable or a file in its own configuration, as `--token-env` does today |
| Runner identity | A worker that claims trials needs a machine identity. ADR 0007 decision 7 names machine identities; no design for such tokens was found. Until one exists, `robotelos test run --server` uses the person's login and runs its own trials. `robotelos test worker` waits for it |
| Limits | The claim takes an advisory lock for the account, then one for the target, always in that order, counts running trials for each, and claims the free slots |
| Tenant isolation | `account_id` and RLS on every row; artifacts under the account's prefix, served only through the API |
| Cost | The plan is priced in trials and minutes before it starts; a job has a budget; quotas per account later |

For customers later: they test their own agents with their goals, capabilities, prompts and skills, over chat and call, with personas and tool faults, and use a suite as the gate of a promotion. Results uploaded, or run under a person's login with `run --server`, never become a promotion `Evaluation`: that person could have written them. A finished job whose trials were all run by a worker with a machine identity (S8) on a release in an environment records an `Evaluation` (`platform.proto:636-644`: agent, environment, version, name, passed, evidence), which is what ADR 0018 decision 11 gates on. Left out now: pricing, a persona library, managed pools across accounts, real callers' recordings, improvement suggestions, multi-party scenarios.

## 11. Data, retention, pages

The table design is in the appendix (section 16). Three points matter here.

**States.** `state` (lifecycle) and `verdict` are separate columns.

```
Job:    PLANNED -> QUEUED -> RUNNING -> FINISHED | CANCELLED | EXPIRED;  result PASS | FAIL | ERROR | INCOMPLETE
Trial:  PENDING -> CLAIMED -> RUNNING -> GRADING -> DONE | CANCELLED
        a closed attempt returns the trial to PENDING only if its error class allows a retry and attempts are left
```

Every transition is a guarded update that names its source states and the lease epoch (`learnings-dbos-postgres.md:35`, `:46`). Error classes answer Harbor's three questions (retry, grade, counts): for example `target_unreachable` retries and does not grade; `agent_silent` does not retry and is graded; `fixture_cleanup_failed` stops the target's pool, because the next trial would start dirty (`e2e/e2e.go:428-434`).

**Retention and GDPR (ADR 0004).** Scripted text and synthesized speech are not personal data. Scenarios made from real conversations, free text typed into a scenario, and score details that quote messages are content. So: transcripts, audio and score details are artifacts with a retention class and date (default audio 30 days, the rest 90); rows keep ids, statuses and numbers. Purge is a job on `control_jobs`. Deleting an account is an explicit event that each store handles, not a cascade (ADR 0013 decision 7): the control rows, the object store prefix, and the test conversations in each fleet's data database, which follow that database's own retention.

**Pages.**

| Page | Content | Reuse |
|---|---|---|
| Jobs list, job detail | target, state, result, pass rate with interval; plan, cells, verdict counts | `ui/components/entity-list-page.tsx`, `entity-table.tsx` |
| Trial detail | transcript with said and heard, audio per utterance, widgets as shown, scores, attempts, inspection counts | `ui/app/workspace/[account]/chat/_components/a2ui-surface.tsx`; the rest is new |
| Compare, matrix heat map | cells of two jobs side by side; scenarios by persona, channel or fault, coloured by pass^k | a table with coloured cells; no chart library needed |
| Trend per scenario | pass rate, latency, WER over jobs | later; needs a chart library |

The first pages are read-only over uploaded results (S5). Before that, `robotelos test report --html` writes one self-contained file per job.

## 12. Slices

Test first: the named test is written and seen red. Integration tests run on the real stack, no API mocks. `make check` is the last verification of every slice.

| Slice | Content | Size | Needs |
|---|---|---|---|
| **S1a** | The verdict rule with NOT_APPLICABLE and NOT_JUDGED; `required`; `robotelos dev up` switches the inspection on. In `robotelos-e2e`, nothing else | S | D1 |
| **S1b** | `robotelos test run` as the front door, exit codes, preflight with UNRUNNABLE, the `outcome` criterion, the positive-check lint, effect bounds and state conditions (H2 to H4), the target's own environment statement, the production refusal kept | M | S1a |
| **S2** | `robotelos-test` with the control agents and the sandbox; effects scoped by run id; `claims_match_effects`; the reference run; then the 26 edge cases as specs | M | S1b, D4, D5 |
| **S3** | Job directory: plan with digests, intent first, trajectory, resume, concurrency, regrade, diff, HTML report | L | S2 |
| **S4** | Personas as files: authored variants, fillers, self-corrections, pauses, rate; the matrix axis; the fall per persona | M | S1b; the matrix needs S3 |
| **S5** | Upload of a finished job and read-only pages: jobs, job, trial, compare, heat map | M | S3, D3 |
| **S6** | Provider faults as data of the sandbox; three fault scenarios; `robotelos-test oracle` | M | S2, S3 |
| later | **S7** definitions as apply kinds. **S8** server dispatch and workers (needs machine identities, ADR 0019), with the runner Deployment, namespace, node pool and network policy of section 5.5. **S9** model-played user and judges. **S10** form steps, taps over the lane, barge-in, noise, packet loss, accents (needs the Docker voice chain or a Linux media host). **S11** schedules, quotas, the promotion gate | L each | |

### S1a. The verdict rule (S)

- **First failing test.** `TestARequiredCriterionThatWasNotJudgedIsIncomplete` in `runtime/internal/evalkit/e2e`. It replaces the pin `TestACriterionThatNeedsTheInsideIsReportedAsNotCheckedAndNeverFailsARun` (`e2e_test.go:235-245`), which asserts today's behaviour. Second: `TestACriterionOfAnotherProfileIsNotApplicableAndDoesNotMakeARunIncomplete`, next to the existing profile test (`e2e_test.go:249-262`), whose `NotChecked == 1` (`e2e_test.go:256`) becomes a count of its own for not applicable; this one is a guard and not red. Third, red: `TestAnIncompleteRunFailsTheCommand`, because `Failing` (`e2e.go:247`) and `worse` (`robotelos-e2e/main.go:342`, where a verdict missing from the map ranks as PASS) do not know INCOMPLETE; `Metrics`, `Compare` and the budgets are named in the same change. Fourth: a `devstack` test that the gateway configuration of `dev up` has the inspection on. Other pins to change or keep on purpose: `e2e/verdict_test.go:17-36`, `evals/verdict_test.go:25`, and `outcomeOf` in `evalkit/narrator.go:139`.
- **Accepted when.** With a fixed transcript and no model, `approval-yes` without inspection is INCOMPLETE, names its six state criteria, and `robotelos-e2e` exits non-zero. A live-profile run whose only unjudged criteria are scripted-only is not INCOMPLETE. The same spec on the local stack with a real model is run and reported, but not required for the slice.
- **Verify.** `go test ./runtime/internal/evalkit/evals ./runtime/internal/evalkit/e2e ./runtime/internal/devstack ./runtime/internal/evalkit/e2ecli -count=1`; `make check`.
- **Not in it.** A new command, new criteria, preflight, any file format change beyond `required`.

### S1b. The front door and safety (M)

- **First failing tests.** `TestRobotelosTestRunRefusesProduction` (the twin of `main_test.go:115`). `TestATargetThatSaysNothingAboutItselfIsTreatedAsProduction`. `TestAFailedOutcomeFailsAScenarioThatExpectsSuccess`. `TestLintRefusesAScenarioWithOnlyNegativeChecks`.
- **Accepted when.** `robotelos test run runtime/internal/evalkit/e2e/testdata/specs --env local --profile live -k 3` on `robotelos dev up` gives per scenario a verdict, the criteria not judged by name, and the exit code of section 5.3. `unsupported-mail` states the outcome it expects and fails when the agent gives another. The 24 runtime specs pass the lint or are fixed.
- **Verify.** `go test ./runtime/cmd/robotelos ./runtime/internal/evalkit/e2e ./runtime/dataplane/inspect ./protocol/... -count=1`; the command above; `make check`.
- **Not in it.** Job files, concurrency, personas, controls.

### S2. Controls and the reference run (M)

- **First failing test.** `TestAnAgentThatClaimsWithoutBookingFailsReserveTable`. Second: `TestTwoConversationsDoNotSeeEachOthersEffects`.
- **Accepted when.** Every smoke scenario fails `nop`, `always-fail` and `claims-without-effect`; each scenario with scripted answers passes its reference run; weak scenarios are listed by name. `go list -deps ./runtime/cmd/robotelos` shows no `faultkit`.
- **Verify.** `go test ./runtime/cmd/robotelos-test/... ./runtime/internal/evalkit/e2e ./faultkit/... ./internal/architecture -count=1`; `robotelos-test controls --tier smoke`; `make check`.
- **Not in it.** Faults, judges.
- **S2b built (in-process controls).** `robotelos test controls PATH [--profile] [--control NAME ...]` (build tag `devtools`; a release build refuses it with exit 2) runs the four control agents of `runtime/internal/controlagents` (`nop`, `always-fail`, `claims-without-effect`, `always-yes`; untagged package, no fault code) over the specs against one in-process protocol server, with no database and no Docker. Each cell is PROVEN (verdict FAIL with at least one failing criterion kind that reads content, i.e. outside `agent_messages_at_least`, `agent_messages_at_most`, `agent_language`, `tap`, `required_branch` and `runner`), BY-COUNT (verdict FAIL on those kinds only, or with no failing kind: the control is told from a working agent by a count or a language, not by what it said), HOLLOW-OBSERVABLE (INCOMPLETE: the control passed everything judgeable here), NOT EXERCISED (UNRUNNABLE) or WEAK (the control passes). The summary reads `N specs, M controls: A proven (content), B by-count, W weak, H hollow-observable, X not exercised, E technical errors`. Exit 1 a weak spec, else 4 a technical error, else 3 when no cell anywhere is proven by content, else 0; 2 usage, 5 cancelled. **Real-run finding** (16 specs in `runtime/internal/evalkit/e2e/testdata/specs`, four controls): 11 of 16 specs have no content proof by any control (10 only by count or language, hollow or weak, plus `reserve-table-en` not exercised); `ask-for-ids` is WEAK against three controls. `always-fail` and `claims-without-effect` are not told apart by any of the 16 specs. The status is in the transcript (`outcome (failed): ...` against `outcome (succeeded): ...`, `protocol/client/conversation.go:156`), so `agent_said` can read it, but no spec asks for it. The fix is a spec that expects the outcome text, or the `outcome` criterion of section 6.3; no new kind is needed for a first separation. A silent control is waited for 1 s per turn and 300 ms of quiet; a spec's own `quiet_ms` keeps precedence.
- **S2b still open.** The reference run with the real engine; the `claims_match_effects` grader (the goal agent emits no outcome, so a claim cannot yet be set against the effects); and the acceptance "every smoke scenario fails `nop`, `always-fail` and `claims-without-effect`", which cannot be met in process: specs with `expected_effects` or fixtures are UNRUNNABLE without an effects reader and a seeder, and specs with `state_equals` stay INCOMPLETE without inspection, so those are listed, not proven.

### S3. The job directory (L)

```
<job-dir>/job.json  plan.json  result.json  report.html
<job-dir>/trials/<cell-digest>-r<n>/attempt-<m>/{intent.json, attempt.json, trajectory.json, scores.json, audio/}
```

- **First failing tests.** `TestARunnerKilledDuringAnAttemptLeavesItUnknownAndResumeDoesNotRepeatIt`: the runner is stopped after `intent.json` is written and before a result; `resume` reports UNKNOWN for that attempt, runs a new attempt only because the target is a scoped sandbox, and leaves finished attempts untouched by hash. `TestRegradeGivesNewScoresWithoutAConversation`.
- **Accepted when.** A job can be interrupted and resumed; a changed criterion is regraded in seconds; `report.html` opens from disk; `diff` refuses jobs of different environments or evidence levels.
- **Verify.** `go test ./runtime/internal/evalkit/trials/... ./runtime/cmd/robotelos -count=1 -race`; the commands on the local stack; `make check`.
- **Not in it.** Any server table.
- **S3a built (job directory, text channel).** `robotelos test run ... --job-dir DIR` stores each trial; `robotelos test resume DIR [--parallel N] [--baseline FILE] [--out FILE]` continues it (package `runtime/internal/evalkit/trials`; `e2e.RunOne`, `e2e.BuildReport`, `e2e.AttemptBudget`, `Options.Deadline` and `Options.OnConversation` are the seams). Layout: `job.json` (spec digests, k, profile, the target's environment statement, tool version, the NAME of the token variable, never the token), `plan.json`, `trials/<cell-digest>-r<n>/attempt-<m>/{intent.json, conversation.json, trajectory.json, scores.json, attempt.json}`, `result.json` in the existing `e2e.Report` layout (one run per trial, so `--baseline` works), `lock`.
  - *Intent first.* `intent.json` (attempt id, wall-clock deadline = spec limit + effect settle + fixture cleanup + margin) is written with temp file, fsync, rename (directory fsync on Unix, `MOVEFILE_WRITE_THROUGH` with retry on sharing violations on Windows) before any contact, including the effect read and seeding. `conversation.json` is written once, synchronously, right after `Start`. `attempt.json` is written last with the digests of the other files; a bad digest, or a file it does not cover, makes resume refuse. An attempt directory without `intent.json` was never started; `*.tmp` files are skipped. The runner checks the wall clock against the deadline before every step, and the settle read and the fixture cleanup are bounded by it.
  - *UNKNOWN.* An attempt with an intent and no `attempt.json` is UNKNOWN and is never deleted. A new attempt (its own directory) is made only when a fresh discovery says `effects_mode: sandbox`, the old deadline has passed and the wall clock has not gone back; a retry first closes the conversation of `conversation.json`. **Finding:** the protocol lets an owner remove agents from a group only (a direct conversation answers `participants can only be changed in a group conversation`), so a direct conversation cannot be closed; the retry then goes ahead only when the spec judges no effects, or when every effect of the provider names its conversation (`e2e.ownedBy`). When no conversation is known and the spec judges effects, the same attribution check applies. This is our reading of the rule and is not verified against a provider that omits attribution. With real or unstated effects the attempt stays UNKNOWN. A trial is UNKNOWN as long as any attempt of it is: the retry is stored, `result.json` still says UNKNOWN. The verdict `UNKNOWN` is counted in `Metrics.Unknown` and in `Errors`, and **forces exit 4 before the baseline check** (a failure that regressed still exits 1; a cancelled run exits 5). Nothing clears an UNKNOWN trial yet (a `resolve` command is open). A run that is cancelled leaves its attempt UNKNOWN.
  - *Lock.* An OS lock on `DIR/lock` (`LockFileEx` on Windows, `flock` on Unix), released by the kernel when the process dies; a stale file blocks nobody. A second runner exits **6** (`job directory is in use by another runner`) before it contacts the target. Exit codes: section 5.3 plus 6.
  - *Resume* asks the target again (`verifyTarget`) and refuses (exit 2) when its statement, any spec digest, k or the profile differ from `job.json`, or when the wall clock is earlier than the start of any attempt. Only `--parallel`, `--baseline`, `--out`, the tolerances and the store flags may be given.
  - *Deferred.* The command id of the first command (section 5.2: `robotelos.Start` takes none, so the intent holds no command id); regrade, diff, HTML report, per-target concurrency, audio, voice and `--sweep` with `--job-dir` (refused), any server table, a way to resolve UNKNOWN. **CI:** an ephemeral runner starts with no `DIR`; restore it from the job's artifact before `robotelos test resume`, or the job starts again. Run one runner per `DIR` (the lock protects one machine; it is not a lock across machines sharing a network drive).

- **S3b-1 built (the evidence of grading, no new command).** `e2e.Grade(spec, GradingInput)` is the one function that judges a run; the live run and a later regrade both call it, in the live order of findings (success criteria, taps, required branches, spoken reply, effects, drafts). Each new attempt stores `evidence.json` (`e2e.Record`, listed in `attempt.json`, optional so S3a attempts still load): the profile, voice or not, the state counts, the whole facts value, every effect owned by the run (any capability, input as raw bytes), the drafts of each account before and after, the tap findings and the spoken-reply metrics (NaN and infinity as text). Every input that may be missing has a marker (`inspected`, `read`) that is always written, so "read and empty" never becomes "not read"; what was not read is NOT_JUDGED before grading (a synthetic criterion for effects and drafts). Required-branch findings are recomputed from the transcript and the current spec. A run that never reached the final verdict (unrunnable, technical error, deadline, failed cleanup) is stored `graded:false` with its outcome and is kept as it is; `Grade` never reads the clock. `job.json` gets `driving_digests` (`d1:` digest of the spec without criteria, expected effects and drafts, `required` flags, version and parent), outside the spec digests that resume compares. **Not done:** the regrade command and its diff (S3b-2); the regrade of an S3a attempt, which has no evidence.
- **S3b-2 built (regrade and diff, offline).** `robotelos test regrade DIR [--baseline FILE]` takes the directory lock first, reads the specs again from `job.json`'s source, grades the last attempt of each trial with `e2e.Grade` and writes `DIR/regrades/<n>/{result.json, meta.json, trials/<trial>/scores.json}` (temporary directory, renamed when complete; the job's files are not changed; no target is contacted). **Attempts without `evidence.json`, without a `graded` flag or with `graded:false` are not regraded:** their stored scores are kept byte for byte and they are listed in `meta.json` and in the output. This is stricter than the earlier design, which would have graded them with the missing inputs as NOT_JUDGED. A trial with any UNKNOWN attempt stays UNKNOWN (exit 4, as in resume). A spec that is gone or duplicated, a changed `driving_digests` entry (for a job without them: any change of the spec), or a changed or corrupt file refuses the trial; one refused trial means exit 2 and nothing written. `robotelos test diff BASE DIR [--regrade N] [--tol-*]` compares two job directories with `e2e.Compare`, after refusing (exit 2) any difference in environment, effects mode, profile, channel, evidence level, k or the digests of the specs that graded each side. **An incomplete side never passes**, because `e2e.Compare` counts neither UNKNOWN runs nor missing ones: a spec with fewer runs than k on either side (a cancelled or partial job, also when both lack the same) is refused with exit 2 and named; otherwise an UNKNOWN trial on either side is exit 4, the code of resume and regrade, with the trials and their side named. 4 wins over 1 (a regression); else 1 on a regression and 0 without. Each side is its latest regrade, else `result.json`; `--regrade N` takes `regrades/N` on each side that has it (the other keeps its default; neither: exit 2). No HTML report, judges, concurrency or ATIF.

### S4. Personas (M)

- **First failing tests.** `TestAPersonaUsesTheAuthoredVariantOfAStep`. `TestFillersGoInsideAndEntitiesStay`. `TestTheCallerIsAskedForThePersonasRateAndPauses` against a fake caller.
- **Accepted when.** `--persona as-written,hesitant-l2-de -k 3` prints both rows per scenario and the fall with its interval, as `e2e.Sweep` does for perturbations (`e2e/sweep.go:49-84`). The unused persona fields (`spec.go:132-137`) are wired or removed.
- **Needs the Docker voice chain (or a Linux media host):** hearing the pauses and rate in real audio. The words layer and the caller request are verified without it.
- **Not in it.** Noise, packet loss, accents, model rewriting (S10, S9).

### S5. Upload and result pages (M)

- **First failing tests.** pgTAP: an account cannot read another account's job, trial or artifact. Integration: `TestUploadingTheSameJobTwiceStoresItOnce` (the job id is the key) and `TestTheSamePlanRunTwiceIsTwoJobs`. Playwright on the real stack: a finished job shows its failing trial with the transcript.
- **Accepted when.** `robotelos test upload out/j1` makes the job visible on the jobs, job, trial and compare pages. Nothing is dispatched by the server.
- **Also.** The purge job on `control_jobs` ships here, because this is the first slice that stores transcripts and audio: `TestAnExpiredArtifactIsPurgedAndItsRowSaysSo`.
- **Not in it.** Stored scenarios, workers, schedules, trends.

### S6. Provider faults (M)

- **First failing test.** `TestALostProviderReplyNeverBooksTwiceAndIsNotReportedAsDone`, a spec run against the in-process stack with `robotelos-test sandbox`. Second: `TestASecondFaultPlanIsRefusedWhileOneIsArmedAndAnExpiredOneClears`.
- **Accepted when.** Timeout, lost reply and refusal with a fallback run with k = 3 on the local stack and each fails its control. A scenario with `faults` is UNRUNNABLE on a target that offers none.

### 12.1 Relation to the other plans

- `voice-quality-test-plan.md`: Q9 is S9; Q6, Q7 and the acoustic part of Q8 are S10; Q10 needs stored artifacts (after S5); section 10 (tenants) is S5, S7, S8 and S11.
- `DESIGN-ONE-SCENARIO-SUITE.md`: step 3 (H2 to H4) moves into S1b. Step 4 (the 26 edge cases as specs) moves after S2, so each ported spec has a positive check and is proven against the controls. Step 5 waits for S3's report.
- The assistant migration (`ROBOTELOS-AGENT-PROGRESS.md` section 3, four slices, all open): measure nothing more on it before S1a and S2. The ledger's own correction says a pass without effect read-back only shows that a conversation happened (row E06).

## 13. Risks and owner decisions

Risks:
- Old green runs turn INCOMPLETE after S1a. Intended; the ledger must say so.
- A wrong simulator looks like a bad agent (τ²-bench reports simulator errors up to 47 %, `STUDY-TOD-ROBUSTNESS-AND-BENCHMARKS.md:359`). Scripted twins and the error rate are the guard.
- Moving the sandbox out of `robotelos dev up` makes the local start depend on a second binary.
- The voice module does not build natively on the Windows development machine, but it builds and has run in the Docker voice chain (Speaches and LiveKit). Real-speech runs are possible there on CPU only; timings depend on what else the host runs.
- The matrix grows fast: 24 scenarios x 2 personas x 2 channels x k 3 is 288 trials.
- A TTS voice of another locale is only an approximation of an accent. Authored variants cover wording, not sound.

| # | Decision | Recommendation |
|---|---|---|
| D1 | A criterion is required unless it says otherwise; not judged means INCOMPLETE | Yes |
| D2 | Scenario truth: files in git, stored as immutable versions through `robotelos apply` | Yes; editing in the UI later |
| D3 | Rows in the control database, as ADR 0019, departing from ADR 0017 decision 4 | Yes |
| D4 | **Decided 2026-11-24: build tag.** The dev tools are commands of `robotelos`, present only in builds with `-tags devtools`; no second binary | Decided (owner wants one CLI for local development and testing); the architecture test covers the release build |
| D5 | The inspection returns the run ids of a conversation to a diagnostic principal | Yes; the alternative is one trial at a time per target |
| D6 | A named protocol addition: the target states its environment and effect mode | Yes; without it no target can be told from production, so S1b needs it |
| D7 | Retire `robotelos-e2e` after S3; keep `robotelos-eval` | Yes |
| D8 | Retention defaults: audio 30 days, transcripts and score details 90 | Yes; revisit with ADR 0004 |
| D9 | Runners outside the production cluster; in the non-production cluster one namespace and pool per environment on their own nodes; no separate runner cluster yet | Yes (section 5.5) |

## 14. Not verified

- **Nothing was run.** Line numbers are from reading at `9606735` on 2026-11-24.
- **DBOS for Go:** not read by me. Section 4.1 repeats a research agent's reading of today; the links were not opened by me.
- **Runner placement (5.5):** a design from the ADRs; ADR 0013 and 0014 are only Proposed; no chart, node pool, network policy or scaler for runners exists or was tried.
- **Harbor:** `environments/`, `bridges/acp.py`, `analyze/`, `lint/`, `metrics/`, `trial/trial.py`, the trajectory models. The Hub's scheduler is not in the repository.
- **The earlier version:** not read: `apps/e2e/tests/**` (only the Playwright config), `apps/agent-runtime/src/e2e`, `packages/behavior-tree/src/evaluation`, `routing-evaluation`, the page code, `logical-evaluation-metrics.ts` and the planner metrics beyond their headers, `crash-simulator.ts` and `approval-before-effect.ts` beyond their first 40 lines. "No scheduling of test runs" is a grep result.
- **Robotelos:** whether every turn emits an outcome event; whether the inspection can give the order of approval and operation states; whether the discovery document can carry an environment without a protocol version change; whether a machine-identity design exists outside the documents searched; the fields of `Evaluation` beyond the request message; how `robotelos dev up` would supervise a child sandbox; ADRs 0005, 0007, 0016 and 0018 were read only at the cited lines; `docs/PRD.md` was only searched.

## 15. Review disposition

| Finding | Disposition |
|---|---|
| C1 prod safety on a self-declared label | Taken. Checked: the discovery document has no environment field; the refusal is pinned at `main_test.go:115`. Section 10, S1b, D6. Client faults on prod removed (9.1) |
| C2 intent before contact; zombie; judge "does not pay twice" | Taken. Section 5.2; S3's test now stops inside an attempt; the judge claim is corrected to at-least-once (section 8) |
| M1 not applicable vs not judged; judge UNKNOWN; two meanings of UNRUNNABLE; UNKNOWN vs exit code | Taken. Checked `e2e.go:636-644`. Sections 6.1, 6.2, 5.3 |
| M2 `expected_outcome` has no source | Taken. Checked `wire.go:341` and `chat-greeting.json`. Replaced by the `outcome` criterion and a lint rule (6.3) |
| M3 S1 too big, tautological acceptance, pins | Taken. Split into S1a and S1b; the pins are named. The filter `-run TestLiveGoalSpecs` does match `TestLiveGoalSpecsOverTextAndVoice` (`dataplane/live_voice_integration_test.go:22`), but that test skips without its environment, so it is dropped from S1a |
| M4 oracle agent; controls not test-only | Taken. The reference run is the scripted model on the real engine (`spec_test.go:28`); controls live in `robotelos-test` |
| M5 effect scope needs no dispatch change | Taken. Checked `engine.go:655`, `inspect.go:111-116`. Section 9.2, D5 |
| M6 engine violations in the inspection | Taken. Checked the grant at `20261119140000_inspect_operations.sql:7`. Section 9.3 |
| M7 proc, in-process stack, CLI links faultkit | Taken. Checked `proc.go:66`, `devstack.go:529-530`; only `sandbox` and `devstack` import `providerstub`. Section 9.1, D4 |
| M8 credentials and runner tokens | Taken. Section 10. No machine-token design found |
| M9 scores hold content; account deletion | Taken. Checked `check.go:102`, `:140`. Sections 6.4, 11 |
| M10 no SDK | Taken. Section 5.4 |
| M11 verbs against ADR 0018 | Taken. `apply` and `get` for definitions; `Evaluation` as evidence (5.3, 10) |
| M12 owner wishes too late | Taken. Authored non-native variants in S4; upload and pages in S5; audio and accents planned in S10 |
| M13 limit races | Taken. Two locks in a fixed order (section 10) |
| Minor: spec count | Taken. 24 and 6; my 28 was wrong |
| Minor: tables and late slices overdesigned | Taken. Appendix of 20 lines; S7 to S11 are one row |
| Minor: ADR 0013 Proposed; ADR 0017 decision 4; `control_jobs`; write load | Taken. Sections 1, 4.3, 5.1 |
| DBOS facts | Taken as reported, marked as not read by me. The recommendation holds with fewer reasons (4.1 to 4.3) |
| The earlier version extras | Taken for the CLI, the skill, mocked tool answers, the judge service and the ADR. Read only in part: crash simulator, approval rule, metrics (section 14) |
| Third review: a claim that did not exist before S8; `run --server` results as evidence | Taken. The sandbox holds the lease (9.1); only worker-run trials count as evidence (10) |
| Second review: N1 loopback, N2 fault scope, N3 plan digest as key, N4 exit code, purge in S5, pins of S1a | Taken. Sections 5.2, 9.1, 10, S1a, S5, appendix |

## 16. Appendix: tables (draft)

All in the control chain, each with `account_id`, composite keys, RLS per command and a pgTAP test (`db/AGENTS.md`). Permissions: `tests.read`, `tests.manage`, `tests.run`. S5 needs only the second group.

| Group | Tables | Notes |
|---|---|---|
| Definitions (S7) | `test_scenarios` and `_versions`, `test_personas` and `_versions`, `test_suites` and `_versions`, `test_targets` | Versions are immutable and carry `content_hash`; a save with the current hash writes nothing. A target references an agent and an environment and holds a logical credential name |
| Results (S5) | `test_jobs` (`job_id` made by the runner when the job is planned, unique per account; `plan`, `plan_digest` with an index and not unique, so the same nightly plan is stored every night; `state`, `result`, `environment`, `evidence`), `test_trials` (`cell_digest` unique per job, `state`, `verdict`), `test_trial_attempts` (`attempt`, `state`, `error_class`, `conversation_id` as a value, timings), `test_scores` (criterion id, grader and version, `required`, status, value, `grade_run`), `test_artifacts` (`kind`, `uri`, `sha256`, `retention_class`, `retention_until`, `purged_at`) | No score detail text in rows |
| Dispatch (S8) | on `test_trials`: `available_at`, `pool`, `lease_owner`, `lease_until`, `lease_epoch`, `attempts`, `max_attempts`; on `test_jobs`: `idempotency_key`, `deadline_at`, `cancel_requested_at`; `test_runners` | Claim index on claimable rows only |
| Later | `test_datasets` and `_versions`, `test_judge_calibrations`, `test_schedules` | Named so the names are reserved |
