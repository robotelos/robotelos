> Status: PROPOSED | 2026-12-11 | Read against main (8365ecc); nothing run; marks are proposals

# Trust zones, database roles and principal scope

This is the inventory that issue robotelos/robotelos#408 asks for (parent #389). It maps which zone of the system calls which,
which database role may cross accounts, and whether each asynchronous, cached, replayed, artifact, workspace and vector path
is scoped to a principal, to an account, or not at all. It is a map of evidence, not a design. The threat model, the
assets and the ranked threats are in [security-assessment.md](security-assessment.md); this document does not repeat them.

**Rules of this inventory.**

- Every claim cites `path:line` on `main` at 8365ecc. Nothing was run; the marks come from reading SQL and Go.
- A duty of a database role is derived from its GRANTs and POLICIES, not from comments in the migrations.
- A path is "scoped" only where a predicate that enforces it is cited. A path without such evidence is **not checked**.
  A path the search did not find is **not found**, with the search terms used.
- An untraceable path is an open question (section 6), never "safe".
- Each "intended" or "needs narrowing" mark is a **proposal** for the owner, with its reason. No ADR is changed.
- Agent Substrate behaviour is an assumption throughout; nothing here was checked on a live cluster.

## 1. Trust zones and their cross-zone calls

| Zone | Entry point | Cross-zone calls (evidence) |
|---|---|---|
| Control plane (web console, Control API, fleet coordinator) | `cmd/robotelos-control-plane` → `runtime/controlplane/app` | Control database as `robotelos_app`, `robotelos_control` and `robotelos_fleet` (logins at `deploy/helm/robotelos-control/templates/roles.yaml:17-19`). Serves fleet sync and binds every fleet transaction to one fleet with `set_config('robotelos.fleet_id', …)` (`runtime/controlplane/fleetsync/fleetsync.go:118`, `runtime/controlplane/fleetsync/observe.go:92`). OIDC provider, signing keys, MCP checks: see [security-assessment.md](security-assessment.md) section 5 |
| Data plane: gateway | `cmd/robotelos-data-plane` role `gateway` (`runtime/dataplane/roles.go:14`) | Opens an application pool and a worker pool (`runtime/dataplane/gateway/gateway.go:63`, `runtime/dataplane/gateway/gateway.go:67`) and optionally the data database (`runtime/dataplane/gateway/gateway.go:76`). The startup check of the role covers the application and data pools only (`runtime/dataplane/gateway/gateway.go:206-218`), and it reads the attributes of `current_user` only, not of the roles it is a member of (`runtime/dataplane/gateway/datapool.go:56-67`). Live frames travel over PostgreSQL NOTIFY (`runtime/dataplane/gateway/gateway.go:93`) |
| Data plane: gateway worker (turn queue) | same process, `WorkerDatabaseURL` (`runtime/dataplane/gateway/config.go:40-42`) | Claims a turn of any account through the worker pool (`runtime/dataplane/conversations/postgres/store.go:951-963`), then reads and writes the conversation through the application pool bound to the conversation's home account (`runtime/dataplane/conversations/postgres/store.go:597`, `runtime/dataplane/conversations/postgres/store.go:568`) |
| Data plane: engine | role `engine` (`runtime/dataplane/roles.go:15`) | Engine database and application database (`runtime/dataplane/engine_role.go:40-41`). Claims runs across accounts (`runtime/dataplane/engine/engine.go:130-139`). Capability policy is the rules of the account in the engine database (`runtime/dataplane/capabilityrules`); an account without rules may use every compiled-in capability. Optional delegated calls to the Control API (`runtime/dataplane/engine_role.go:53`, ADR 0029). Model providers and capability providers: not traced here |
| Data plane: dispatch worker | role `dispatch` (`runtime/dataplane/roles.go:18`) | Polls the dispatch outbox (`runtime/internal/persistence/postgres/store.go:236-245`), dials the Substrate control API (`runtime/dataplane/dispatch.go:32-38`) and the harness through the Substrate ingress over TLS (`runtime/dataplane/dispatch.go:53-57`) |
| Data plane: fleet credential intake | role `intake` (`runtime/dataplane/roles.go:20`) | Data database as `robotelos_secret_intake`; refuses a superuser or BYPASSRLS login (`runtime/dataplane/intake_role.go:152-154`). What it fetches from the control plane (`runtime/internal/domain/intakegrant`): not checked |
| Fleet agent and fleet secrets | `cmd/robotelos-fleet-agent/main.go:12` → `operator/app/fleetagent` | Pulls from the control plane through `fleetlink` with the enrollment credential (`operator/app/fleetagent/main.go:100`, `operator/app/fleetagent/main.go:113`). Writes releases into the data database through `releasestore` (`operator/app/fleetagent/main.go:66`, `operator/app/fleetagent/main.go:74`) as `robotelos_release_writer_login` (`deploy/helm/robotelos-data/templates/fleet-agent.yaml:17-20`). Writes revocations through `secretrevoke` after a role check (`operator/app/fleetagent/revoker.go:52`) as `robotelos_fleet_revoker` (`deploy/helm/robotelos-data/templates/fleet-agent.yaml:25-28`) |
| Operator | `cmd/robotelos-operator` → `operator/app/operator` | Kubernetes API, cache limited to one namespace (`operator/app/operator/main.go:65`). Its RBAC is described in [security-assessment.md](security-assessment.md); its calls were not traced (section 7) |
| Harness | `harness/cmd/harness` | Serves `Start` and `Inspect` on a plain `grpc.NewServer()` with no credentials or interceptor (`harness/cmd/harness/main.go:43`, `harness/cmd/harness/main.go:47-48`). Who can reach that port is left to the host (open question Q5) |
| Agent runtimes and execution hosts, Substrate adapter | `runtime/dataplane/internal/execution/hosts/substrate` | `substrate.Dial` (`runtime/dataplane/internal/execution/hosts/substrate/dial.go:58`) with CA, client credentials and token files (`runtime/dataplane/dispatch.go:32-38`). Isolation between actors is Substrate's and is an assumption |
| Voice | `cmd/voice-gateway` → `voice/app/gatewaycmd`; voice agent `voice/agent` | LiveKit with API key and secret, and the Robotelos gateway URL (`voice/app/gatewaycmd/run.go:60`); a bearer token unless `ROBOTELOS_VOICE_GATEWAY_INSECURE` is true (`1`, `t`, `T`, `TRUE`, `true` or `True`; parsed in `voice/envconfig`). The voice agent accepts a job only with a grant that names account, conversation and participant (`voice/agent/grant/grant.go:83-86`) |
| Protocol | `protocol/server` | Subscribing to a conversation requires membership of the caller (`protocol/server/session.go:768`). Token checks: [security-assessment.md](security-assessment.md) section 5 |
| apps/console (desktop console) | `apps/console` | Calls the voice gateway with a token from the environment (`apps/console/voice.go:39`, `apps/console/voice.go:107`) |
| MCP server | `cmd/robotelos-mcp-server` → `mcpserver` | Forwards to the Control API over gRPC with a scope interceptor (`mcpserver/main.go:70`). Not traced further (section 7) |
| Database roles | three migration chains and the login bindings | Section 2 |

## 2. Database roles

There are three migration chains: `db/migrations` (conversations, executions, engine), `db/control/migrations` (control
plane) and `db/data/migrations` (release store and fleet secrets), plus the development logins in `deploy/dev/web-role.sql`.

### 2.1 Login-to-role bindings

| Login | Group role | Where |
|---|---|---|
| `svc_gateway` | `robotelos_app` | `deploy/helm/robotelos-data/templates/gateway.yaml:27` |
| `svc_gateway_worker` (set `NOBYPASSRLS`) | `robotelos_worker` (no `BYPASSRLS` since migration `20261213121804`) | `deploy/helm/robotelos-data/templates/gateway.yaml:26`, `deploy/helm/robotelos-data/templates/gateway.yaml:28` |
| `svc_engine_role` | `robotelos_engine` | `deploy/helm/robotelos-data/templates/gateway.yaml:32-33` |
| `robotelos_release_writer_login` | `robotelos_release_writer` | `deploy/helm/robotelos-data/templates/fleet-agent.yaml:17-20` |
| `robotelos_fleet_revoker` | `robotelos_secret_revoker` | `deploy/helm/robotelos-data/templates/fleet-agent.yaml:25-28` |
| `robotelos_fleet_intake` | `robotelos_secret_intake` | `deploy/helm/robotelos-data/templates/fleet-agent.yaml:34-37` |
| `svc_web`, `svc_control`, `svc_fleet` | `robotelos_app`, `robotelos_control`, `robotelos_fleet` | `deploy/helm/robotelos-control/templates/roles.yaml:17-19` |
| `robotelos_web` (dev) | `robotelos_app` | `deploy/dev/web-role.sql:12` |
| `robotelos_gateway_worker` (dev) | `robotelos_worker` | `deploy/dev/web-role.sql:24` |
| `svc_gateway`, `svc_engine` (judged stack) | `robotelos_app`, `robotelos_worker` | `scripts/judged-stack.ps1:127-128` |

**Membership in a BYPASSRLS group.** `runtime/app/migratecmd/roles.go:164-165` states that a login role that joins another
role can `SET ROLE` to it, and the `roles` command therefore refuses a group with BYPASSRLS. The Helm chart and the dev and
judged-stack scripts do not go through that command: `svc_gateway_worker`, `robotelos_gateway_worker` and `svc_engine` are
members of `robotelos_worker`, which is created `BYPASSRLS` (`db/migrations/20261113120200_roles_and_rls.sql:25`). The
`USING (true)` worker policies (`db/migrations/20261113120800_worker_policies_and_turn_key.sql:18-35`) exist because
BYPASSRLS is not inherited through membership (same file, lines 3-11). After `SET ROLE robotelos_worker`, the login bypasses
row level security on every table `robotelos_worker` is granted; today the grants are the same four tables the policies
already open, so the reach is the same, but any table granted to `robotelos_worker` later is open across accounts without
a policy. The gateway's role check does not see this (`runtime/dataplane/gateway/datapool.go:56-67` reads `current_user`
only, and the worker pool is not checked at all, `runtime/dataplane/gateway/gateway.go:206-218`). Whether the PostgreSQL
version in use grants membership with the SET option by default is not checked (Q1).

**Update 2026-12-13 (issue #446).** Migration `db/migrations/20261213121804_worker_no_bypassrls.sql` removes BYPASSRLS from `robotelos_worker`. After `SET ROLE robotelos_worker` a login is bound by the `worker_*` policies, and `robotelos-migrate roles` accepts the group.

The judged stack makes `svc_engine` a member of `robotelos_worker`, not of `robotelos_engine` (`scripts/judged-stack.ps1:128`);
the comment at `db/migrations/20261113120200_roles_and_rls.sql:6` uses the same name. Whether that login is used by the
engine role or by the gateway worker there is not checked (Q2).

### 2.2 Cross-account duties per role

"Cross-account" means a policy `USING (true)` / `WITH CHECK (true)` or BYPASSRLS on a granted table. Marks are proposals.

| Role | Attribute | Cross-account grants and policies | Mark (proposal) and reason |
|---|---|---|---|
| `robotelos_worker` | NOBYPASSRLS since `db/migrations/20261213121804_worker_no_bypassrls.sql` (created BYPASSRLS by `db/migrations/20261113120200_roles_and_rls.sql:25`) | `SELECT, UPDATE` on `robotelos_agent_turns` (`db/migrations/20261113120300_agent_turns.sql:37`); `SELECT, UPDATE` on `robotelos_executions`, `SELECT, INSERT` on `robotelos_execution_events`, `SELECT, UPDATE` on `robotelos_dispatch_outbox` (`db/migrations/20261113120400_execution_rls.sql:16-18`); `USING (true)` on all four (`db/migrations/20261113120800_worker_policies_and_turn_key.sql:18-35`) | Claiming a queued turn or dispatch of any account: **intended** (a shared queue has to be claimed before the account is known). Reading and updating whole `robotelos_executions` rows and appending `robotelos_execution_events` of any account: **needs narrowing**, because after a claim the tenant is known (`tenant_id` is returned by the claim, `runtime/internal/persistence/postgres/store.go:241`) and the follow-up could run account-bound. BYPASSRLS itself: **removed** by migration `20261213121804` (issue #446) |
| `robotelos_engine` | NOBYPASSRLS | `engine_all USING (true)` on goals, goal events, facts, engine runs, engine operations (`db/migrations/20261113130000_goals_and_engine.sql:119-120`, `db/migrations/20261113130000_goals_and_engine.sql:132`); reminders (`db/migrations/20261117100000_reminders.sql:28`), waits (`db/migrations/20261118120000_engine_waits.sql:44`), commands (`db/migrations/20261118130000_engine_commands.sql:43`), plan revisions (`db/migrations/20261119120000_engine_replan.sql:29`); read of presence (`db/migrations/20261114120000_presence.sql:45`); read of compiled and serving releases (`db/data/migrations/20261118090000_release_store.sql:166`) and conversation releases (`db/data/migrations/20261118200000_conversation_releases.sql:50`) | Claiming runs and timers of any account: **intended** (one engine serves many accounts). Writing goals, facts and operations of any account after the run is claimed: **needs narrowing** (the account is on the run; the engine already binds the account for conversation writes, e.g. `runtime/dataplane/engine/answers.go:67`). Reading releases and presence of any account: **needs narrowing** (the run names its account). Secret versions and revocations are account-bound for this role (`db/data/migrations/20261204100000_fleet_secret_versions.sql:80-81`, `db/data/migrations/20261205100000_fleet_secret_revocations.sql:51-52`): no cross-account duty there |
| `robotelos_retention` | NOBYPASSRLS | `SELECT, DELETE` on the conversation tables and agent turns, column `UPDATE` on conversations (`db/migrations/20261113120900_retention_purge.sql:90-100`); `retention_all USING (true)` (`db/migrations/20261113120900_retention_purge.sql:125`) | **Intended**: expiry is a platform duty over every account (ADR 0004). Narrowing candidate only for `WITH CHECK (true)` on `INSERT` into tombstones, which is not needed across accounts |
| `robotelos_control` | NOBYPASSRLS | `control_all USING (true)` on the resource tables, fleets and outbox (`db/control/migrations/20261117100001_control_plane_resources.sql:869`), with SELECT on all and writes on outbox, promotions, deployments, fleets, grants (`db/control/migrations/20261117100001_control_plane_resources.sql:927-939`); also `db/control/migrations/20261118130001_fleet_observation.sql:55`, `db/control/migrations/20261118300000_fleet_events.sql:43`, `db/control/migrations/20261118370000_agents.sql:355`, `db/control/migrations/20261118380000_deployment_connections.sql:84`, read of MCP servers and bindings (`db/control/migrations/20261118380000_deployment_connections.sql:90-98`), secret version states (`db/control/migrations/20261207100000_secret_revocation_records.sql:179-187`), voice catalog (`db/control/migrations/20261123140000_voice_catalog.sql:30`); EXECUTE on the platform functions (2.3) | Outbox relay, rollout progress and fleet coordination across accounts: **intended**. SELECT on every tenant resource table (prompts, skills, agent versions, audit events) for the relay login: **needs narrowing**, because the relay needs the outbox and the rollout tables, and which of the other reads it uses was not traced (Q3) |
| `robotelos_app` | NOBYPASSRLS | None found in the three chains: every policy names `robotelos.account_id` (e.g. `db/control/migrations/20261117100001_control_plane_resources.sql:853`, `db/data/migrations/20261118090000_release_store.sql:168`). `robotelos_conversation_homes` has no row level security by design ([rls-multitenancy.md](rls-multitenancy.md)) | **Intended** (account-bound). Principal binding inside an account is by policy only where cited in section 3 |
| `robotelos_fleet` | NOBYPASSRLS (`db/control/migrations/20261117100001_control_plane_resources.sql:31`) | Reads its own grants (`db/control/migrations/20261117100001_control_plane_resources.sql:882-883`) and the granted accounts' desired state (`db/control/migrations/20261117100001_control_plane_resources.sql:891-892`); writes status bound to fleet and grant (`db/control/migrations/20261117100001_control_plane_resources.sql:897-901`) | **Intended**: cross-account only over the accounts granted to the fleet, bound by `robotelos.fleet_id`, which the coordinator sets per transaction (`runtime/controlplane/fleetsync/fleetsync.go:118`) |
| `robotelos_release_writer` | NOBYPASSRLS | `writer_all USING (true) WITH CHECK (true)` on compiled and serving releases (`db/data/migrations/20261118090000_release_store.sql:164`), `SELECT, INSERT` and `SELECT, INSERT, UPDATE` (`db/data/migrations/20261118090000_release_store.sql:174-175`). The writer binds no account; it writes the account the item names (`releasestore/releasestore.go:175`, `releasestore/releasestore.go:217`, `releasestore/releasestore.go:259`) | **Needs narrowing**: a fleet's data database can hold releases of every account the control plane grants that fleet, but the role accepts any account. The bound today is what the control plane sends (`db/control/migrations/20261117100001_control_plane_resources.sql:891-892`), not the data database |
| `robotelos_secret_intake` | NOBYPASSRLS | INSERT bound to `robotelos.account_id` (`db/data/migrations/20261204100000_fleet_secret_versions.sql:77-78`), read of revocations bound the same way (`db/data/migrations/20261205100000_fleet_secret_revocations.sql:54-55`) | No cross-account duty. Who sets the account (the intake from a grant) was not traced (Q4) |
| `robotelos_secret_revoker` | NOBYPASSRLS | INSERT bound to `robotelos.account_id` (`db/data/migrations/20261205100000_fleet_secret_revocations.sql:48-49`); the account comes from the control plane's message (`secretrevoke/secretrevoke.go:152`) | No cross-account duty in SQL. The account is whatever the revocation names; a fleet can revoke for any account it is told about (same bound as the release writer) |
| `robotelos_broker` (added 2026-12-30, robotelos/robotelos#946; no login and no process uses it yet; the code is `runtime/dataplane/personalconn`) | NOBYPASSRLS | `broker_read`: `SELECT` on who a run acts for (account, person, agent, environment, path, status) of the one run in `robotelos.run_id`, never the request or the plan (`db/migrations/20270122110000_run_path.sql`); `broker_principal` on `personal_connections` and `personal_credential_versions`, bound to `robotelos.account_id` and `robotelos.principal` (`db/data/migrations/20270121140000_personal_connections.sql`) | No cross-account duty. The account and the person come from the run. The engine role can still write a run for any person; the signed right of ADR 0060 decision 8 answers that and is not built |
| `robotelos_participation` (added 2026-12-16, robotelos/robotelos#533; no login; `robotelos-participation` uses it for the sweep, and nothing deploys that process yet; the code for it is `runtime/dataplane/participationstore`) | NOBYPASSRLS | `account_isolation` on the two participation tables, bound to `robotelos.account_id`; the store epoch is read only (`db/migrations/20261216200418_participation_store.sql`) | No cross-account duty |
| `robotelos_participation_sweeper` (added 2026-12-16, robotelos/robotelos#533; no login and no code uses it yet) | NOBYPASSRLS | `participation_sweep`: `SELECT` on a few columns of all calls and of all activations that are not ended, with `closing_at` since `db/migrations/20261224130000_participation_closing_since.sql` (`db/migrations/20261216200418_participation_store.sql`) | **Intended**: it has to find what a stopped process left behind in every account (approved by the owner on 2026-12-16). It writes nothing and cannot read principal, agent, audience or grant |
| `robotelos_participation_operator` (added with robotelos/robotelos#533; a login for each person; the code is `participationstore.Operator` and two commands of `robotelos-migrate`) | NOBYPASSRLS | Policies for the operator: `SELECT` on the activations that are not ended, `UPDATE` of `closing` to `written_off`, `INSERT` and `SELECT` on `robotelos_participation_write_offs` (`db/migrations/20261224120000_participation_write_offs.sql`) | **Intended**: a person writes off an activation whose media server is gone for good, in every account. The typed name is a claim and the login is the proof. It cannot read principal, agent, audience, grant or digest, and cannot update or delete a record |

**Discrepancy.** `db/migrations/20261113120200_roles_and_rls.sql:10-12` says the worker's grants are "limited to the queue
table", and [rls-multitenancy.md](rls-multitenancy.md) line 37 says the same; `db/migrations/20261113120400_execution_rls.sql:16-18`
grants three more tables. The grants are the fact; the two texts are out of date. This document does not correct them.

### 2.3 SECURITY DEFINER functions (control chain)

Sixteen definitions in eleven files. A definer function runs as the migration owner and bypasses the row level security of
the caller. "Account check" means a predicate inside the function, not the caller's Go code.

| Function | Definition | Account check inside the function | Callable by |
|---|---|---|---|
| `robotelos_create_default_environments(uuid)` | `db/control/migrations/20261117100001_control_plane_resources.sql:77`, redefined `db/control/migrations/20261118170000_promotion_policy.sql:23` | None: seeds any account id passed | REVOKE from PUBLIC; called by the account insert trigger |
| `robotelos_seed_environments_trigger()` | `db/control/migrations/20261117100001_control_plane_resources.sql:92` | Uses `NEW.id` of the inserted account | Trigger only |
| `robotelos_agent_pin_scope_guard()` | `db/control/migrations/20261118370000_agents.sql:100` | Joins agent and pinned rows on `account_id` at `db/control/migrations/20261118370000_agents.sql:111`; the check at `db/control/migrations/20261118370000_agents.sql:132` does not tie the pinned prompt to `NEW.account_id`; refuses another owner's personal prompt or skill (principal check) | Trigger only |
| `robotelos_hidden_personal_entry(uuid, text, jsonb)` | `db/control/migrations/20261119110000_audit_personal_scope.sql:13`, redefined `db/control/migrations/20261122100000_test_fixtures.sql:123` | `a.account_id = p_account` and owner `IS DISTINCT FROM robotelos_user_id()`; the policy that calls it also binds `account_id = robotelos_account_id()` (`db/control/migrations/20261119110000_audit_personal_scope.sql:33-35`) | Policy `audit_read`; no REVOKE or GRANT of it found anywhere in `db/control/migrations`: it answers one boolean for any account id passed (Q6) |
| `robotelos_create_default_channels(uuid)` | `db/control/migrations/20261123150000_workspace_channels.sql:59` | None: seeds any account id passed | REVOKE from PUBLIC; trigger |
| `robotelos_seed_channels_trigger()` | `db/control/migrations/20261123150000_workspace_channels.sql:75` | `NEW.id` | Trigger only |
| `robotelos_platform_account_counts()` | `db/control/migrations/20261124100000_platform_admin_counts.sql:11` | None (counts every account) | `robotelos_control` (`db/control/migrations/20261124100000_platform_admin_counts.sql:16`); admin check in Go only |
| `robotelos_platform_list_accounts(...)` | `db/control/migrations/20261124110000_platform_accounts.sql:11` | None (lists every account and owner email) | `robotelos_control` (`db/control/migrations/20261124110000_platform_accounts.sql:54`); admin check in Go only |
| `robotelos_platform_account(uuid)` | `db/control/migrations/20261124110000_platform_accounts.sql:32` | None | same |
| `robotelos_platform_account_members(uuid)` | `db/control/migrations/20261124110000_platform_accounts.sql:43` | None | same |
| `robotelos_platform_create_team_account(...)` | `db/control/migrations/20261124120000_platform_account_writes.sql:11` | None; `p_admin` is recorded, not verified as an administrator | `robotelos_control` (`db/control/migrations/20261124120000_platform_account_writes.sql:81`) |
| `robotelos_platform_invite(...)` | `db/control/migrations/20261124120000_platform_account_writes.sql:43` | Account exists and is not personal (`db/control/migrations/20261124120000_platform_account_writes.sql:52-58`); no administrator check | same |
| `robotelos_platform_update_member_role(...)` | `db/control/migrations/20261124130000_platform_member_role.sql:11` | Account exists, not personal, user is a member (`db/control/migrations/20261124130000_platform_member_role.sql:19-32`); no administrator check | `robotelos_control` (`db/control/migrations/20261124130000_platform_member_role.sql:46`) |
| `robotelos_platform_delete_account(...)` | `db/control/migrations/20261124140000_platform_account_delete.sql:15` | Not personal, slug typed, owns nothing (`db/control/migrations/20261124140000_platform_account_delete.sql:35-56`); no administrator check | `robotelos_control` (`db/control/migrations/20261124140000_platform_account_delete.sql:66`) |

Proposal: the seed functions and trigger functions are **intended**. The eight `robotelos_platform_*` functions are
cross-account by purpose and **need narrowing** in the sense of authorization question 13 in
[security-assessment.md](security-assessment.md) (S1, S9): any holder of the `svc_control` login can call them, and none
checks that `p_admin` is an administrator.

## 3. Principal scope of asynchronous, cache, replay, artifact, workspace and vector paths

Marks: **principal** (bound to the person or subject), **account** (bound to an account only), **unscoped** (no account
predicate on the path), **not checked**, **not found**.

| # | Path | Kind | Mark | Evidence |
|---|---|---|---|---|
| P1 | Claim of an agent turn | async | unscoped | `db/migrations/20261113120800_worker_policies_and_turn_key.sql:18-20`; `runtime/dataplane/conversations/postgres/store.go:951-963` |
| P2 | Work on a claimed turn (journal read and write) | async | account | Home account looked up (`runtime/dataplane/conversations/postgres/store.go:597`) and bound per transaction (`runtime/dataplane/conversations/postgres/store.go:568`). The turn records a subject (`db/migrations/20261119160000_turn_subject.sql:4-7`); where the owner restriction is enforced on it: not checked |
| P3 | Claim of a dispatch (outbox) | async | unscoped | `db/migrations/20261113120800_worker_policies_and_turn_key.sql:33-35`; `runtime/internal/persistence/postgres/store.go:236-245` |
| P4 | Claim of an engine run | async | unscoped | `db/migrations/20261113130000_goals_and_engine.sql:132`; `runtime/dataplane/engine/engine.go:130-139` |
| P5 | Commands on a run (abandon, approvals, changes, replan, suspend) | async | principal | `requireStarter` refuses anyone but the run's starter (`runtime/dataplane/engine/starter.go:27`); called from `runtime/dataplane/engine/abandon.go:104`, `runtime/dataplane/engine/approvals.go:185`, `runtime/dataplane/engine/changes.go:75`, `runtime/dataplane/engine/replan.go:120`, `runtime/dataplane/engine/suspend.go:122`. A run that has no starter is refused to every caller (`runtime/dataplane/engine/starter.go`, ADR 0050 decision 3) |
| P5b | Answering an obligation on a run | async | principal | `AnswerObligation` and `KeepPartial` check the responder through `Obligation.admits` (`runtime/dataplane/engine/obligation.go`), `SubmitAnswer` and `CancelWait` through `requireResponder` (`runtime/dataplane/engine/waits.go`): only the run's starter; a question of a run without a starter is answered by nobody (ADR 0050 decision 7) |
| P6 | Engine timers: reminders, waits, commands queue | async | unscoped | `db/migrations/20261117100000_reminders.sql:28`, `db/migrations/20261118120000_engine_waits.sql:44`, `db/migrations/20261118130000_engine_commands.sql:43` |
| P7 | Control outbox to fleets (desired state) | async | account | Fleet reads only granted accounts (`db/control/migrations/20261117100001_control_plane_resources.sql:891-892`); the relay itself is unscoped (`db/control/migrations/20261117100001_control_plane_resources.sql:869`) |
| P8 | Fleet event replay (`Watch(after)`) | event replay | unscoped (fleet-bound) | `fleet_self` binds the fleet, not an account (`db/control/migrations/20261118300000_fleet_events.sql:40-41`) |
| P9 | Conversation journal replay on subscribe | event replay | principal | Membership of the caller (`protocol/server/session.go:768`), plus account binding of the store (P2) |
| P10 | Live frames over NOTIFY and presence | event | not checked | Bus at `runtime/dataplane/gateway/gateway.go:93`; engine reads presence of every account (`db/migrations/20261114120000_presence.sql:45`) |
| P11 | Release artifact write (`compiled_releases`, `serving_releases`) | artifact | unscoped | `db/data/migrations/20261118090000_release_store.sql:164`; `releasestore/releasestore.go:217` |
| P12 | Release admission read | artifact | account | `db/data/migrations/20261118090000_release_store.sql:168`; `releasestore/releasestore.go:373` |
| P13 | Release read by the engine | artifact | unscoped | `db/data/migrations/20261118090000_release_store.sql:166`; `db/data/migrations/20261118200000_conversation_releases.sql:50` |
| P14 | Release restricted to one subject | artifact | principal | `runtime/dataplane/internal/configprovider/provider.go:77` |
| P15 | Pointer cache of admission | cache | account | Key includes the account (`runtime/dataplane/internal/configprovider/pointer.go:58`); where the account comes from: not checked |
| P16 | A2A agent card cache | cache | account | Key includes the account (`runtime/dataplane/internal/a2abinding/cache.go:60`) |
| P17 | Fleet snapshot file cache | cache | unscoped (fleet-bound) | One file for the fleet (`fleet/filecache.go:25`) |
| P18 | Voice grant replay store | cache | principal (grant), process-local | Grant names account, conversation, participant (`voice/agent/grant/grant.go:83-86`); store is one process's memory (`voice/agent/grant/grant.go:101-110`) |
| P19 | Fleet secret versions read by the engine | artifact | account | `db/data/migrations/20261204100000_fleet_secret_versions.sql:80-81` |
| P20 | Secret revocation write | async | account | `db/data/migrations/20261205100000_fleet_secret_revocations.sql:48-49`; account from the message (`secretrevoke/secretrevoke.go:152`) |
| P21 | Retention purge | async | unscoped (intended) | `db/migrations/20261113120900_retention_purge.sql:125`; `runtime/internal/retention/retention.go:133` |
| P22 | Audit trail read (diagnostic projection) | projection | principal for personal entries | `db/control/migrations/20261119110000_audit_personal_scope.sql:33-35` |
| P23 | Turn queue metrics | projection | unscoped (counts only) | `runtime/dataplane/conversations/postgres/observe.go:105` |
| P24 | Gateway inspect route | projection | not checked | `runtime/dataplane/gateway/gateway.go:133` |
| P25 | Agent memory | memory | not found | searched `memory`, `remember` in table names of the three chains; nothing beyond `robotelos_facts` (engine, unscoped role, P4) |
| P26 | Vector search | vector | not found | searched `pgvector`, `embedding`, `vector search`, `similarity`, `cosine` in `*.go` and `*.sql`; only an `embedding` model type exists (`db/control/migrations/20261117110000_ai_models.sql:17`) |
| P27 | Workspace (per-run file or sandbox workspace) | workspace | not found | searched `workspace` in Go; hits mean the account ("workspace channels", catalog texts), none is a run workspace. The harness has no workspace code |
| P28 | Harness and WebAssembly artifacts | artifact | not checked | `harness/wasmhost` not read |

Counts: principal 5 (P5, P9, P14, P18, P22); account 7 (P2, P7, P12, P15, P16, P19, P20); unscoped 10 (P1, P3, P4, P6, P8,
P11, P13, P17, P21, P23); not checked 4 (P5b, P10, P24, P28); not found 3 (P25,
P26, P27). 29 paths in total.

## 4. What follows for #409 and #410

- Every async claim (P1, P3, P4, P6) is unscoped by design; the scope comes back only after the claim. #410 should decide
  whether the follow-up work is principal-bound, since today only P5, P9, P14, P18 and P22 bind a principal (P5b, answers, is not checked).
- The release writer and the revoker accept any account (P11, P20); the bound is the control plane.
- `robotelos_worker` BYPASSRLS plus login membership (section 2.1) was the one place where a policy was not the limit; migration `20261213121804` removed the BYPASSRLS (issue #446).

## 5. Marks summary

Database duties marked "needs narrowing": worker execution reads (its BYPASSRLS is removed by migration `20261213121804`), engine writes after claim and engine reads
of releases and presence, control reads of all tenant tables, release writer, eight platform definer functions. Marked
"intended": queue and run claims, retention, fleet, seed functions. All are proposals.

## 6. Open questions

- **Q1.** Does the PostgreSQL version of each deployment grant role membership with the SET option, so that
  `svc_gateway_worker` can `SET ROLE robotelos_worker` and bypass row level security? (2.1) Answered 2026-12-13: no longer relevant, migration `20261213121804` removed the BYPASSRLS of the group.
- **Q2.** In the judged stack, `svc_engine` joins `robotelos_worker` (`scripts/judged-stack.ps1:128`): which process uses
  it, and is the name a leftover of the dispatch worker formerly called "engine" (`runtime/dataplane/roles.go:16-17`)?
- **Q3.** Which of its SELECT grants on tenant tables does the `robotelos_control` login use?
- **Q4.** Where does the intake take the account it binds, and can a grant for one account write into another?
- **Q5.** Who can reach the harness gRPC port without credentials (`harness/cmd/harness/main.go:47`) inside a Substrate
  actor or a local host? Substrate network isolation is an assumption.
- **Q6.** Is `robotelos_hidden_personal_entry` executable by PUBLIC (no REVOKE of it in `db/control/migrations`)?
- **Q7.** Is the turn subject (P2) checked for every agent that has an owner restriction, and on retries and recovery?
- **Q8.** NOTIFY payloads (P10): do they carry tenant data, and who may LISTEN on the channel?
- **Q9.** Answering an obligation on a run (P5b): answered by #410, `Obligation.admits` refuses a caller who is not a named responder, and the responders are the run's starter.

## 7. Not checked

- The operator's calls and RBAC beyond [security-assessment.md](security-assessment.md).
- The MCP server past its dial (`mcpserver/main.go:70`).
- The control plane's internal services, OIDC and signing paths (covered by [security-assessment.md](security-assessment.md)).
- The engine's model and capability provider calls, and the delegated Control API calls beyond configuration.
- `runtime/internal/domain/intakegrant`, `harness/wasmhost`, `voice/caller/recording.go`, `protocol/server/auth`.
- The inspect route (P24), the NOTIFY bus (P10), the A2A route.
- Any behaviour of Agent Substrate (actor isolation, ingress authentication).
- The pgTAP tests in `db/tests` and `db/control/tests`: whether they cover the cross-account policies listed here.
- Nothing was run: no migration, test, or query against a database.
