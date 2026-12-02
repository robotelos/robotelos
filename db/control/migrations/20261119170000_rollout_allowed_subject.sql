-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The subject a deployment allows: for a personal agent the subject of its owner ("par_" and the owner's user id, the same
-- form the conversation tokens carry). Empty for a team agent, which any caller the selector admits may run. The
-- generation that a rollout makes carries it, and the fleet receives it with the item; the engine refuses a call whose
-- subject is not the allowed one.
ALTER TABLE agent_rollouts ADD COLUMN IF NOT EXISTS allowed_subject text NOT NULL DEFAULT '';
