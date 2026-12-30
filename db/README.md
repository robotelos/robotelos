# Database

PostgreSQL schema, migrations and database unit tests.

## Migrations (`migrations/`)

PostgreSQL has transactional DDL but **no migration system of its own**: it does not remember which scripts ran. (The one built-in versioning concept is for extensions, `CREATE EXTENSION ... VERSION` and `ALTER EXTENSION ... UPDATE`.) Supabase adds a convention on top: timestamped files, a CLI that applies them and a table that records them. We use the same idea with a small runner of our own, `runtime/internal/migrate`, run by `cmd/robotelos-migrate`:

- Files are named `YYYYMMDDHHMMSS_what_it_does.sql`, a UTC timestamp, as Supabase does (`20261113120000_durable_dispatch.sql`). The timestamp is the version; two files with one version, or a name that does not fit, are refused. Timestamps keep two branches that each add a migration from picking the same number.
- The runner records each applied version with a checksum in `robotelos_schema_migrations`. **Do not edit an applied migration**: a changed file fails with an error, so add a new one. (Two one-time exceptions were made before the first release; see the end of the baseline section below. Before the first release nothing was deployed, so the first four were renamed to timestamps; that was the last rename. A database that applied the old `NNNN_` names must be recreated, because the runner sees the new versions as unapplied.)
- Each migration runs in **one transaction together with its version row**. A file whose first line is `-- robotelos:online` runs outside a transaction, for `CREATE INDEX CONCURRENTLY`; it must be safe to run again.
- An advisory lock makes two migrators started at once take turns.
- `robotelos-migrate` carries all three chains (engine, control, data) in the binary, so it works from any directory: `up [engine|control|data] [--dry-run]`, `status`, `repair`, `new` and `roles` (the `NOBYPASSRLS` login roles, passwords from `ROBOTELOS_ROLE_PASSWORD_<LOGIN>` or a file, never the command line). Without a chain name it applies engine plus control, as before. The data chain shares version numbers with the control chain and has a database of its own. `ROBOTELOS_MIGRATIONS_DIR` still reads from disk (the Helm charts use it) and cannot be combined with a chain name. Run `robotelos-migrate help`.
- Write DDL so that it can run twice (`IF NOT EXISTS`, `DROP POLICY IF EXISTS` before `CREATE POLICY`): the pgTAP runner applies every migration twice to prove it.
- Roles are cluster-wide, so migrations create them only if they are missing and never with a password (see `20261113120200_roles_and_rls.sql`).

### Clean baseline of 2026-12-02

The migrations were rewritten once, in place, with the Robotelos names (`robotelos_*` roles, tables and functions, `robotelos.*` settings), and the three `*_robotelos_identity.sql` migrations that renamed roles at run time were deleted. The owner approved this on 2026-12-02 because the project is greenfield and holds no data to keep. The rename ran cluster-wide and raced when the gateway chain and the fleet agent chain migrated at the same time on one server. A fresh install now runs no rename.

**Recreate every existing development database, volume and kind cluster.** The applied migrations changed. An old database fails in one of two ways. If it still has an older journal table (migrated before 2026-12-01), the runner does not refuse it: it starts a new journal and builds the `robotelos_*` objects next to the old ones without an error. If it already has `robotelos_schema_migrations` (migrated on 2026-12-01 or 2026-12-02), the runner refuses it with a checksum error. Do not reuse either. Applied migrations are immutable again from now on.

A second, smaller exception was made on 2026-12-02: comments in two control-plane migrations (`20261117100001_control_plane_resources.sql` and `20261118150001_permissions.sql`) were reworded once more before the first public release. Only comments changed, not one statement, but the checksum is the hash of the raw file, so a development database migrated since 2026-12-02 is refused by the checksum and must be recreated (delete the `robotelos-postgres` volume). Applied migrations are immutable from now on.

Every `CREATE ROLE` sits in its own `BEGIN ... EXCEPTION WHEN duplicate_object OR unique_violation` block, because roles are cluster-wide and two chains create `robotelos_app` and `robotelos_engine`. `runtime/internal/suites/migraterace` runs both chains at once twenty times and forces the collision once (`make test-integration`).

Three chains, three sets of pgTAP tests (ADR 0013). A database holds the engine chain with the control chain (one installation with one database; the default of `robotelos-migrate up`), the engine chain with the data chain (the data database, see below), or one chain alone; the control chain and the data chain never share one. `ROBOTELOS_MIGRATIONS_DIR` names one directory or a path list instead of the embedded chains.

| Chain | Directory | Tests | Holds |
|---|---|---|---|
| Engine | `db/migrations/` | `db/tests/` | conversations, executions, goals, presence, the agent turn queue |
| Control plane | `db/control/migrations/` | `db/control/tests/` | identity and accounts, agents and versions, rollouts, promotions, fleets, outbox, audit, the control epoch |
| Data | `db/data/migrations/` | `db/tests/data/` | compiled releases, serving pointers, conversation pins, effective revisions |

A new migration goes in the chain whose tables it changes: `robotelos-migrate new control <name>`. The control chain creates `robotelos_app` and its schema grant itself, so it applies to a database that holds no engine tables; a pgTAP run applies it alone to prove that.

**Engine chain**

| File | Content |
|---|---|
| `20261113120000_durable_dispatch.sql` | Executions, execution events and the dispatch outbox |
| `20261113120100_conversations.sql` | Conversations, journal, membership, receipts, pending approvals, home-account index |
| `20261113120200_roles_and_rls.sql` | `robotelos_app` and `robotelos_worker`, grants, row level security |
| `20261113120300_agent_turns.sql` | The agent turn queue |
| `20261213121804_worker_no_bypassrls.sql` | Removes `BYPASSRLS` from `robotelos_worker` (issue #446); the worker reads across accounts through its `worker_*` policies. Alters only while the attribute is set, re-checks after a concurrent change from another database of the cluster, fails if the bypass remains |
| `20261214095158_engine_operation_usage.sql` | Adds the nullable `usage` column (json) to `robotelos_engine_operations` (issue #464): the tokens the provider reported for a model call, a JSON object only on `kind = 'model'`. No grant to `robotelos_app`; nothing writes it yet |
| `20261216200418_participation_store.sql` | The store for the assistant's participation in a call (issue #533, slice P1a): `robotelos_participation_store` (the store epoch, one row), `robotelos_participation_calls` (who owns the assistant's part) and `robotelos_participations` (one row per activation), a guard trigger on each of the last two, and the roles `robotelos_participation` (one account at a time) and `robotelos_participation_sweeper` (reads a few columns of all accounts). Nothing uses them yet. pgTAP: `tests/participation.test.sql` |
| `20261224130000_participation_closing_since.sql` | `robotelos_participations.closing_at` (issue #533, slice P3): since when an activation is `closing`, set once by a trigger of the database when the state becomes `closing` and kept by every later update; a given value is replaced; the sweeper and the operator read it, nobody writes it; no backfill, readers use `COALESCE(closing_at, created_at)`. pgTAP: `tests/participation.test.sql` |
| `20261217170000_usage_events.sql` | One row per model call, the outbox of tenant usage (ADR 0041): counts and identifiers only, `source_key` as the key, `robotelos_usage_reader` (the fleet agent: select, and update of `reported_at` only), insert-only platform roles, delete by `robotelos_retention` only; pgTAP: `db/tests/usage-events.test.sql` |
| `20270122110000_run_path.sql` | `robotelos_engine_runs.owner_via` (issue #946, ADR 0060): the path by which the person of a run came in, `NULL` when it was not recorded; the role `robotelos_broker`, which reads who the one run set on its transaction acts for and never what was asked; pgTAP: `db/tests/run-path.test.sql` |
| `20270122120000_goal_publication.sql` | `robotelos_goal_marks` and `robotelos_goal_handles` and the triggers that mark an owner's goals for publication (issue #594, ADR 0064); pgTAP: `db/tests/goal-publication.test.sql` |
| `20270122130000_goal_rollover.sql` | the link from a segment to the one that follows marks the goals of its people, so they are told there too (issue #594, ADR 0064) |

**Control plane chain**

| `20261117100001_control_plane_resources.sql` | Control plane resources: environments, dependencies, agents with drafts and immutable versions, releases, active versions, deployments, promotions, fleets, runtime pools, outbox, audit |
| `20261115104500_web_identity_accounts.sql` | OIDC identity records, personal accounts, memberships, and PostgreSQL-backed browser sessions |
| `20261115110000_account_invitations.sql` | earlier version-shaped role permissions and hashed, email-bound Project invitations with RLS |
| `20261116105839_user_active_account.sql` | Persisted user workspace preference, restricted to a real account membership |
| `20261118320000_models.sql` | Models for the web UI, the CLI and MCP: the UI's data model added to `ai_models` and `ai_model_versions`, `models.manage` and `models.read`, one row level security policy per command in place of the catch-all `account_isolation`, the current version and the lock number kept by a trigger, a version deleted only with its model and never while pinned (pgTAP `db/control/tests/ai-models.test.sql`) |
| `20261118330000_credential_links.sql` | One-time links to the credential intake: a hash of a token, an account, a secret reference, an expiry and a single use, with policies that let the holder of the token see and spend only its row (pgTAP `db/control/tests/credential-links.test.sql`) |
| `20261118340000_prompts.sql` | Prompts for the web UI, the CLI and MCP: the UI's data model added to `prompts` and `prompt_versions` (type, scope and owner, the output contract), `prompts.manage` and `prompts.read`, a name unique per scope, one row level security policy per command in place of the catch-all `account_isolation` with a personal prompt and its versions visible to its owner only, the current version and the lock number kept by a trigger, a version deleted only with its prompt and never while pinned (pgTAP `db/control/tests/prompts.test.sql`) |
| `20261118350000_skills.sql` | Skills for the web UI, the CLI and MCP: the UI's data model added to `skills` and `skill_versions` (scope and owner, modality, channels, examples and features; the instructions stay the `content` column), `skills.manage` and `skills.read`, a name unique per scope, one row level security policy per command in place of the catch-all `account_isolation` with a personal skill and its versions visible to its owner only, the current version and the lock number kept by a trigger, a version deleted only with its skill and never while pinned (pgTAP `db/control/tests/skills.test.sql`) |
| `20261118360000_mcp_servers.sql` | MCP servers for the web UI, the CLI and MCP: a server version is the contract and the catalog of its tools (`mcp_servers`, `mcp_server_versions`, `mcp_server_version_tools`), a binding per server and environment holds the address and the reference of the credential in immutable versions (`mcp_server_bindings`, `mcp_server_binding_versions`), the tools altered, health checks per binding, test calls stored before they run, `skill_version_tools`, `mcp.manage` and `mcp.read` in the database. Pinned by `control/tests/mcp-servers.test.sql`. |
| `20261118370000_agents.sql` | Agents for the web UI, the CLI and MCP: `scope` and `owner_user_id` on `agents` (a personal agent is its owner's, in row level security), the pins on MCP servers (`agent_version_servers`: one server version per server; `agent_version_tools`: the tools used, by their place in the catalog of the pinned version), one policy per command on the agent tables with `agents.delete` new for owners and maintainers, a team agent pins team prompts and skills only (trigger), the delete exception for a published version and its release. pgTAP: `db/control/tests/agents.test.sql` |
| `20261122100000_test_fixtures.sql` | Test Personas and Mock Users for the UI, CLI and MCP: scoped resources with account membership checks, personal-owner isolation, version locks, explicit RLS policies, and `personas.read/manage` plus `tests.read/manage`; pgTAP: `db/control/tests/test-fixtures.test.sql` |
| `20261123140000_voice_catalog.sql` | Platform-global provider voice catalog for the admin UI and agent voice picker, separate admin/workspace RLS reads, soft withdrawal and selectable indexes; pgTAP: `db/control/tests/voice-catalog.test.sql` |
| `20261123150000_workspace_channels.sql` | Workspace channels for the UI, CLI and MCP: the per-account catalog of channel keys (app, web, phone, ivr, ...) with row level security, version locks, `channels.read` and `channels.manage` (owners and maintainers), and the four defaults seeded by a trigger on new accounts and backfilled; pgTAP: `db/control/tests/channels.test.sql` |
| `20261124100000_platform_admin_counts.sql` | `robotelos_platform_account_counts()`: the number of personal and team accounts for the platform administration home, a definer function that only the control login may run; pgTAP: `db/control/tests/platform-admin.test.sql` |
| `20261124110000_platform_accounts.sql` | Definer functions for the platform accounts page: `robotelos_platform_list_accounts` (search, type filter, page), `robotelos_platform_account` and `robotelos_platform_account_members`, runnable by the control login only; pgTAP: `db/control/tests/platform-accounts.test.sql` |
| `20261124120000_platform_account_writes.sql` | `robotelos_platform_create_team_account` and `robotelos_platform_invite`: what a platform administrator may do to an account they are not a member of, definer functions runnable by the control login only, each audited with the administrator as the actor; pgTAP: `db/control/tests/platform-account-writes.test.sql` |
| `20261124130000_platform_member_role.sql` | `robotelos_platform_update_member_role`: a platform administrator changes the role of a member of a team account; the primary owner keeps the owner role; audited with both roles; pgTAP: `db/control/tests/platform-member-role.test.sql` |
| `20261124140000_platform_account_delete.sql` | `robotelos_platform_delete_account`: a platform administrator deletes a team account that owns nothing (typed slug; personal accounts refused; an account that owns resources is refused with what it owns); the deletion is kept in the platform audit trail (account_id NULL); pgTAP: `db/control/tests/platform-account-delete.test.sql` |
| `20261126100000_persona_schema_extension.sql` | Personas get `traits` and a `speech` JSON object; `tone`, `knowledge_level` and `emotional_state` may be empty (unspecified) and default to it; `German` joins `English`; pgTAP: `db/control/tests/test-fixtures.test.sql` |
| `20261203090000_model_provider_ollama.sql` | Provider `ollama` and auth strategy `none` for models: the four provider and auth strategy checks of `ai_model_versions` are replaced, and a pairing check allows `none` only with `ollama` (and the reverse) and only with no secret reference; pgTAP: `db/control/tests/ai-models.test.sql` |
| `20261211090508_prompt_skill_account_names.sql` | Prompt and skill names unique per account, team and personal alike (issue #227): `prompts_account_name_idx` and `skills_account_name_idx` replace the per-scope partial indexes; the migration first lists every duplicate (kind, account, name, id, scope, owner) and stops without changing a row; it drops the per-scope indexes on every run; pgTAP `db/control/tests/prompts.test.sql` and `skills.test.sql` |
| `20261211161035_mcp_mock.sql` | The MCP mock's data (issue #296): `mcp_mock_fixtures` (first match by position, then id), `mcp_mock_events` (one per flipped tool, the fired state kept) and `mcp_mock_lost_answers` (keyed by account and idempotency key, the stored answer immutable); the NOLOGIN group `robotelos_mcpmock` reads fixtures and events, updates only an event's `calls` and `fired_at`, claims a lost answer with `INSERT ... ON CONFLICT DO NOTHING` and updates only its `dropped_at`, never deletes; `robotelos_app` reads with `tests.read`, manages fixtures and events and deletes lost answers with `tests.manage`; account scope by `robotelos.account_id`; jsonb treats 1, 1.0 and 1e0 as equal, unlike the in-memory fixtures; an account with rows here is refused by platform account deletion (shown as a superuser in the test; see the migration comment); pgTAP `db/control/tests/mcp-mock.test.sql` |
| `20261213130000_names_not_uuid.sql` | No name shaped like a UUID (issue #230): validated CHECKs `agents_name_not_uuid`, `prompts_name_not_uuid`, `skills_name_not_uuid`, `ai_models_name_not_uuid`, `mcp_servers_name_not_uuid`, `fleets_name_not_uuid` and `accounts_slug_not_uuid` (a NULL slug of a personal account passes); the migration first lists every UUID-shaped name (kind, account, name, id) and stops without changing a row; pgTAP: `db/control/tests/names-not-uuid.test.sql` |
| `20261213165949_rollout_connections_revision.sql` | A changed binding reaches an environment through the rollout (issue #448, dev and staging): `agent_rollouts.connections_revision` (bigint, default 0) moves on when an apply names a binding version that differs from what the generation pins for the same release; the guard `robotelos_agent_rollouts_guard` counts it, so the generation moves on; revision kind `rebind` added to `agent_rollout_revisions_kind_valid`; no new grant; pgTAP `db/control/tests/deployment-connections.test.sql` |
| `20261214095355_pool_names_not_uuid.sql` | No runtime pool name shaped like a UUID (issue #478, the rule of #230): validated CHECK `runtime_pool_intents_name_not_uuid`; the migration first lists every UUID-shaped pool name (fleet, pool name, id, state, DELETING rows included) and stops without changing a row; such a pool is renamed by SQL as the table owner, since `pool delete` does not remove the row; pgTAP: `db/control/tests/names-not-uuid.test.sql` |
| `20261217063816_persona_account_names.sql` | Persona names unique per account, team and personal alike, and no persona name shaped like a UUID (issue #675, the rules of #227 and #230): `personas_account_name_idx` replaces `personas_team_name_idx` and `personas_personal_name_idx`, validated CHECK `personas_name_not_uuid`; the migration first lists every duplicate (kind, account, name, id, scope, owner) and every UUID-shaped persona name and stops without changing a row; it drops the per-scope indexes on every run. Only the owner can change or rename a personal persona (row level security unchanged). pgTAP: `db/control/tests/test-fixtures.test.sql` and `names-not-uuid.test.sql` |
| `20261217170100_usage_inbox.sql` | The usage rows a fleet reports, kept until the usage role has forwarded them to the meter and for 35 days after (`usage_inbox`, the source key is the key); the batch number per fleet and agent run, for gap visibility only (`usage_report_state`); a fleet inserts only rows of an account it was granted; pgTAP: `db/control/tests/usage-inbox.test.sql` |
| `20261217170200_usage_accounts.sql` | `usage.read` for owners and maintainers; `usage_customers` (the customer of an account in the meter and how far its set-up is) and `usage_allowances` (credits per month, a version, a suspension), both the control role's only; a definer function that lists the accounts without a customer; pgTAP: `db/control/tests/usage-accounts.test.sql` |
| `20261217170300_usage_inbox_quarantine.sql` | `usage_inbox.rejections` and its index: a row that the meter or the rating refuses ten times is quarantined and no longer forwarded. |
| `20261217170400_usage_multipliers.sql` | `usage_multipliers`: the credits per token of each provider and model (default one per thousand), read by the usage role on every pass. |
| `20261217170500_billing_permissions.sql` | `billing.read` (owners, maintainers) and `billing.manage` (owners): the plan page and plan changes (ADR 0041, S3); the control role may delete an allowance row; pgTAP: `db/control/tests/billing-permissions.test.sql` |

### Commands

The `robotelos` CLI (`cmd/robotelos`) runs them. Build it with `go build -o robotelos ./cmd/robotelos` or run it with `go run ./cmd/robotelos`.

```bash
robotelos-migrate new engine create_employees  # empty file: <chain>/<UTC timestamp>_create_employees.sql
robotelos-migrate status                 # each file: applied, pending or changed; recorded versions without a file
robotelos-migrate up                     # apply what is pending; refuses if an applied file changed
robotelos-migrate up --dry-run           # run the pending files in a transaction that is rolled back; nothing changes
robotelos-migrate repair --status applied --yes 20261113120000   # record a migration that was done by hand; no SQL runs
```

`up` and `status` read `ROBOTELOS_DATABASE_URL` from the environment, never from a flag, so the password stays out of the shell history. `ROBOTELOS_MIGRATIONS_DIR` reads the chains from disk instead of the embedded copy. The `robotelos` CLI no longer has a migration command: `robotelos-migrate` is the tool, and `robotelos dev up` runs it.

## Why migrations only, and no `schemas/` directory

Supabase offers both: `supabase/migrations/` (what runs) and, since its declarative schemas, `supabase/schemas/` (what you edit). The two are not alternatives. Migrations stay the versioned, executable record; the schema files are the source you edit, and the CLI **generates** a migration by diffing them against the migration history with a diff engine (`pg-delta`, earlier `migra`). Supabase's own repository uses migrations only: 49 files in `supabase/migrations/` and no `supabase/schemas/`. Checked against its sources on 2026-11-18 (`apps/docs/content/guides/local-development/declarative-database-schemas.mdx`, `diff-engines.mdx`, `examples/prompts/declarative-database-schema.md`).

We use migrations only because the second half of that arrangement, the diff engine, does not fit what these migrations contain:

- **A diff expresses a difference, not an intention.** Supabase documents what a schema diff cannot carry: data statements (`INSERT`, `UPDATE`, `DELETE` in a schema file are an error), object kinds the engine does not track, objects owned by extensions, default privileges it adds that you did not write, and engine-specific limits. It says to review every generated migration. Here, 10 of the 39 migrations hold data statements (the role-permission rows, the fixed environments), 13 use `DO` blocks and 11 use `EXECUTE format` (create a role only if it is missing, grant on the current schema, loop over a list of tables), which a declared state cannot say.
- **Our rule is that a migration can run twice.** The pgTAP runner applies every migration twice to prove it, and the re-run tests of the rename and the epoch depend on it. A generated migration is a one-time difference and is not written to be re-run.
- **Two steps would replace one.** Declarative schemas add a tool (a diff engine that loads each state into a real PostgreSQL instance), a second source of truth that must be kept in step with the history (Supabase warns that a change made outside the files is silently dropped), and a baseline step before the first use. The runner here is 400 lines, and a reviewer reads the SQL that will run.
- **Row level security and role setup are the part we review most**, and a diff is weakest exactly there: grants appear that nobody wrote, and a policy changed by `ALTER` reads differently from the policy as declared.

What a `schemas/` directory is good at is reading the current state of a table without replaying thirty files. The TypeScript predecessor used it, and an earlier review recorded 606 migrations there as the cost of the other way. If reading the current state becomes the pain here, the cheaper answer is a **generated, read-only snapshot** (`pg_dump --schema-only` of a database built from the three chains, committed or attached in CI and checked for drift), not a second source of truth. That is not built.

## The data database chain (`data/migrations/`)

ADR 0013 separates the control database from the data database. The data database has a migration chain of its own, here
`data/migrations/`, with its own pgTAP tests in `tests/data/`. It starts with the **release store**: `compiled_releases` (append
only, the exact text a digest covers, which the database re-hashes on insert) and `serving_releases` (the pointer per agent and
environment, moving forward only). It creates no control plane table and no foreign key to one. Roles: `robotelos_release_writer` (the
fleet agent's activation adapter: fleets pull their releases, ADR 0013) adds releases and moves pointers; `robotelos_app` (admission, one account
at a time) and `robotelos_engine` (the engine, across accounts) read.

`20261215090000_effective_revisions.sql` adds the effective revision of ADR 0049 (schema only; no binary writes it yet):
`effective_revisions` (the canonical revision document as text, immutable, re-hashed on insert and bound to the account it
names; the engine and admission read their account's rows only), the nullable columns `effective_revision`,
`candidate_effective_revision`, `revision_generation` and `revision_epoch` on `serving_releases` (a revision is usable only
while `revision_generation = generation` and `revision_epoch = control_epoch`; the forward-only trigger allows one fill of
them at the generation a pointer holds; the trigger `serving_releases_revision_guard` lets a write set the stamp only to the
position the pointer holds after it, with stored documents of its own releases, agent and environment, and a new epoch
clears a stamp left unchanged), `effective_revision` on `conversation_releases`, and `effective_revision_marks`
(insert only, the first usable revision per agent and environment, set by a trigger on `serving_releases`; only the writer
has a right on it). Apply it before the binaries that use it. pgTAP: `tests/data/effective-revisions.test.sql`.

`20270121140000_personal_connections.sql` adds the personal connections of ADR 0060 (issue #946; no binary uses them yet):
`personal_connections` (one person's access to one kind of service, at most one active per person, environment and kind) and
`personal_credential_versions` (its credential, insert only, envelope format 2, which binds person and connection). Only
`robotelos_broker` reaches them, bound to one account and one person. pgTAP: `tests/data/personal-connections.test.sql`.

**One data database, two chains (robotelos/robotelos#677, 2026-12-17).** The conversation and engine tables stay in the
engine chain; the data database (`robotelos_data` in the charts) applies the engine chain and this one, in one ledger. The
gateway, the engine and the fleet agent share it. Apply them by name, in either order: `robotelos-migrate up engine` and
`robotelos-migrate up data` (or `ROBOTELOS_MIGRATIONS_DIR=/migrations/app:/migrations/data`, as the gateway's init
container does; the fleet agent's applies `/migrations/data` alone and leaves the engine rows alone). The engine chain shares
no version with the data chain or the control chain.

**The control chain and the data chain never share a database.** They share five versions (`20261118190000`,
`20261118200000`, `20261118210000`, `20261118220000`, `20261118230000`), and the ledger is keyed by version. With the
embedded chains, `up`, `status` and `repair` refuse any selection that would bring both into one ledger, before they change
anything, and the refusal names these versions. A ledger row belongs to the chain whose file has its version **and** its
checksum, so a data row is never taken for a control row. `up` without a chain (engine and control) is refused on a data
database; `up data` is refused on an engine and control database. With `ROBOTELOS_MIGRATIONS_DIR` only the checksum
protects the ledger: a shared version with another file's checksum is refused as a changed file.

The gateway's check asks whether its versions are **recorded**, not whether the newest recorded version is high enough: the
newest engine migration on its database (`RequiredSchemaVersion`) and, on its data pool, the newest data migration
(`RequiredDataSchemaVersion`); tests pin both to the newest file of their chain. The data pool reads the ledger with the
`SELECT` that the engine chain grants to `robotelos_app`; the data chain grants none, so a database with the data chain alone
is refused at start, by name, and no right was added for it. Each role holds on each table of the shared database exactly
what it holds where that table's chain is alone (`runtime/app/migratecmd/union_rights_integration_test.go`). The Test SDK
creates the shared database with `platformtest.NewSharedDataDB` and a data-only one with `platformtest.NewDataDB`.

## Roles and tenants

- `robotelos_app` is neither the table owner nor allowed to bypass row level security. It sets `robotelos.account_id` for each transaction (`set_config(..., true)`), and the policies filter every conversation table on it. The journal and the receipts are append-only for this role.
- `robotelos_worker` claims queued work across accounts and can reach nothing but the queue. It has no `BYPASSRLS` (migration `20261213121804`): its own policies (`worker_select`, `worker_update`, `worker_insert`) open the turn queue, the executions, their events and the dispatch outbox across accounts.
- `robotelos_participation`, `robotelos_participation_sweeper` and `robotelos_participation_operator` are for the assistant's participation in a call (migrations `20261216200418`, `20261224120000` and `20261224130000`, issue #533). Only `robotelos-participation` uses the first two, for the sweep, the search for leftovers and their metrics, and nothing deploys it yet: no image, no chart. No process lets an assistant in. All three have no login, no `BYPASSRLS` and no right on any other table except the version table of the migrations. `robotelos_participation` works for one account at a time, as `robotelos_app` does: it reads and inserts, updates only the columns that may change, and deletes nothing. A policy keeps it from writing `written_off`. `robotelos_participation_sweeper` reads a few columns of all accounts (among them `closing_at`, since when an activation is closing, which a trigger sets and nobody writes) and writes nothing. `robotelos_participation_operator` is for a person who writes off an activation whose media server is gone for good: it sees all accounts but only activations that are not `ended`, never the principal, agent, audience or grant, and it inserts into `robotelos_participation_write_offs`, whose trigger writes the activation off. Nobody can update or delete a record. The login of the session is kept in the record as the proof, so each person gets a login of their own: `robotelos-migrate roles --role jane_op=robotelos_participation_operator`. Each role gets a login of its own, and no login is a member of two of them. The rules of the tables and their limits are in `docs/architecture/design-durable-participation.md`, section 3.
- A deployment creates login roles as members: `CREATE ROLE svc_gateway LOGIN PASSWORD '...' IN ROLE robotelos_app;` and `CREATE ROLE svc_engine LOGIN PASSWORD '...' IN ROLE robotelos_worker;`. Migrations run as an owner role that applications never use.
- The design and its limits are in `docs/architecture/rls-multitenancy.md`.

## Database unit tests (`tests/`)

pgTAP tests, `NAME.test.sql`, each `BEGIN; SELECT plan(n); ... SELECT * FROM finish(); ROLLBACK;`. They test what lives in the database: keys, uniqueness, types, indexes, storage options, roles, grants and the row level security policies (isolation as the application role sees it, fail-closed behaviour, append-only history). `Dockerfile.pgtap` builds the image; see `features/local-development.md` for running them.

## Retention classes and journal partitions

The conversation journal (`robotelos_conversation_events`) is partitioned by retention class, then by the month the
conversation was created (migration `20261113120700`, ADR 0003 and ADR 0004). A conversation's class and month never
change; every journal row and query carries them.

- **Monthly partitions must be created ahead of time.** Run `SELECT robotelos_ensure_event_partitions('<class>', date_trunc('month', now())::date, 13)`
  for each class from a maintenance job at least once a month (as the migration role; the function is not granted to the
  application roles). The migration itself creates partitions from the oldest conversation to 12 months ahead.
- **The `*_default` partitions must stay empty.** A row there means a month had no partition; a month partition cannot be
  added while the default holds rows for that month. Alert on `SELECT count(*) FROM robotelos_conversation_events_<class>_default`.
- **A new class** is a row in `robotelos_retention_classes` followed by `robotelos_ensure_event_partitions` for it. An account's class
  is a row in `robotelos_account_retention`; without one, the store's default class applies (`content-1y`).
- **Not implemented yet:** enforcing `segment_ends_at` (rolling a conversation over to a new segment), the expiry and purge jobs,
  the `thread_id` linking, and key destruction (ADR 0004). Command receipts are not partitioned; they need their own short TTL.

## Expiry and purge

`runtime/cmd/retention` (package `runtime/internal/retention`) runs as a login role that is a member of `robotelos_retention`,
the only role that may delete journal rows. Each pass: (1) closes conversations idle for `idle_days` of their class
(`closed_at`, `retention_until = now() + content_days`); (2) deletes conversations past `retention_until` without
`legal_hold`, one transaction each, leaving a row in `robotelos_purged_conversations` (a purged id is never reused);
(3) deletes command receipts older than the idempotency window (default 30 days); (4) deletes finished agent turns
older than the turn TTL (default 31 days, never below the receipt window, because the turn's unique key is what stops a
retried command from queueing a second reply). A new event clears `closed_at` and `retention_until`. Several copies may run.

Not yet: key destruction (the journal is not encrypted, so backups keep purged data until they age out), partition drops,
erasure of one data subject. Segment rollover exists: a message to a conversation past `segment_ends_at` is answered `conversation_ended` with the successor, which the server creates with the same members (`protocol/server/segments.go`).
