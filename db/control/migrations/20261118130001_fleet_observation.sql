-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- What a fleet observes, kept as the latest state of each object (ADR 0015, decision 4).
--
-- A fleet's agent holds one stream open (FleetObserve) and sends the complete state of the world,
-- then every change with a sequence number. The control plane keeps the latest state of each
-- object and not their history. A change is applied only when its sequence is newer in the same
-- epoch; a new epoch replaces the fleet's whole set, so an object that vanished while the agent
-- was away vanishes. last_seen_at is how a view tells fresh from stale.
--
-- The stream carries what ReportStatus and ReportPools carry, and the coordinator applies it to
-- the tables those fill, so deployment status and pool status are read as before. These tables are
-- the observation itself, with its order and its age.

CREATE TABLE IF NOT EXISTS fleet_observation_sessions (
    fleet_id uuid PRIMARY KEY REFERENCES fleets(id) ON DELETE CASCADE,
    epoch text NOT NULL,
    last_seq bigint NOT NULL DEFAULT 0,
    agent_version text NOT NULL DEFAULT '',
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS fleet_observed_objects (
    fleet_id uuid NOT NULL REFERENCES fleets(id) ON DELETE CASCADE,
    kind text NOT NULL,
    name text NOT NULL,
    generation bigint NOT NULL DEFAULT 0,
    phase text NOT NULL DEFAULT '',
    digest text NOT NULL DEFAULT '',
    message text NOT NULL DEFAULT '',
    ready_replicas integer NOT NULL DEFAULT 0,
    conditions jsonb,
    epoch text NOT NULL,
    seq bigint NOT NULL,
    observed_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT fleet_observed_objects_pkey PRIMARY KEY (fleet_id, kind, name),
    CONSTRAINT fleet_observed_objects_kind CHECK (kind IN ('release', 'pool')),
    CONSTRAINT fleet_observed_objects_name CHECK (name <> '')
);

ALTER TABLE fleet_observation_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE fleet_observation_sessions FORCE ROW LEVEL SECURITY;
ALTER TABLE fleet_observed_objects ENABLE ROW LEVEL SECURITY;
ALTER TABLE fleet_observed_objects FORCE ROW LEVEL SECURITY;

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['fleet_observation_sessions', 'fleet_observed_objects'] LOOP
        EXECUTE format('DROP POLICY IF EXISTS fleet_self ON %I', t);
        EXECUTE format('CREATE POLICY fleet_self ON %I FOR ALL TO robotelos_fleet USING (fleet_id = (SELECT robotelos_fleet_id())) WITH CHECK (fleet_id = (SELECT robotelos_fleet_id()))', t);
        EXECUTE format('DROP POLICY IF EXISTS control_all ON %I', t);
        EXECUTE format('CREATE POLICY control_all ON %I FOR ALL TO robotelos_control USING (true) WITH CHECK (true)', t);
    END LOOP;
END
$$;

REVOKE ALL ON fleet_observation_sessions, fleet_observed_objects FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON fleet_observation_sessions, fleet_observed_objects TO robotelos_fleet;
GRANT SELECT ON fleet_observation_sessions, fleet_observed_objects TO robotelos_control;
