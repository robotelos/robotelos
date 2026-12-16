-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Prompt and skill names are unique in their account, team and personal alike (issue #227), as agent names are
-- (20261118370000_agents.sql). Prompts and skills keep separate spaces of names: a prompt and a skill may share one.
--
-- Until now 20261118340000_prompts.sql and 20261118350000_skills.sql made a name unique per scope: among the team rows
-- of an account and among the personal rows of one owner. An account may therefore already hold a name twice. This
-- migration renames and deletes nothing: when it finds such a name it stops with an error that lists every row of the
-- clash (kind, account, name, id, scope and owner), and a person renames them with the existing rename before the
-- migration is run again. The unique index would refuse the duplicates too, but without saying which rows they are.
--
-- The check reads every row of both tables. The migration runs as the table owner, a superuser, which bypasses row
-- level security, so personal rows of every member are seen. With an owner that is no superuser and that the forced
-- policies filter, the check could miss a duplicate, but the index build below would still refuse it.
--
-- Safe to run twice: the pgTAP runner applies every migration twice, and its second pass re-runs the two migrations
-- above, which re-create the per-scope indexes; this one drops them again every time. The index is built in the
-- migration's transaction (no CONCURRENTLY): the tables are locked for writes while it is built.

DO $$
DECLARE
    clashes text;
BEGIN
    SELECT string_agg(line, E'\n' ORDER BY line) INTO clashes
      FROM (SELECT format('%s in account %s named %s: %s', kind, account_id, name,
                          string_agg(format('id %s (scope %s, owner %s)', id, scope, coalesce(owner_user_id::text, 'none')),
                                     ', ' ORDER BY id)) AS line
              FROM (SELECT 'prompts' AS kind, id, account_id, name, scope, owner_user_id FROM prompts
                    UNION ALL
                    SELECT 'skills', id, account_id, name, scope, owner_user_id FROM skills) AS named
             GROUP BY kind, account_id, name
            HAVING count(*) > 1) AS duplicates;
    IF clashes IS NOT NULL THEN
        RAISE EXCEPTION 'prompt and skill names must be unique per account, team and personal alike; rename these before migrating (nothing was changed):%', E'\n' || clashes
            USING ERRCODE = 'unique_violation';
    END IF;
END
$$;

CREATE UNIQUE INDEX IF NOT EXISTS prompts_account_name_idx ON prompts (account_id, name);
CREATE UNIQUE INDEX IF NOT EXISTS skills_account_name_idx ON skills (account_id, name);

DROP INDEX IF EXISTS prompts_team_name_idx;
DROP INDEX IF EXISTS prompts_personal_name_idx;
DROP INDEX IF EXISTS skills_team_name_idx;
DROP INDEX IF EXISTS skills_personal_name_idx;
