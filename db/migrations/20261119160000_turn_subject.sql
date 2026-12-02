-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A turn records the principal that sent the message which caused it. The engine checks that subject before it runs an
-- agent that only its owner may run. Turns queued before this migration have no subject (empty): such a turn runs only
-- for agents without an owner restriction, and that is the refusal the engine makes for an empty subject.
ALTER TABLE robotelos_agent_turns ADD COLUMN IF NOT EXISTS subject text NOT NULL DEFAULT '';
