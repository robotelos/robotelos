-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- No named resource may have a name shaped like a UUID (8-4-4-4-12 hex digits, any case), because a reference of that
-- shape is read as an id (issue #230). The services refuse such a name (core.CheckNameIsNoID) and the protos declare
-- it (CEL rules name.not_uuid and slug.not_uuid); these constraints are the last resort, and they also cover writes that
-- pass neither, such as the Helm bootstrap of fleets and the SQL function robotelos_platform_create_team_account.
-- Personal accounts have no slug: a NULL slug passes the CHECK.
--
-- This migration renames and deletes nothing. When a table already holds such a name it stops with an error that lists
-- every offending row (kind, account where the table has one, name, id), and a person renames them before the
-- migration is run again. The constraints are added VALIDATED, so no stored row may break them.
--
-- The check reads every row. The migration runs as the table owner, a superuser, which bypasses row level security, so
-- the personal prompts and skills of every member are seen. With an owner that is no superuser and that the forced
-- policies filter, the listing could miss a row, but the validation of the constraint below would still refuse it.
--
-- Safe to run twice: the listing changes nothing, and each constraint is added only when it does not exist. Adding a
-- validated constraint locks the table for writes while the rows are checked.

DO $$
DECLARE
    offenders text;
BEGIN
    SELECT string_agg(line, E'\n' ORDER BY line) INTO offenders
      FROM (SELECT format('%s in account %s named %s: id %s', kind, coalesce(account_id::text, 'none'), name, id) AS line
              FROM (SELECT 'agents' AS kind, account_id, name::text AS name, id FROM agents
                    UNION ALL SELECT 'prompts', account_id, name::text, id FROM prompts
                    UNION ALL SELECT 'skills', account_id, name::text, id FROM skills
                    UNION ALL SELECT 'ai_models', account_id, name::text, id FROM ai_models
                    UNION ALL SELECT 'mcp_servers', account_id, name::text, id FROM mcp_servers
                    UNION ALL SELECT 'fleets', NULL::uuid, name::text, id FROM fleets
                    UNION ALL SELECT 'accounts (slug)', id, slug::text, id FROM accounts WHERE slug IS NOT NULL) AS named
             WHERE name ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$') AS shaped;
    IF offenders IS NOT NULL THEN
        RAISE EXCEPTION 'a name must not look like an id (8-4-4-4-12 hex digits); rename these before migrating (nothing was changed):%', E'\n' || offenders
            USING ERRCODE = 'check_violation';
    END IF;
END
$$;

DO $$
DECLARE
    c record;
BEGIN
    FOR c IN SELECT * FROM (VALUES
        ('agents', 'agents_name_not_uuid', 'name'),
        ('prompts', 'prompts_name_not_uuid', 'name'),
        ('skills', 'skills_name_not_uuid', 'name'),
        ('ai_models', 'ai_models_name_not_uuid', 'name'),
        ('mcp_servers', 'mcp_servers_name_not_uuid', 'name'),
        ('fleets', 'fleets_name_not_uuid', 'name'),
        ('accounts', 'accounts_slug_not_uuid', 'slug')
    ) AS v(tbl, name, col) LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = c.name AND conrelid = to_regclass(c.tbl)) THEN
            EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (%I !~ %L)', c.tbl, c.name, c.col,
                '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$');
        END IF;
    END LOOP;
END
$$;
