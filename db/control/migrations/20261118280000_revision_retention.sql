-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The history of a rollout has a limit (review M3).
--
-- Every change of a rollout is a revision, and a long canary adds one per step. The reconciler keeps the newest
-- revisions of each rollout and deletes the older ones that are finished and that no promotion names. It may delete
-- from this table and from nothing else of the history.
GRANT DELETE ON agent_rollout_revisions TO robotelos_control;
