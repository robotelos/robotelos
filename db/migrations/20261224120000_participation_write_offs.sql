-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- An operator writes an activation off (issue #533, slice P3). A media server is gone for good, so nobody can prove that the
-- assistant left: the activation stays "closing" and the sweep tries for ever. An operator ends that by hand, for one activation.
--
--   robotelos_participation_operator  reads the open activations of every account and writes one closing activation off.
--
-- The record IS the write-off: an AFTER INSERT trigger on the record changes the state, and an AFTER UPDATE trigger on the
-- activation refuses "written_off" when there is no record. So there is no write-off without the typed name, the reason, the
-- database login and the time, and no record without a write-off. Nothing here is undone, and nothing deletes a record.

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_participation_operator') THEN
        BEGIN
            CREATE ROLE robotelos_participation_operator NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
END
$$;

DO $$
BEGIN
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO robotelos_participation_operator', current_schema());
    -- The version table belongs to the runner; it is absent when the SQL is applied by hand.
    IF to_regclass('robotelos_schema_migrations') IS NOT NULL THEN
        GRANT SELECT ON robotelos_schema_migrations TO robotelos_participation_operator;
    END IF;
END
$$;

-- The record. login and the time come from the database, never from the caller: the typed name is a claim, the login is the proof.
CREATE TABLE IF NOT EXISTS robotelos_participation_write_offs (
    account_id text NOT NULL,
    call_id text NOT NULL,
    generation bigint NOT NULL,
    activation_id text NOT NULL,
    operator_name text NOT NULL,
    reason text NOT NULL,
    login text NOT NULL DEFAULT session_user::text,
    written_off_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (account_id, call_id, generation, activation_id),
    CONSTRAINT robotelos_participation_write_offs_activation FOREIGN KEY (account_id, call_id, generation, activation_id)
        REFERENCES robotelos_participations (account_id, call_id, generation, activation_id),
    -- Not empty, not blank, no space at either end, no control character (also not a line break that forges a second log line).
    CONSTRAINT robotelos_participation_write_offs_operator_name_check CHECK (
        char_length(operator_name) BETWEEN 1 AND 200 AND operator_name = btrim(operator_name) AND operator_name !~ '[\x01-\x1f\x7f-\x9f]'),
    CONSTRAINT robotelos_participation_write_offs_reason_check CHECK (
        char_length(reason) BETWEEN 1 AND 1000 AND reason = btrim(reason) AND reason !~ '[\x01-\x1f\x7f-\x9f]')
);

-- The functions run with the rights of the caller and look at the tables of this schema. pg_temp comes last: without it PostgreSQL
-- looks there first, and a temporary table of the caller could stand in for the records or for the activations.
CREATE OR REPLACE FUNCTION robotelos_participation_write_offs_apply() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE robotelos_participations SET state = 'written_off', updated_at = clock_timestamp()
     WHERE account_id = NEW.account_id AND call_id = NEW.call_id AND generation = NEW.generation
       AND activation_id = NEW.activation_id AND state = 'closing';
    IF NOT FOUND THEN
        RAISE EXCEPTION 'only a closing activation is written off' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
END
$$;

-- AFTER and not BEFORE, so that the controller still gets the error of its policy written_off_by_operator. It binds a privileged
-- login too. A create that was begun can still arrive until settle_after, so nothing is written off before.
CREATE OR REPLACE FUNCTION robotelos_participations_written_off_check() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM robotelos_participation_write_offs w
         WHERE w.account_id = NEW.account_id AND w.call_id = NEW.call_id AND w.generation = NEW.generation
           AND w.activation_id = NEW.activation_id) THEN
        RAISE EXCEPTION 'a write-off needs its record' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.settle_after > clock_timestamp() THEN
        RAISE EXCEPTION 'an activation is written off only after settle_after' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
END
$$;

DO $$
BEGIN
    EXECUTE format('ALTER FUNCTION robotelos_participation_write_offs_apply() SET search_path = %I, pg_temp', current_schema());
    EXECUTE format('ALTER FUNCTION robotelos_participations_written_off_check() SET search_path = %I, pg_temp', current_schema());
END
$$;

DROP TRIGGER IF EXISTS robotelos_participation_write_offs_apply ON robotelos_participation_write_offs;
CREATE TRIGGER robotelos_participation_write_offs_apply AFTER INSERT ON robotelos_participation_write_offs
    FOR EACH ROW EXECUTE FUNCTION robotelos_participation_write_offs_apply();
DROP TRIGGER IF EXISTS robotelos_participations_written_off_check ON robotelos_participations;
CREATE TRIGGER robotelos_participations_written_off_check AFTER UPDATE ON robotelos_participations
    FOR EACH ROW WHEN (NEW.state = 'written_off' AND OLD.state IS DISTINCT FROM NEW.state)
    EXECUTE FUNCTION robotelos_participations_written_off_check();

-- Rights --------------------------------------------------------------------------------------------------------------------------

REVOKE ALL ON robotelos_participation_write_offs FROM PUBLIC;

-- Nobody updates or deletes a record. The controller and the sweeper get nothing on it.
GRANT SELECT ON robotelos_participation_write_offs TO robotelos_participation_operator;
GRANT INSERT (account_id, call_id, generation, activation_id, operator_name, reason) ON robotelos_participation_write_offs
    TO robotelos_participation_operator;

-- Not who asked, the agent, the audience, the grant or the digest. The guard of the activations reads the call and the store epoch
-- with the rights of the caller.
GRANT SELECT (account_id, call_id, generation, activation_id, provider, resource_id, state, wanted, observed, operation, settle_after,
              next_check, checks, created_at, updated_at)
    ON robotelos_participations TO robotelos_participation_operator;
GRANT UPDATE (state, updated_at) ON robotelos_participations TO robotelos_participation_operator;
GRANT SELECT ON robotelos_participation_calls, robotelos_participation_store TO robotelos_participation_operator;

ALTER TABLE robotelos_participation_write_offs ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_participation_write_offs FORCE ROW LEVEL SECURITY;

-- The operator works across accounts, like the sweeper.
DROP POLICY IF EXISTS operator_read ON robotelos_participation_write_offs;
CREATE POLICY operator_read ON robotelos_participation_write_offs FOR SELECT TO robotelos_participation_operator USING (true);
DROP POLICY IF EXISTS operator_record ON robotelos_participation_write_offs;
CREATE POLICY operator_record ON robotelos_participation_write_offs FOR INSERT TO robotelos_participation_operator WITH CHECK (true);

DROP POLICY IF EXISTS operator_read ON robotelos_participations;
CREATE POLICY operator_read ON robotelos_participations FOR SELECT TO robotelos_participation_operator USING (state <> 'ended');
DROP POLICY IF EXISTS operator_write_off ON robotelos_participations;
CREATE POLICY operator_write_off ON robotelos_participations FOR UPDATE TO robotelos_participation_operator
    USING (state = 'closing') WITH CHECK (state = 'written_off');
DROP POLICY IF EXISTS operator_read ON robotelos_participation_calls;
CREATE POLICY operator_read ON robotelos_participation_calls FOR SELECT TO robotelos_participation_operator USING (true);
