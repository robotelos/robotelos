# AGENTS.md (db)

Instructions for working in `db/`. Full details are in `db/README.md`.

## Migrations

- Never edit an applied migration (two dated exceptions, below). Add a new file: `robotelos-migrate new <engine|control|data> <name>` (timestamped, see `db/README.md`). The chains are `db/migrations` (engine), `db/control/migrations` (control plane) and `db/data/migrations` (data); put the file where its tables are.
- The data database holds the engine chain and the data chain in one ledger; the control chain and the data chain share version numbers and never share a database (`db/README.md`, "One data database, two chains"). `robotelos-migrate` refuses a command that would mix them.
- Write DDL that can run twice: `IF NOT EXISTS`, and `DROP POLICY IF EXISTS` before `CREATE POLICY`. The pgTAP runner applies every migration twice.
- Use `-- robotelos:online` only for `CREATE INDEX CONCURRENTLY`. Such a file runs outside a transaction and must be safe to rerun.
- Roles are cluster-wide. Create them only if missing, and never with a password. Put each `CREATE ROLE` in its own `BEGIN ... EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END;` block inside the `DO` block, because two chains migrating at once can both pass the existence check (`runtime/internal/migraterace` tests it).

## Baseline rewrite of 2026-12-02

- On 2026-12-02 the baseline was rewritten once, with the owner's approval, because the project is greenfield and holds no data to keep: every historical migration got its Robotelos names, and the three `*_robotelos_identity.sql` migrations (cluster-wide role renames that raced) were deleted. Existing development databases must be recreated. Applied migrations are immutable again from now on.
- A second dated exception, 2026-12-02, also with the owner's approval: comments in `db/control/migrations/20261117100001_control_plane_resources.sql` and `20261118150001_permissions.sql` were reworded once more before the first public release. Only comments changed, no statement. The checksum is the hash of the raw file, so a development database migrated since 2026-12-02 is refused by the checksum and must be recreated (delete the `robotelos-postgres` volume). Applied migrations are immutable from now on.

## Additive, forward-only migrations; do not delete data

- Owner's rule of 2026-11-22, as recorded in `docs/architecture/robotelos-agent/ROBOTELOS-AGENT-ADRS.md`: "Do not delete data or add destructive cleanup/migration behavior. Existing data remains in place; schema changes are additive and forward-only." This section is its home.
- **One limited exception**, authorized by the owner on 2026-11-26 and recorded in `docs/adr/0031-version-retention-and-purge.md` (TARGET, not built): a housekeeping purge of old versions of authored resources in the control database. It removes only the content of versions that are unused and whose last use is older than the configured interval, keeps a tombstone for each, works per account under row-level security, treats unknown usage as used, never reuses a version number, and comes as a new forward-only migration. It never deletes the current version or the two next-older existing versions (for an `Agent` these are published releases; previews are not protected, ADR 0031 point 5). Purging a version also deletes that holder's own dependency rows (the references it holds to prompt, skill and other dependency versions), and no other rows. It does not cover the early delete of credential versions (ADR 0032, MA-DECL-31). It permits no other deletion and no destructive migration.
- A separate, existing rule, not part of that exception: revision retention. `db/control/migrations/20261118280000_revision_retention.sql` lets `robotelos_control` delete from `agent_rollout_revisions`; per its comment the reconciler removes older finished revisions that no promotion names.
- **A second limited exception**, authorized by the owner on 2026-12-15 (issue #63; TARGET, not built), recorded in `docs/architecture/design-delete-rollout.md` and `docs/adr/0018-agent-rollouts-and-promotions-as-desired-state-resources.md`: deleting a rollout that is `REVOKED`. It deletes the row of `agent_rollouts` and all rows of that rollout in `agent_rollout_revisions` (also those a promotion names), `agent_rollout_observations` and `agent_rollout_connections`, and nothing else. It is refused for a rollout that is not revoked. An audit record and an outbox event are the trace. It needs a new forward-only migration that grants `DELETE` on those four tables to `robotelos_app`, adds a `FOR DELETE` policy on `agent_rollout_connections` (its policies are per command), and a pgTAP test. Do not build it before the live kind check in section 3 of that design.
- Insert-only secret tables (slices 3a and 3b of `docs/architecture/design-secrets.md`). `fleet_secret_revocations` (data chain, `20261205100000`) is a grow-only set: the role `robotelos_secret_revoker` has INSERT only, the engine and intake roles SELECT the rows of their account, and nobody updates or deletes. In the control chain (`20261207100000`), `secret_versions` and `secret_revocations` are insert-only for every role, and `secret_version_states` is never deleted (its state only moves forward). Rows go only with their account or fleet by `ON DELETE CASCADE`. This is not an exception to the rule above: slice 3b adds no DELETE.
- Purging the engine tables with their conversation (task T1 of `docs/adr/0026-persistence-of-task-and-effect.md`) is an open owner decision. Do not build it. ADR 0004, which would require it, is Proposed.

## Tenancy

- Every new table with an `account_id` needs a row-level security policy. The pgTAP suite in `db/tests/` fails otherwise.
- Add a pgTAP test in `db/tests/` for each new table or policy.

## Verify

- `make test-integration` (build tag `integration`). It needs a running container engine, or `ROBOTELOS_TEST_DATABASE_URL`.

## Epochs and restores

- Revisions and generations are compared only within an epoch (`control_epoch` in the control chain, `pointer_epoch` in the data chain). After the control database is restored to an earlier point, rotate the epoch so that fleets take the restored snapshot: run `robotelos-control-plane rotate-epoch --yes` with `ROBOTELOS_CONTROL_DATABASE_URL` set to the `robotelos_control` login. It fails, and leaves the epoch as it was, when it updates fewer fleet revisions than there are fleets.
- The participation of assistants in phone calls has an epoch of its own: the one row of `robotelos_participation_store` (engine chain). `robotelos-migrate rotate-participation-epoch --yes` sets a new one, with `ROBOTELOS_DATABASE_URL` set to the owner of the database that the participation controllers use. In the data chart this is the data database `robotelos_data` (secret key `owner-url` of the gateway's secret, engine and data chains), which the gateway, the engine and the fleet agent share. A release database that holds the data chain alone has no such tables. The control database (`robotelos`) can have the tables too, but a new epoch there has no effect on calls, so check the database and the server that the output names; with a port-forward, check which service you forward. This command and `robotelos-control-plane rotate-epoch` are different ones, and neither replaces the other.
  - After a restore: stop all participation controllers, restore, run the migrations of that database (`robotelos-migrate up engine` and `robotelos-migrate up data` on `robotelos_data`; `robotelos-migrate up` on a database with the engine and control chains), this command, start the controllers.
  - After a failover that can have lost a confirmed write: stop the controllers and make sure that the old primary takes no more writes, this command, start the controllers.
  - Limits: the wait for new assistants counts from the command. It does not cover a controller that still writes to the old database, and not what controllers did on the promoted database before the command. When the command says that the outcome is unknown, run it again. That is always safe while the controllers are stopped. Beside running controllers a new epoch ends the assistants that are live.
