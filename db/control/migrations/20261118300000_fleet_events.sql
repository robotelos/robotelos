-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- What happened on a fleet, as events (review M3, M7).
--
-- audit_events is the account's trail of decisions: who changed what, kept as long as compliance requires. What fleets
-- report is of another nature: machine-made, many, about a fleet that may serve several accounts, and worth
-- keeping for weeks and not for years. It has a table of its own, so that neither buries or bounds the other.
--
-- Only transitions are recorded, never every report: a release that goes from Applied to Ready, a generation that
-- moves, a candidate that is applied or not, a pool whose ready replicas change, an observation session that begins.
-- An event with an account is about one of that account's releases and the account may read it. An event with no account
-- is about the fleet itself (a pool, a connection) and is for the platform's administrators only.
CREATE TABLE IF NOT EXISTS fleet_events (
    id bigserial PRIMARY KEY,
    fleet_id uuid NOT NULL REFERENCES fleets(id) ON DELETE CASCADE,
    account_id uuid REFERENCES accounts(id) ON DELETE CASCADE,
    kind text NOT NULL,
    agent_id uuid,
    environment text,
    generation bigint,
    phase text NOT NULL DEFAULT '',
    digest text NOT NULL DEFAULT '',
    candidate_digest text NOT NULL DEFAULT '',
    candidate_percent integer NOT NULL DEFAULT 0,
    message text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT fleet_events_kind_valid CHECK (kind IN ('release.phase', 'pool.status', 'fleet.session')),
    CONSTRAINT fleet_events_release_has_an_account CHECK (kind <> 'release.phase' OR (account_id IS NOT NULL AND agent_id IS NOT NULL AND environment IS NOT NULL)),
    CONSTRAINT fleet_events_fleet_level_has_no_account CHECK (kind = 'release.phase' OR account_id IS NULL)
);
CREATE INDEX IF NOT EXISTS idx_fleet_events_account ON fleet_events (account_id, id DESC) WHERE account_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_fleet_events_fleet ON fleet_events (fleet_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_fleet_events_created ON fleet_events (created_at);

ALTER TABLE fleet_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE fleet_events FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS fleet_self ON fleet_events;
CREATE POLICY fleet_self ON fleet_events FOR ALL TO robotelos_fleet
    USING (fleet_id = (SELECT robotelos_fleet_id())) WITH CHECK (fleet_id = (SELECT robotelos_fleet_id()));
DROP POLICY IF EXISTS control_all ON fleet_events;
CREATE POLICY control_all ON fleet_events FOR ALL TO robotelos_control USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_read ON fleet_events;
CREATE POLICY account_read ON fleet_events FOR SELECT TO robotelos_app
    USING (account_id IS NOT NULL AND account_id = (SELECT robotelos_account_id()));

REVOKE ALL ON fleet_events FROM PUBLIC;
GRANT SELECT, INSERT ON fleet_events TO robotelos_fleet;
GRANT SELECT, DELETE ON fleet_events TO robotelos_control;
GRANT SELECT ON fleet_events TO robotelos_app;
GRANT USAGE ON SEQUENCE fleet_events_id_seq TO robotelos_fleet;
