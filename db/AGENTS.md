# AGENTS.md (db)

Instructions for working in `db/`. Full details are in `db/README.md`.

## Migrations

- Never edit an applied migration (two dated exceptions, below). Add a new file: `robotelos-migrate new <engine|control|data> <name>` (timestamped, see `db/README.md`). The chains are `db/migrations` (engine), `db/control/migrations` (control plane) and `db/data/migrations` (data); put the file where its tables are.
- Write DDL that can run twice: `IF NOT EXISTS`, and `DROP POLICY IF EXISTS` before `CREATE POLICY`. The pgTAP runner applies every migration twice.
- Use `-- robotelos:online` only for `CREATE INDEX CONCURRENTLY`. Such a file runs outside a transaction and must be safe to rerun.
- Roles are cluster-wide. Create them only if missing, and never with a password. Put each `CREATE ROLE` in its own `BEGIN ... EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END;` block inside the `DO` block, because two chains migrating at once can both pass the existence check (`runtime/internal/migraterace` tests it).

## Baseline rewrite of 2026-12-02

- On 2026-12-02 the baseline was rewritten once, with the owner's approval, because the project is greenfield and holds no data to keep: every historical migration got its Robotelos names, and the three `*_robotelos_identity.sql` migrations (cluster-wide role renames that raced) were deleted. Existing development databases must be recreated. Applied migrations are immutable again from now on.
- A second dated exception, 2026-12-02, also with the owner's approval: comments in `db/control/migrations/20261117100001_control_plane_resources.sql` and `20261118150001_permissions.sql` were reworded once more before the first public release. Only comments changed, no statement. The checksum is the hash of the raw file, so a development database migrated since 2026-12-02 is refused by the checksum and must be recreated (delete the `robotelos-postgres` volume). Applied migrations are immutable from now on.

## Additive, forward-only migrations; do not delete data

- Owner's rule of 2026-11-22, as recorded in `docs/architecture/robotelos-agent/ROBOTELOS-AGENT-ADRS.md`: "Do not delete data or add destructive cleanup/migration behavior. Existing data remains in place; schema changes are additive and forward-only." This section is its home.
- **One limited exception**, authorized by the owner on 2026-11-26 and recorded in `docs/adr/0031-version-retention-and-purge.md` (TARGET, not built): a housekeeping purge of old versions of authored resources in the control database. It removes only the content of versions that are unused and whose last use is older than the configured interval, keeps a tombstone for each, works per account under row-level security, treats unknown usage as used, never reuses a version number, and comes as a new forward-only migration. It never deletes the current version or the two next-older existing versions (for an `Agent` these are published releases; previews are not protected, ADR 0031 point 5). Purging a version also deletes that holder's own dependency rows (the references it holds to prompt, skill and other dependency versions), and no other rows. It does not cover the early delete of credential versions (ADR 0032, MA-DECL-31). It permits no other deletion and no destructive migration.
- **A second limited exception**, authorized by the owner on 2026-12-04 and recorded in `docs/adr/0041-metering-and-billing-on-the-openmeter-data-model.md` and `docs/architecture/tenant-usage-and-billing-plan.md` (U0.12): the retention command deletes rows of `robotelos_usage_events` that are older than the usage retention (13 months by default) **and** already reported to the control plane (`reported_at IS NOT NULL`), and the control plane's sweep deletes rows of `usage_inbox` that were forwarded more than 35 days ago. A row that was not reported, or not forwarded, is never deleted. Only `robotelos_retention` (engine side) and `robotelos_control` (control side) hold `DELETE` on these two tables. It permits no other deletion.
- A separate, existing rule, not part of that exception: revision retention. `db/control/migrations/20261118280000_revision_retention.sql` lets `robotelos_control` delete from `agent_rollout_revisions`; per its comment the reconciler removes older finished revisions that no promotion names.
- Purging the engine tables with their conversation (task T1 of `docs/adr/0026-persistence-of-task-and-effect.md`) is an open owner decision. Do not build it. ADR 0004, which would require it, is Proposed.

## Tenancy

- Every new table with an `account_id` needs a row-level security policy. The pgTAP suite in `db/tests/` fails otherwise.
- Add a pgTAP test in `db/tests/` for each new table or policy.

## Verify

- `make test-integration` (build tag `integration`). It needs a running container engine, or `ROBOTELOS_TEST_DATABASE_URL`.
