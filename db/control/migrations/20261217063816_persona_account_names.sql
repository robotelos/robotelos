-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Persona names are unique in their account, team and personal alike (issue #675), as prompt and skill names are
-- (20261211090508_prompt_skill_account_names.sql), and a persona name may not be shaped like a UUID (8-4-4-4-12 hex
-- digits, any case), as other names may not (20261213130000_names_not_uuid.sql). The service refuses such a name
-- (core.CheckNameIsNoID) and the create and update requests declare it (CEL rule name.not_uuid); the CHECK is the last
-- resort.
--
-- Until now 20261122100000_test_fixtures.sql made a persona name unique per scope: among the team rows of an account
-- and among the personal rows of one owner. An account may therefore already hold a name twice, or a name shaped like
-- an id. This migration renames and deletes nothing: when it finds such a row it stops with an error that lists every
-- offending row (for a clash: kind, account, name, id, scope and owner; for an id-shaped name: kind, account, name,
-- id), and a person renames them with the existing rename before the migration is run again. Names are compared
-- exactly, as the unique index compares them.
--
-- The check reads every row. The migration runs as the table owner, a superuser, which bypasses row level security, so
-- personal rows of every member are seen. With an owner that is no superuser and that the forced policies filter, the
-- check could miss a row, but the index build and the validation of the CHECK below would still refuse it.
--
-- Safe to run twice: the pgTAP runner applies every migration twice, and its second pass re-runs the fixtures
-- migration, which re-creates the per-scope indexes; this one drops them again every time. The index is built in the
-- migration's transaction (no CONCURRENTLY): the table is locked for writes while it is built.

DO $$
DECLARE
    offenders text;
BEGIN
    SELECT string_agg(line, E'\n' ORDER BY line) INTO offenders
      FROM (SELECT format('personas in account %s named %s: %s', account_id, name,
                          string_agg(format('id %s (scope %s, owner %s)', id, scope, coalesce(owner_user_id::text, 'none')),
                                     ', ' ORDER BY id)) AS line
              FROM personas
             GROUP BY account_id, name
            HAVING count(*) > 1
            UNION ALL
            SELECT format('personas in account %s named like an id %s: id %s', account_id, name, id)
              FROM personas
             WHERE name ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$') AS found;
    IF offenders IS NOT NULL THEN
        RAISE EXCEPTION 'persona names must be unique per account, team and personal alike, and must not look like an id (8-4-4-4-12 hex digits); rename these before migrating (nothing was changed):%', E'\n' || offenders
            USING ERRCODE = 'unique_violation';
    END IF;
END
$$;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'personas_name_not_uuid' AND conrelid = to_regclass('personas')) THEN
        ALTER TABLE personas ADD CONSTRAINT personas_name_not_uuid
            CHECK (name !~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$');
    END IF;
END
$$;

CREATE UNIQUE INDEX IF NOT EXISTS personas_account_name_idx ON personas (account_id, name);

DROP INDEX IF EXISTS personas_team_name_idx;
DROP INDEX IF EXISTS personas_personal_name_idx;
