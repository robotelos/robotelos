-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- How a new version reaches an environment (canary and blue/green, slice 3).
--
-- active_agent_versions names the stable release an environment serves for an agent. It can now
-- also name a candidate: another release that serves a share of the conversations that match a
-- selector, under a strategy (a canary with steps, or a blue/green with a match). The candidate
-- columns are all set or all empty, the candidate is a release of the same agent and differs from
-- the stable one, and a stopped (REVOKED) environment has none. Every change to the candidate or
-- to how it is served advances the generation, like a change of the stable release does.

ALTER TABLE active_agent_versions
    ADD COLUMN IF NOT EXISTS candidate_version_id uuid,
    ADD COLUMN IF NOT EXISTS candidate_release_id uuid,
    ADD COLUMN IF NOT EXISTS strategy text NOT NULL DEFAULT 'immediate',
    -- canary steps: [{"percent": 5, "pauseSeconds": 600, "match": "..."}], increasing, 1 to 20 of them.
    ADD COLUMN IF NOT EXISTS steps jsonb NOT NULL DEFAULT '[]'::jsonb,
    -- the match of a blue/green: a label selector over what the server knows about a conversation.
    ADD COLUMN IF NOT EXISTS match text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS auto_promote boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS current_step integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS paused boolean NOT NULL DEFAULT false;

ALTER TABLE active_agent_versions DROP CONSTRAINT IF EXISTS active_agent_versions_strategy_shape;
ALTER TABLE active_agent_versions ADD CONSTRAINT active_agent_versions_strategy_shape CHECK (
    strategy IN ('immediate', 'canary', 'blueGreen')
    AND char_length(match) <= 2048
    AND current_step >= 0
    AND (candidate_version_id IS NULL) = (candidate_release_id IS NULL)
    AND (
        -- no candidate: nothing else is set
        (candidate_version_id IS NULL AND strategy = 'immediate' AND steps = '[]'::jsonb AND match = ''
            AND NOT auto_promote AND current_step = 0 AND NOT paused)
        OR
        (candidate_version_id IS NOT NULL AND state = 'ACTIVE' AND candidate_release_id <> release_id AND (
            (strategy = 'canary' AND jsonb_typeof(steps) = 'array' AND jsonb_array_length(steps) BETWEEN 1 AND 20
                AND current_step < jsonb_array_length(steps) AND match = '' AND NOT auto_promote)
            OR
            (strategy = 'blueGreen' AND steps = '[]'::jsonb AND match <> '' AND current_step = 0)
        ))
    ));

ALTER TABLE active_agent_versions DROP CONSTRAINT IF EXISTS active_agent_versions_candidate_version_fk;
ALTER TABLE active_agent_versions ADD CONSTRAINT active_agent_versions_candidate_version_fk
    FOREIGN KEY (candidate_version_id, agent_id, account_id) REFERENCES agent_versions(id, agent_id, account_id) ON DELETE RESTRICT;
ALTER TABLE active_agent_versions DROP CONSTRAINT IF EXISTS active_agent_versions_candidate_release_fk;
ALTER TABLE active_agent_versions ADD CONSTRAINT active_agent_versions_candidate_release_fk
    FOREIGN KEY (candidate_release_id, candidate_version_id) REFERENCES agent_releases(id, agent_version_id) ON DELETE RESTRICT;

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
        ELSE
            NEW.generation := OLD.generation;
        END IF;
    END IF;
    RETURN NEW;
END
$$;

ALTER TABLE deployments DROP CONSTRAINT IF EXISTS deployments_kind_valid;
ALTER TABLE deployments ADD CONSTRAINT deployments_kind_valid CHECK (kind IN
    ('deploy', 'promotion', 'rollback', 'revoke', 'canary', 'blue-green', 'abort'));

-- A promotion carries the strategy it was requested with, so that approving it applies the same.
ALTER TABLE promotion_requests ADD COLUMN IF NOT EXISTS strategy jsonb NOT NULL DEFAULT '{}'::jsonb;
