-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- An account reads the fleets the platform granted to it, with whether each is connected and what it reports.
--
-- Until now only the platform's roles could read fleets and what they observe. The accounts' login (robotelos_app) gets
-- the least it needs for the read ListAccountFleets (the Control API):
--   * fleets: the id, name, class and status of a fleet granted to the account. Not created_at, and no
--     fleet_registrations at all, so no credential hash.
--   * fleet_account_grants: the account's own rows only, so a fleet's other accounts stay unknown.
--   * fleet_observation_sessions: the session of a granted fleet (agent version, first and last seen).
--   * fleet_observed_objects: of a granted fleet, the pools (platform-owned, shared by its accounts) and the releases
--     named "<account id>/<agent id>/<environment>" of the caller's own account; not other accounts' releases, not the
--     digests, messages or conditions.

DROP POLICY IF EXISTS account_own ON fleet_account_grants;
CREATE POLICY account_own ON fleet_account_grants FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()));

DROP POLICY IF EXISTS account_granted ON fleets;
CREATE POLICY account_granted ON fleets FOR SELECT TO robotelos_app
    USING (EXISTS (SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = fleets.id AND g.account_id = (SELECT robotelos_account_id())));

DROP POLICY IF EXISTS account_granted ON fleet_observation_sessions;
CREATE POLICY account_granted ON fleet_observation_sessions FOR SELECT TO robotelos_app
    USING (EXISTS (SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = fleet_observation_sessions.fleet_id AND g.account_id = (SELECT robotelos_account_id())));

DROP POLICY IF EXISTS account_granted ON fleet_observed_objects;
CREATE POLICY account_granted ON fleet_observed_objects FOR SELECT TO robotelos_app
    USING (
        EXISTS (SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = fleet_observed_objects.fleet_id AND g.account_id = (SELECT robotelos_account_id()))
        AND (kind = 'pool' OR (kind = 'release' AND left(name, 37) = (SELECT robotelos_account_id())::text || '/'))
    );

REVOKE ALL ON fleet_observation_sessions, fleet_observed_objects FROM robotelos_app;
GRANT SELECT (id, name, fleet_class, status) ON fleets TO robotelos_app;
GRANT SELECT ON fleet_account_grants TO robotelos_app;
GRANT SELECT (fleet_id, agent_version, first_seen_at, last_seen_at) ON fleet_observation_sessions TO robotelos_app;
GRANT SELECT (fleet_id, kind, name, phase, ready_replicas) ON fleet_observed_objects TO robotelos_app;
