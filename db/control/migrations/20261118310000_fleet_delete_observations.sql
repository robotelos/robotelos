-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A release that a fleet no longer reports leaves its observation (ADR 0015, decision 4).
--
-- The observation stream removed a vanished release from fleet_observed_objects only. Status and the settle step read
-- agent_rollout_observations, which kept the last observation. The fleet role may now delete its own rows there; the
-- row level security policy of the table (FOR ALL, scoped to the fleet's account grants) still applies, and the
-- statement names the fleet.

GRANT DELETE ON agent_rollout_observations TO robotelos_fleet;
