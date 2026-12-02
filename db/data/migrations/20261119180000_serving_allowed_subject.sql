-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The subject the active release allows, as the fleet delivered it: a personal agent's owner, empty for a team agent. The
-- engine admits a call from that subject only.
ALTER TABLE serving_releases ADD COLUMN IF NOT EXISTS allowed_subject text NOT NULL DEFAULT '';
