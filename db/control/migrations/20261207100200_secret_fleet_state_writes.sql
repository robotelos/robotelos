-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A fleet writes the state of a secret revocation on its own fleet (docs/architecture/plan-secrets-3b.md, v7 amendment,
-- step 0d). This reverses the v4/0b rule that only robotelos_control writes secret_version_states: the fleet's report
-- is applied in the one fleet transaction that also holds its observation session, so the states follow the session in
-- order like the release and pool statuses do.
--
-- Additive and forward-only:
--   * robotelos_fleet gets SELECT, INSERT and UPDATE(state) on secret_version_states; never DELETE, and no other column
--     may be updated (updated_at is set by the guard trigger).
--   * Policies: a fleet sees and updates only rows of its own fleet (fleet_id = robotelos_fleet_id()) whose account is
--     still granted to it. A row it inserts, and the new row of an update, must also be APPLIED or UNRESOLVED:
--     REQUESTED is the control plane's state. The state condition is in WITH CHECK only, never in USING, so that an
--     existing REQUESTED row passes the USING of INSERT ... ON CONFLICT DO UPDATE and is moved forward, instead of
--     raising 42501 and aborting the whole fleet transaction (with the release statuses of the same message).
--   * The guard trigger now also refuses UNRESOLVED -> REQUESTED, so a state only moves forward:
--     REQUESTED -> UNRESOLVED -> APPLIED, and APPLIED is terminal as before.
--   * An index on secret_versions (fleet_id, version_id) serves the load of a fleet's grant records for the version
--     ids of one report.

CREATE INDEX IF NOT EXISTS idx_secret_versions_fleet_version ON secret_versions (fleet_id, version_id);

-- A state only moves forward and never changes its subject. A repeated APPLIED keeps the stored row as it is.
CREATE OR REPLACE FUNCTION secret_version_states_guard() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF (NEW.account_id, NEW.fleet_id, NEW.environment, NEW.secret_ref, NEW.version_id)
       IS DISTINCT FROM (OLD.account_id, OLD.fleet_id, OLD.environment, OLD.secret_ref, OLD.version_id) THEN
        RAISE EXCEPTION 'a secret version state never changes its fleet or version'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'secret_version_states_guard';
    END IF;
    IF OLD.state = 'APPLIED' THEN
        IF NEW.state <> 'APPLIED' THEN
            RAISE EXCEPTION 'an APPLIED secret revocation is terminal'
                USING ERRCODE = 'check_violation', CONSTRAINT = 'secret_version_states_guard';
        END IF;
        RETURN OLD;
    END IF;
    IF OLD.state = 'UNRESOLVED' AND NEW.state = 'REQUESTED' THEN
        RAISE EXCEPTION 'an UNRESOLVED secret revocation never moves back to REQUESTED'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'secret_version_states_guard';
    END IF;
    NEW.updated_at := now();
    RETURN NEW;
END
$$;

DROP POLICY IF EXISTS fleet_read ON secret_version_states;
CREATE POLICY fleet_read ON secret_version_states FOR SELECT TO robotelos_fleet
    USING (fleet_id = (SELECT robotelos_fleet_id()) AND EXISTS (
        SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = (SELECT robotelos_fleet_id()) AND g.account_id = secret_version_states.account_id));
DROP POLICY IF EXISTS fleet_record ON secret_version_states;
CREATE POLICY fleet_record ON secret_version_states FOR INSERT TO robotelos_fleet
    WITH CHECK (fleet_id = (SELECT robotelos_fleet_id()) AND EXISTS (
        SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = (SELECT robotelos_fleet_id()) AND g.account_id = secret_version_states.account_id)
        AND state IN ('APPLIED', 'UNRESOLVED'));
DROP POLICY IF EXISTS fleet_update ON secret_version_states;
CREATE POLICY fleet_update ON secret_version_states FOR UPDATE TO robotelos_fleet
    USING (fleet_id = (SELECT robotelos_fleet_id()) AND EXISTS (
        SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = (SELECT robotelos_fleet_id()) AND g.account_id = secret_version_states.account_id))
    WITH CHECK (fleet_id = (SELECT robotelos_fleet_id()) AND EXISTS (
        SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = (SELECT robotelos_fleet_id()) AND g.account_id = secret_version_states.account_id)
        AND state IN ('APPLIED', 'UNRESOLVED'));

GRANT SELECT, INSERT ON secret_version_states TO robotelos_fleet;
GRANT UPDATE (state) ON secret_version_states TO robotelos_fleet;
