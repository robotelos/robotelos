-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A fleet reports the effective revisions its runtime confirmed it stored (ADR 0049).
--
-- An effective revision identifies a release together with the MCP connections it reaches in one environment. The
-- fleet agent recomputes it before it loads an item and reports it only when its runtime confirms it stored it, for the
-- stable and the candidate slot. Empty means the fleet confirmed none, which is what every fleet reports until the
-- data plane stores revisions. Additive: existing rows keep '' and nothing is rewritten.

ALTER TABLE agent_rollout_observations
    ADD COLUMN IF NOT EXISTS observed_effective_revision text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS observed_candidate_effective_revision text NOT NULL DEFAULT '';

ALTER TABLE fleet_observed_objects
    ADD COLUMN IF NOT EXISTS effective_revision text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS candidate_effective_revision text NOT NULL DEFAULT '';
