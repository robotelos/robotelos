-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Name the rollout tables for what they hold.
--
--   active_agent_versions   -> agent_rollouts              one row per agent and environment: the desired state
--   deployments             -> agent_rollout_revisions     one row per change of that state: the history
--   agent_deployment_status -> agent_rollout_observations  what each fleet reports it applied
--
-- Columns, the Platform API and the audit trail keep their names; only the tables change. A rename keeps
-- every row, grant, policy, foreign key and trigger. Constraints, indexes, triggers and functions that carry
-- the old name are renamed with it, and the one function that names a table in its body is replaced.

DO $$
DECLARE
    pairs text[][] := ARRAY[
        ['active_agent_versions', 'agent_rollouts'],
        ['deployments', 'agent_rollout_revisions'],
        ['agent_deployment_status', 'agent_rollout_observations']];
    r record;
    i int;
    n bigint;
BEGIN
    FOR i IN 1 .. array_length(pairs, 1) LOOP
        IF to_regclass(pairs[i][1]) IS NULL THEN
            CONTINUE;
        END IF;
        IF to_regclass(pairs[i][2]) IS NOT NULL THEN
            -- The earlier migrations ran again (they are written to run twice) and created the old table
            -- empty next to the renamed one. Drop that empty copy; refuse if it holds anything.
            EXECUTE format('SELECT count(*) FROM %I', pairs[i][1]) INTO n;
            IF n > 0 THEN
                RAISE EXCEPTION 'both % and % exist and % is not empty', pairs[i][1], pairs[i][2], pairs[i][1];
            END IF;
            EXECUTE format('DROP TABLE %I', pairs[i][1]);
            CONTINUE;
        END IF;
        EXECUTE format('ALTER TABLE %I RENAME TO %I', pairs[i][1], pairs[i][2]);
        FOR r IN SELECT conname FROM pg_constraint
                 WHERE conrelid = to_regclass(pairs[i][2]) AND conname LIKE '%' || pairs[i][1] || '%' LOOP
            EXECUTE format('ALTER TABLE %I RENAME CONSTRAINT %I TO %I', pairs[i][2], r.conname,
                           replace(r.conname, pairs[i][1], pairs[i][2]));
        END LOOP;
        FOR r IN SELECT c.relname FROM pg_index x JOIN pg_class c ON c.oid = x.indexrelid
                 WHERE x.indrelid = to_regclass(pairs[i][2]) AND c.relname LIKE '%' || pairs[i][1] || '%' LOOP
            EXECUTE format('ALTER INDEX %I RENAME TO %I', r.relname, replace(r.relname, pairs[i][1], pairs[i][2]));
        END LOOP;
        FOR r IN SELECT tgname FROM pg_trigger
                 WHERE tgrelid = to_regclass(pairs[i][2]) AND NOT tgisinternal AND tgname LIKE '%' || pairs[i][1] || '%' LOOP
            EXECUTE format('ALTER TRIGGER %I ON %I RENAME TO %I', r.tgname, pairs[i][2], replace(r.tgname, pairs[i][1], pairs[i][2]));
        END LOOP;
    END LOOP;
END
$$;

DO $$
BEGIN
    IF to_regprocedure('robotelos_active_agent_versions_guard()') IS NOT NULL THEN
        IF to_regprocedure('robotelos_agent_rollouts_guard()') IS NULL THEN
            ALTER FUNCTION robotelos_active_agent_versions_guard() RENAME TO robotelos_agent_rollouts_guard;
        ELSE
            DROP FUNCTION robotelos_active_agent_versions_guard(); -- a copy the earlier migrations re-created
        END IF;
    END IF;
END
$$;

-- A function body is not rewritten by a rename.
CREATE OR REPLACE FUNCTION robotelos_environments_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF OLD.enabled AND NOT NEW.enabled AND EXISTS (
        SELECT 1 FROM agent_rollouts a WHERE a.environment_id = OLD.id AND a.state = 'ACTIVE') THEN
        RAISE EXCEPTION 'environment % has active versions; move them before disabling it', OLD.environment_name
            USING ERRCODE = '55000';
    END IF;
    RETURN NEW;
END
$$;
