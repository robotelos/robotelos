-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A canary advances through its steps (canary and blue/green, slice 4).
--
-- A step with a pause moves on when the pause has elapsed; a step without one waits for a person.
-- The clock of a step is step_started_at: it starts when a candidate is set, when the step changes
-- and when a pause ends (so time spent paused does not count). The reconciler, which connects as
-- robotelos_control, advances a due step and records it like any other change of desired state; it
-- moves only along the steps an owner declared and, in a gated environment, an approver approved.

ALTER TABLE active_agent_versions ADD COLUMN IF NOT EXISTS step_started_at timestamptz NOT NULL DEFAULT now();

CREATE OR REPLACE FUNCTION robotelos_active_agent_versions_guard() RETURNS trigger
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
           OR NEW.paused IS DISTINCT FROM OLD.paused THEN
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

ALTER TABLE deployments DROP CONSTRAINT IF EXISTS deployments_kind_valid;
ALTER TABLE deployments ADD CONSTRAINT deployments_kind_valid CHECK (kind IN
    ('deploy', 'promotion', 'rollback', 'revoke', 'canary', 'blue-green', 'abort', 'step', 'complete'));

-- The reconciler records the deployments it makes (it already may update desired state, write the
-- outbox and the audit trail).
GRANT INSERT ON deployments TO robotelos_control;
