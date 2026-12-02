-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A fleet reports the split it applied (canary and blue/green, slice 5).
--
-- A rollout can serve a candidate release next to the stable one. The fleet agent activates both and
-- reports which candidate it serves and at what share, so the control plane can compare the applied
-- split with the desired one instead of trusting that a delivered snapshot was applied. An empty digest
-- and a share of 0 mean the fleet serves no candidate.

ALTER TABLE agent_rollout_observations
    ADD COLUMN IF NOT EXISTS observed_candidate_digest text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS observed_candidate_percent integer NOT NULL DEFAULT 0;

ALTER TABLE agent_rollout_observations DROP CONSTRAINT IF EXISTS agent_rollout_observations_candidate_shape;
ALTER TABLE agent_rollout_observations ADD CONSTRAINT agent_rollout_observations_candidate_shape CHECK (
    observed_candidate_percent BETWEEN 0 AND 100
    AND (observed_candidate_digest <> '' OR observed_candidate_percent = 0));

ALTER TABLE fleet_observed_objects
    ADD COLUMN IF NOT EXISTS candidate_digest text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS candidate_percent integer NOT NULL DEFAULT 0;
