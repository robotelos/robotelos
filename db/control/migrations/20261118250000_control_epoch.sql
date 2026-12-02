-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The incarnation of the control plane's desired state (R6).
--
-- Revisions and generations only rise, and a fleet agent refuses a lower one for ever. That is right until the
-- control database is restored to an earlier point: its revisions and generations are then lower than what
-- the fleets accepted, and without more information every fleet would silently stop following it. The epoch
-- is that information. Revisions and generations are compared only within one epoch; when the epoch changes
-- the fleets take the snapshot they are given whatever its numbers, and the data databases take the pointer.
-- The epoch is created once with the database and is rotated by an operator when the database is restored.

CREATE TABLE IF NOT EXISTS control_epoch (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    epoch uuid NOT NULL DEFAULT gen_random_uuid(),
    rotated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO control_epoch (singleton) VALUES (true) ON CONFLICT (singleton) DO NOTHING;

GRANT SELECT ON control_epoch TO robotelos_control, robotelos_fleet, robotelos_app;
GRANT UPDATE ON control_epoch TO robotelos_control;
