-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A fleet observes secrets and records secret events (docs/architecture/plan-secrets-3b.md, step 0b, decision D7).
--
-- Additive: each CHECK is replaced by a wider one that accepts every row the old one accepted.
--   * fleet_observed_objects: kind "secret" joins "release" and "pool". A secret observation is named by a structured key
--     (for example the version id), never by its slash-containing reference, so its name holds no "/".
--     robotelos_app still reads only pools and its own releases there (20261119100000), so it sees no secret observation.
--   * fleet_events: the kinds "secret.revoked" and "secret.unresolved".
--
-- Approach for fleet_events (plan v5, CHECK at 20261118300000_fleet_events.sql line 30): secret events carry FLEET-LEVEL
-- DATA ONLY. The CHECK fleet_events_fleet_level_has_no_account stays as it is, so a secret event has no account_id and is
-- for the platform's administrators only. What an account may read about its revocation lives in secret_version_states.

ALTER TABLE fleet_observed_objects DROP CONSTRAINT IF EXISTS fleet_observed_objects_kind;
ALTER TABLE fleet_observed_objects ADD CONSTRAINT fleet_observed_objects_kind CHECK (kind IN ('release', 'pool', 'secret'));
ALTER TABLE fleet_observed_objects DROP CONSTRAINT IF EXISTS fleet_observed_objects_secret_name;
ALTER TABLE fleet_observed_objects ADD CONSTRAINT fleet_observed_objects_secret_name CHECK (kind <> 'secret' OR position('/' in name) = 0);

ALTER TABLE fleet_events DROP CONSTRAINT IF EXISTS fleet_events_kind_valid;
ALTER TABLE fleet_events ADD CONSTRAINT fleet_events_kind_valid
    CHECK (kind IN ('release.phase', 'pool.status', 'fleet.session', 'secret.revoked', 'secret.unresolved'));
