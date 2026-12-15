-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A changed binding reaches an environment through the rollout (issue 448, step one: dev and staging).
--
-- A rollout may name the binding version of each MCP server it wants. When that differs from what the current generation
-- pins for the same release, the apply writes one new generation of that release with the named connections: a revision of
-- kind 'rebind'. The release, its tag and its digest do not change.
--
-- connections_revision counts these changes on the desired state. It is part of the desired state, so the guard counts it
-- as a change and the generation moves on, like any other change of what is wanted. Nothing else reads it.
--
-- Additive: a new column with a default, a guard that counts one more column and one more kind of revision. No grant is
-- needed: the application and the control role already update agent_rollouts.

ALTER TABLE agent_rollouts ADD COLUMN IF NOT EXISTS connections_revision bigint NOT NULL DEFAULT 0;

CREATE OR REPLACE FUNCTION robotelos_agent_rollouts_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
DECLARE
    is_draft boolean;
    env_enabled boolean;
BEGIN
    IF TG_OP = 'INSERT' OR NEW.agent_version_id IS DISTINCT FROM OLD.agent_version_id THEN
        SELECT is_working_draft INTO is_draft FROM agent_versions WHERE id = NEW.agent_version_id;
        IF is_draft THEN
            RAISE EXCEPTION 'a working draft can never be active' USING ERRCODE = '55000';
        END IF;
    END IF;
    IF NEW.candidate_version_id IS NOT NULL AND (TG_OP = 'INSERT' OR NEW.candidate_version_id IS DISTINCT FROM OLD.candidate_version_id) THEN
        SELECT is_working_draft INTO is_draft FROM agent_versions WHERE id = NEW.candidate_version_id;
        IF is_draft THEN
            RAISE EXCEPTION 'a working draft can never be active' USING ERRCODE = '55000';
        END IF;
    END IF;
    IF NEW.state = 'ACTIVE' AND (TG_OP = 'INSERT' OR OLD.state IS DISTINCT FROM 'ACTIVE'
                                 OR NEW.environment_id IS DISTINCT FROM OLD.environment_id) THEN
        SELECT enabled INTO env_enabled FROM environments WHERE id = NEW.environment_id;
        IF env_enabled IS NOT NULL AND NOT env_enabled THEN
            RAISE EXCEPTION 'environment is disabled; enable it first' USING ERRCODE = '55000';
        END IF;
    END IF;
    IF TG_OP = 'UPDATE' THEN
        IF NEW.agent_version_id IS DISTINCT FROM OLD.agent_version_id
           OR NEW.release_id IS DISTINCT FROM OLD.release_id
           OR NEW.state IS DISTINCT FROM OLD.state
           OR NEW.candidate_version_id IS DISTINCT FROM OLD.candidate_version_id
           OR NEW.candidate_release_id IS DISTINCT FROM OLD.candidate_release_id
           OR NEW.strategy IS DISTINCT FROM OLD.strategy
           OR NEW.steps IS DISTINCT FROM OLD.steps
           OR NEW.match IS DISTINCT FROM OLD.match
           OR NEW.auto_promote IS DISTINCT FROM OLD.auto_promote
           OR NEW.current_step IS DISTINCT FROM OLD.current_step
           OR NEW.paused IS DISTINCT FROM OLD.paused
           OR NEW.connections_revision IS DISTINCT FROM OLD.connections_revision THEN
            NEW.generation := OLD.generation + 1;
            NEW.updated_at := now();
            -- A step's clock starts when the candidate or the step changes, and when a pause ends.
            IF NEW.candidate_release_id IS DISTINCT FROM OLD.candidate_release_id
               OR NEW.current_step IS DISTINCT FROM OLD.current_step
               OR (OLD.paused AND NOT NEW.paused) THEN
                NEW.step_started_at := now();
            END IF;
        ELSE
            NEW.generation := OLD.generation;
        END IF;
    END IF;
    RETURN NEW;
END
$$;

ALTER TABLE agent_rollout_revisions DROP CONSTRAINT IF EXISTS agent_rollout_revisions_kind_valid;
ALTER TABLE agent_rollout_revisions ADD CONSTRAINT agent_rollout_revisions_kind_valid CHECK (kind IN
    ('deploy', 'promotion', 'rollback', 'revoke', 'canary', 'blue-green', 'abort', 'step', 'complete', 'rebind'));
