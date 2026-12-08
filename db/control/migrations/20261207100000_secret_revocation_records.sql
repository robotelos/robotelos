-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Which secret versions were granted to which fleet, which were revoked, and the state of each revocation per fleet
-- (docs/architecture/plan-secrets-3b.md, step 0b, decisions D3, D4 and D7; docs/architecture/design-secrets.md, slice 3b).
--
-- No value and no key is ever stored here: only references (secret://kind/id) and version ids, which are not secret.
-- Forward-only and additive: three new tables, no change to an existing one.
--
-- secret_versions: one row per version id granted to one fleet in one environment, written in the transaction of the
--   intake grant (intakegrants.Issue, as robotelos_app; its production caller comes with step A). Insert-only.
--   Key: (account_id, fleet_id, environment, version_id). The control plane allocates a fresh version id per grant, so a
--   version id names one secret: a trigger refuses a version id the account already recorded under another environment
--   or reference. That is what secret_revocations relies on when it keys a revocation by (account, environment, version).
--   The check sees the rows of the writer's account only (row level security); version ids are server-allocated UUIDs,
--   so two accounts never share one.
--   The application inserts only for a fleet granted to its account. A fleet reads the rows of its own fleet whose account
--   is still granted to it (fleet_id = robotelos_fleet_id(), plus the fleet_granted condition).
-- secret_revocations: one row per revoked version, insert-only and idempotent (primary key on account, environment and
--   version id; a repeat is INSERT ... ON CONFLICT DO NOTHING). requested_by must be the user of the session. A trigger
--   refuses a revocation of a version the account never recorded, or under another environment or reference.
--   A fleet reads the revocations of the accounts granted to it (fleet_granted, pattern of 20261117100001).
--   The revocation, its outbox_events row (reused: robotelos_app may INSERT there, and the reconciler bumps
--   fleet_revisions from it, so robotelos_app gets no grant on fleet_revisions) and its audit_events row are written by
--   robotelos_app in one transaction.
-- secret_version_states: the state of a revocation per fleet that holds the version: REQUESTED, APPLIED or UNRESOLVED.
--   Account-readable; written by the control plane service role (robotelos_control); never deleted. A state names a
--   version granted to that fleet (foreign key to secret_versions) and a revocation of it (foreign key to
--   secret_revocations). APPLIED is terminal: a trigger refuses any move away from it, a repeated APPLIED is a no-op
--   that keeps the first time, and no key column ever changes.
--
-- Nobody but a superuser may UPDATE, DELETE or TRUNCATE secret_versions or secret_revocations, or DELETE or TRUNCATE
-- secret_version_states. Rows go only with their account or fleet (ON DELETE CASCADE from accounts and fleets, as in the
-- other account and fleet tables; the states cascade too, so their foreign keys never block that delete).

CREATE TABLE IF NOT EXISTS secret_versions (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    fleet_id uuid NOT NULL REFERENCES fleets(id) ON DELETE CASCADE,
    environment text NOT NULL,
    secret_ref text NOT NULL,
    version_id uuid NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT secret_versions_pkey PRIMARY KEY (account_id, fleet_id, environment, version_id),
    -- The target of the state's foreign key, which also binds the reference.
    CONSTRAINT secret_versions_with_ref UNIQUE (account_id, fleet_id, environment, secret_ref, version_id),
    CONSTRAINT secret_versions_environment CHECK (environment IN ('dev', 'stg', 'prod')),
    CONSTRAINT secret_versions_secret_ref CHECK (secret_ref LIKE 'secret://%' AND length(secret_ref) BETWEEN 10 AND 512)
);
CREATE INDEX IF NOT EXISTS idx_secret_versions_fleet ON secret_versions (fleet_id, account_id);
CREATE INDEX IF NOT EXISTS idx_secret_versions_version ON secret_versions (account_id, version_id);

CREATE TABLE IF NOT EXISTS secret_revocations (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    environment text NOT NULL,
    secret_ref text NOT NULL,
    version_id uuid NOT NULL,
    requested_by uuid NOT NULL,
    requested_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT secret_revocations_pkey PRIMARY KEY (account_id, environment, version_id),
    CONSTRAINT secret_revocations_environment CHECK (environment IN ('dev', 'stg', 'prod')),
    CONSTRAINT secret_revocations_secret_ref CHECK (secret_ref LIKE 'secret://%' AND length(secret_ref) BETWEEN 10 AND 512)
);

CREATE TABLE IF NOT EXISTS secret_version_states (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    fleet_id uuid NOT NULL REFERENCES fleets(id) ON DELETE CASCADE,
    environment text NOT NULL,
    secret_ref text NOT NULL,
    version_id uuid NOT NULL,
    state text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT secret_version_states_pkey PRIMARY KEY (account_id, fleet_id, environment, version_id),
    CONSTRAINT secret_version_states_state CHECK (state IN ('REQUESTED', 'APPLIED', 'UNRESOLVED')),
    CONSTRAINT secret_version_states_granted FOREIGN KEY (account_id, fleet_id, environment, secret_ref, version_id)
        REFERENCES secret_versions (account_id, fleet_id, environment, secret_ref, version_id),
    CONSTRAINT secret_version_states_revoked FOREIGN KEY (account_id, environment, version_id)
        REFERENCES secret_revocations (account_id, environment, version_id)
);
CREATE INDEX IF NOT EXISTS idx_secret_version_states_revocation ON secret_version_states (account_id, environment, version_id);

-- A version id names one secret in one environment of an account. AFTER INSERT, so row level security has already
-- refused a foreign account's row; the lock serializes two writers of the same id until the first commits.
CREATE OR REPLACE FUNCTION secret_versions_one_secret_per_version() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended('secret_versions:' || NEW.version_id::text, 0));
    IF EXISTS (SELECT 1 FROM secret_versions v
               WHERE v.account_id = NEW.account_id AND v.version_id = NEW.version_id
                 AND (v.environment <> NEW.environment OR v.secret_ref <> NEW.secret_ref)) THEN
        RAISE EXCEPTION 'a secret version id names one secret in one environment'
            USING ERRCODE = 'unique_violation', CONSTRAINT = 'secret_versions_one_secret_per_version';
    END IF;
    RETURN NULL;
END
$$;
DROP TRIGGER IF EXISTS secret_versions_one_secret_per_version ON secret_versions;
CREATE TRIGGER secret_versions_one_secret_per_version AFTER INSERT ON secret_versions
    FOR EACH ROW EXECUTE FUNCTION secret_versions_one_secret_per_version();

-- A revocation names a version the account recorded, with its environment and reference. AFTER INSERT, so row level
-- security has already refused a foreign account or another user's name, and a repeat skipped by ON CONFLICT DO NOTHING
-- does not reach it.
CREATE OR REPLACE FUNCTION secret_revocations_of_a_recorded_version() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM secret_versions v
                   WHERE v.account_id = NEW.account_id AND v.environment = NEW.environment
                     AND v.secret_ref = NEW.secret_ref AND v.version_id = NEW.version_id) THEN
        RAISE EXCEPTION 'no recorded secret version matches this revocation'
            USING ERRCODE = 'foreign_key_violation', CONSTRAINT = 'secret_revocations_of_a_recorded_version';
    END IF;
    RETURN NULL;
END
$$;
DROP TRIGGER IF EXISTS secret_revocations_of_a_recorded_version ON secret_revocations;
CREATE TRIGGER secret_revocations_of_a_recorded_version AFTER INSERT ON secret_revocations
    FOR EACH ROW EXECUTE FUNCTION secret_revocations_of_a_recorded_version();

-- APPLIED is terminal and a state never changes its subject. A repeated APPLIED keeps the stored row as it is, so an
-- agent that restarts and reports again changes nothing.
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
    NEW.updated_at := now();
    RETURN NEW;
END
$$;
DROP TRIGGER IF EXISTS secret_version_states_guard ON secret_version_states;
CREATE TRIGGER secret_version_states_guard BEFORE UPDATE ON secret_version_states
    FOR EACH ROW EXECUTE FUNCTION secret_version_states_guard();

-- Row level security -------------------------------------------------------------------------------------------

ALTER TABLE secret_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE secret_versions FORCE ROW LEVEL SECURITY;
ALTER TABLE secret_revocations ENABLE ROW LEVEL SECURITY;
ALTER TABLE secret_revocations FORCE ROW LEVEL SECURITY;
ALTER TABLE secret_version_states ENABLE ROW LEVEL SECURITY;
ALTER TABLE secret_version_states FORCE ROW LEVEL SECURITY;

-- The application: its own account; a grant record only for a fleet granted to the account; a revocation only in the
-- name of the session's user. No UPDATE or DELETE policy exists for any role.
DROP POLICY IF EXISTS account_read ON secret_versions;
CREATE POLICY account_read ON secret_versions FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()));
DROP POLICY IF EXISTS account_record ON secret_versions;
CREATE POLICY account_record ON secret_versions FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT robotelos_account_id()) AND EXISTS (
        SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = secret_versions.fleet_id AND g.account_id = secret_versions.account_id));

DROP POLICY IF EXISTS account_read ON secret_revocations;
CREATE POLICY account_read ON secret_revocations FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()));
DROP POLICY IF EXISTS account_revoke ON secret_revocations;
CREATE POLICY account_revoke ON secret_revocations FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT robotelos_account_id()) AND requested_by = (SELECT robotelos_user_id()));

DROP POLICY IF EXISTS account_read ON secret_version_states;
CREATE POLICY account_read ON secret_version_states FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()));

-- The control plane: reads across accounts; writes only the states.
DROP POLICY IF EXISTS control_read ON secret_versions;
CREATE POLICY control_read ON secret_versions FOR SELECT TO robotelos_control USING (true);
DROP POLICY IF EXISTS control_read ON secret_revocations;
CREATE POLICY control_read ON secret_revocations FOR SELECT TO robotelos_control USING (true);
DROP POLICY IF EXISTS control_read ON secret_version_states;
CREATE POLICY control_read ON secret_version_states FOR SELECT TO robotelos_control USING (true);
DROP POLICY IF EXISTS control_record ON secret_version_states;
CREATE POLICY control_record ON secret_version_states FOR INSERT TO robotelos_control WITH CHECK (true);
DROP POLICY IF EXISTS control_update ON secret_version_states;
CREATE POLICY control_update ON secret_version_states FOR UPDATE TO robotelos_control USING (true) WITH CHECK (true);

-- The fleet: its own fleet's grant records, and the revocations of the accounts granted to it.
DROP POLICY IF EXISTS fleet_self ON secret_versions;
CREATE POLICY fleet_self ON secret_versions FOR SELECT TO robotelos_fleet
    USING (fleet_id = (SELECT robotelos_fleet_id()) AND EXISTS (
        SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = (SELECT robotelos_fleet_id()) AND g.account_id = secret_versions.account_id));
DROP POLICY IF EXISTS fleet_granted ON secret_revocations;
CREATE POLICY fleet_granted ON secret_revocations FOR SELECT TO robotelos_fleet USING (EXISTS (
    SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = (SELECT robotelos_fleet_id()) AND g.account_id = secret_revocations.account_id));

-- What each role may do -------------------------------------------------------------------------------------------

REVOKE ALL ON secret_versions, secret_revocations, secret_version_states FROM PUBLIC;
GRANT SELECT, INSERT ON secret_versions, secret_revocations TO robotelos_app;
GRANT SELECT ON secret_version_states TO robotelos_app;
GRANT SELECT ON secret_versions, secret_revocations TO robotelos_control;
GRANT SELECT, INSERT, UPDATE ON secret_version_states TO robotelos_control;
GRANT SELECT ON secret_versions, secret_revocations TO robotelos_fleet;
