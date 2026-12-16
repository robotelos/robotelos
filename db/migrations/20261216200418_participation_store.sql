-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The store for the assistant's participation in a call (issue #533, slice P1a; docs/architecture/design-durable-participation.md).
-- It records who owns the assistant's part in a call and what was asked of the media server. After a crash another controller can
-- then remove a leftover assistant, and no second one starts while the first is uncertain. Nothing uses these tables yet.
--
--   robotelos_participation          works for one account at a time: it claims a call and writes its activations. It deletes nothing.
--   robotelos_participation_sweeper  finds calls whose owner stopped, in all accounts. It reads a few columns and writes nothing.
--
-- The rules that a CHECK cannot express are in one guard trigger for each table. A refused change is an error, never ignored.

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_participation') THEN
        BEGIN
            CREATE ROLE robotelos_participation NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_participation_sweeper') THEN
        BEGIN
            CREATE ROLE robotelos_participation_sweeper NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
END
$$;

DO $$
BEGIN
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO robotelos_participation, robotelos_participation_sweeper', current_schema());
    -- The version table belongs to the runner; it is absent when the SQL is applied by hand.
    IF to_regclass('robotelos_schema_migrations') IS NOT NULL THEN
        GRANT SELECT ON robotelos_schema_migrations TO robotelos_participation, robotelos_participation_sweeper;
    END IF;
END
$$;

-- Tables --------------------------------------------------------------------------------------------------------------------------

-- Which life of the database this is. After a restore the operator sets a new epoch; a call of an older one can only be cleaned up.
CREATE TABLE IF NOT EXISTS robotelos_participation_store (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    epoch uuid NOT NULL DEFAULT gen_random_uuid(),
    rotated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO robotelos_participation_store (singleton) VALUES (true) ON CONFLICT (singleton) DO NOTHING;

-- Who owns the assistant's part in a call. The call ID is our own and opaque. Its CHECK keeps out a phone number and a SIP Call-ID
-- that are stored by mistake; it does not prove that the ID is opaque.
CREATE TABLE IF NOT EXISTS robotelos_participation_calls (
    account_id text NOT NULL CHECK (length(account_id) BETWEEN 1 AND 255),
    call_id text NOT NULL CHECK (call_id ~ '^[A-Za-z0-9_-]{16,128}$' AND call_id !~ '^[0-9]+$'),
    generation bigint NOT NULL CHECK (generation > 0),
    owner text NOT NULL DEFAULT '' CHECK (length(owner) <= 128),
    epoch bigint NOT NULL DEFAULT 0,
    lease_until timestamptz,
    store_epoch uuid NOT NULL,
    authority_revision bigint NOT NULL DEFAULT 0,
    event_cursor text NOT NULL DEFAULT '' CHECK (length(event_cursor) <= 1024),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, call_id, generation),
    CONSTRAINT robotelos_participation_calls_owner_lease CHECK ((owner = '') = (lease_until IS NULL))
);

-- One assistant that was asked for in a call, and the receipt for the request. permission_until is the permission lease (issue
-- #534), not the lease of the owner; nothing renews it yet. owner_epoch is the epoch of the call at the reservation: only that owner
-- can bring the assistant in. After a take-over the activation can only be removed.
CREATE TABLE IF NOT EXISTS robotelos_participations (
    account_id text NOT NULL,
    call_id text NOT NULL,
    generation bigint NOT NULL,
    activation_id text NOT NULL CHECK (length(activation_id) BETWEEN 1 AND 128),
    owner_epoch bigint NOT NULL,
    request_digest text NOT NULL CHECK (length(request_digest) BETWEEN 1 AND 128),
    principal text NOT NULL CHECK (length(principal) BETWEEN 1 AND 255),
    agent_id text NOT NULL CHECK (length(agent_id) BETWEEN 1 AND 255),
    audience text NOT NULL CHECK (length(audience) BETWEEN 1 AND 255),
    grant_id text NOT NULL CHECK (length(grant_id) BETWEEN 1 AND 255),
    consent_revision bigint NOT NULL,
    permission_until timestamptz NOT NULL,
    provider text NOT NULL CHECK (length(provider) BETWEEN 1 AND 64),
    resource_id text NOT NULL CHECK (starts_with(resource_id, 'rbt-') AND length(resource_id) BETWEEN 5 AND 255),
    state text NOT NULL DEFAULT 'reserved' CHECK (state IN ('reserved', 'active', 'closing', 'ended', 'written_off')),
    wanted text NOT NULL DEFAULT 'present' CHECK (wanted IN ('present', 'absent')),
    observed text NOT NULL DEFAULT 'none' CHECK (observed IN ('none', 'unknown', 'present', 'absent')),
    operation text NOT NULL DEFAULT '' CHECK (operation IN ('', 'create', 'attach', 'remove')),
    operation_epoch bigint NOT NULL DEFAULT 0,
    operation_deadline timestamptz,
    settle_after timestamptz,
    next_check timestamptz,
    checks integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    ended_at timestamptz,
    PRIMARY KEY (account_id, call_id, generation, activation_id),
    FOREIGN KEY (account_id, call_id, generation) REFERENCES robotelos_participation_calls (account_id, call_id, generation),
    -- A name on the media server is never used twice, in no account.
    CONSTRAINT robotelos_participations_resource_once UNIQUE (provider, resource_id),
    CONSTRAINT robotelos_participations_operation_has_deadline CHECK ((operation = '') = (operation_deadline IS NULL)),
    CONSTRAINT robotelos_participations_start_unsettled CHECK (operation NOT IN ('create', 'attach')
        OR (observed = 'unknown' AND settle_after IS NOT NULL AND settle_after >= operation_deadline)),
    CONSTRAINT robotelos_participations_active_present CHECK (state <> 'active' OR observed = 'present'),
    CONSTRAINT robotelos_participations_active_settled CHECK (state <> 'active' OR settle_after IS NOT NULL),
    CONSTRAINT robotelos_participations_ended_gone CHECK (state <> 'ended'
        OR (wanted = 'absent' AND operation = '' AND observed IN ('none', 'absent'))),
    CONSTRAINT robotelos_participations_ended_at_set CHECK ((state = 'ended') = (ended_at IS NOT NULL))
);

-- One assistant for each account and call, across generations. A written-off activation still blocks its call.
CREATE UNIQUE INDEX IF NOT EXISTS robotelos_participations_one_open ON robotelos_participations (account_id, call_id) WHERE state <> 'ended';
-- For the sweep.
CREATE INDEX IF NOT EXISTS robotelos_participation_calls_lease_idx ON robotelos_participation_calls (lease_until) WHERE owner <> '';
CREATE INDEX IF NOT EXISTS robotelos_participations_next_check_idx ON robotelos_participations (next_check)
    WHERE state NOT IN ('ended', 'written_off');

-- Guards --------------------------------------------------------------------------------------------------------------------------
-- They run with the rights of the caller, so they see the rows of its account only. One UPDATE can switch the account between two
-- rows, and then a guard does not see the row it checks. Both refuse in that case: for an activation, a call that is not visible
-- counts as one of an older store epoch; for a call, the guard looks for the row itself before it looks for open activations.
--
-- The guard of an activation locks the row of the call before it trusts it. A release, a take-over or a new store epoch beside it
-- then waits, and the guard of the call sees the new activation. This works only under READ COMMITTED: with an older snapshot a
-- session that waited would still not see the activation. So both guards refuse every other isolation level.
--
-- Locks are taken in the order call, then activation. An UPDATE holds the activation before its guard asks for the call, so the
-- caller has to lock the call first, or two sessions can end in a deadlock (slice P1b).
--
-- No time is more than one hour away. This catches a mistake, for example "infinity"; it is no operating value.

CREATE OR REPLACE FUNCTION robotelos_participation_calls_guard() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    current_store uuid := (SELECT epoch FROM robotelos_participation_store);
BEGIN
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'the participation tables are written only under read committed' USING ERRCODE = 'check_violation';
    END IF;
    IF (TG_OP = 'INSERT' OR NEW.lease_until IS DISTINCT FROM OLD.lease_until) AND NEW.lease_until > clock_timestamp() + interval '1 hour' THEN
        RAISE EXCEPTION 'lease_until is at most one hour from now' USING ERRCODE = 'check_violation';
    END IF;

    IF TG_OP = 'INSERT' THEN
        IF NEW.epoch IS DISTINCT FROM 0 AND NEW.epoch IS DISTINCT FROM 1 THEN
            RAISE EXCEPTION 'a new call starts with epoch 0 or 1' USING ERRCODE = 'check_violation';
        END IF;
        IF (NEW.owner = '') IS DISTINCT FROM (NEW.epoch = 0) THEN
            RAISE EXCEPTION 'a new call has an owner exactly when its epoch is 1' USING ERRCODE = 'check_violation';
        END IF;
        IF current_store IS NULL OR NEW.store_epoch IS DISTINCT FROM current_store THEN
            RAISE EXCEPTION 'a new call needs the current store epoch' USING ERRCODE = 'check_violation';
        END IF;
        RETURN NEW;
    END IF;

    IF NEW.epoch < OLD.epoch THEN
        RAISE EXCEPTION 'the epoch of a call never falls' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.epoch > OLD.epoch + 1 THEN
        RAISE EXCEPTION 'the epoch of a call grows by one' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.authority_revision < OLD.authority_revision THEN
        RAISE EXCEPTION 'the authority revision of a call never falls' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.owner IS DISTINCT FROM OLD.owner AND NEW.owner <> '' AND NEW.epoch <= OLD.epoch THEN
        RAISE EXCEPTION 'a new owner of a call needs a higher epoch' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.owner IS DISTINCT FROM OLD.owner AND NEW.owner <> '' AND OLD.owner <> '' AND (OLD.lease_until <= clock_timestamp()) IS NOT TRUE THEN
        RAISE EXCEPTION 'a call gets another owner only after the lease of the old one has ended' USING ERRCODE = 'check_violation';
    END IF;
    -- Without this, "no activation found" could also mean that the caller does not see this account.
    IF ((NEW.owner IS DISTINCT FROM OLD.owner AND NEW.owner = '') OR NEW.store_epoch IS DISTINCT FROM OLD.store_epoch) AND NOT EXISTS (
        SELECT FROM robotelos_participation_calls c
         WHERE c.account_id = OLD.account_id AND c.call_id = OLD.call_id AND c.generation = OLD.generation) THEN
        RAISE EXCEPTION 'a call that the caller does not see keeps its owner and its store epoch' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.owner IS DISTINCT FROM OLD.owner AND NEW.owner = '' AND EXISTS (
        SELECT FROM robotelos_participations p
         WHERE p.account_id = OLD.account_id AND p.call_id = OLD.call_id AND p.generation = OLD.generation
           AND p.state IN ('reserved', 'active', 'closing')) THEN
        RAISE EXCEPTION 'a call keeps its owner while an activation is open' USING ERRCODE = 'check_violation';
    END IF;

    -- After a restore a call goes on only when nothing of its older life is left.
    IF NEW.store_epoch IS DISTINCT FROM OLD.store_epoch THEN
        IF current_store IS NULL OR NEW.store_epoch IS DISTINCT FROM current_store THEN
            RAISE EXCEPTION 'the store epoch of a call changes only to the current one' USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.epoch <= OLD.epoch THEN
            RAISE EXCEPTION 'the store epoch of a call changes only with a higher epoch' USING ERRCODE = 'check_violation';
        END IF;
        IF EXISTS (
            SELECT FROM robotelos_participations p
             WHERE p.account_id = OLD.account_id AND p.call_id = OLD.call_id AND p.generation = OLD.generation
               AND p.state <> 'ended') THEN
            RAISE EXCEPTION 'the store epoch of a call changes only when every activation has ended' USING ERRCODE = 'check_violation';
        END IF;
    END IF;
    RETURN NEW;
END
$$;

CREATE OR REPLACE FUNCTION robotelos_participations_guard() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    parent robotelos_participation_calls;
    -- Whether the call belongs to the current life of the database.
    is_current boolean;
    -- Whether the call has an owner whose lease runs.
    is_owned boolean;
    begins boolean := false;
    becomes_active boolean := false;
    grows boolean := false;
    latest timestamptz := clock_timestamp() + interval '1 hour';
BEGIN
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'the participation tables are written only under read committed' USING ERRCODE = 'check_violation';
    END IF;

    IF TG_OP = 'UPDATE' THEN
        -- An update begins a create or attach when it writes the command, or gives one that is on its way another sender or deadline.
        begins := NEW.operation IN ('create', 'attach') AND (NEW.operation IS DISTINCT FROM OLD.operation
            OR NEW.operation_epoch IS DISTINCT FROM OLD.operation_epoch OR NEW.operation_deadline IS DISTINCT FROM OLD.operation_deadline);
        becomes_active := NEW.state = 'active' AND OLD.state IS DISTINCT FROM 'active';
        grows := NEW.permission_until > OLD.permission_until;
    END IF;

    -- What can bring an assistant into the call, or keep it there, locks the call first and reads it afterwards. The rest only cleans
    -- up and does not wait.
    IF TG_OP = 'INSERT' OR begins OR becomes_active OR grows THEN
        SELECT * INTO parent FROM robotelos_participation_calls c
         WHERE c.account_id = NEW.account_id AND c.call_id = NEW.call_id AND c.generation = NEW.generation
           FOR NO KEY UPDATE;
    ELSE
        SELECT * INTO parent FROM robotelos_participation_calls c
         WHERE c.account_id = NEW.account_id AND c.call_id = NEW.call_id AND c.generation = NEW.generation;
    END IF;
    is_current := EXISTS (SELECT FROM robotelos_participation_store s WHERE s.epoch = parent.store_epoch);
    is_owned := (parent.owner <> '' AND parent.lease_until > clock_timestamp()) IS TRUE;

    IF (TG_OP = 'INSERT' OR NEW.permission_until IS DISTINCT FROM OLD.permission_until) AND NEW.permission_until > latest THEN
        RAISE EXCEPTION 'permission_until is at most one hour from now' USING ERRCODE = 'check_violation';
    END IF;
    IF (TG_OP = 'INSERT' OR NEW.operation_deadline IS DISTINCT FROM OLD.operation_deadline) AND NEW.operation_deadline > latest THEN
        RAISE EXCEPTION 'operation_deadline is at most one hour from now' USING ERRCODE = 'check_violation';
    END IF;
    IF (TG_OP = 'INSERT' OR NEW.settle_after IS DISTINCT FROM OLD.settle_after) AND NEW.settle_after > latest THEN
        RAISE EXCEPTION 'settle_after is at most one hour from now' USING ERRCODE = 'check_violation';
    END IF;
    IF (TG_OP = 'INSERT' OR NEW.next_check IS DISTINCT FROM OLD.next_check) AND NEW.next_check > latest THEN
        RAISE EXCEPTION 'next_check is at most one hour from now' USING ERRCODE = 'check_violation';
    END IF;

    IF TG_OP = 'INSERT' THEN
        IF NEW.state IS DISTINCT FROM 'reserved' OR NEW.wanted IS DISTINCT FROM 'present' OR NEW.observed IS DISTINCT FROM 'none'
            OR NEW.operation IS DISTINCT FROM '' OR NEW.ended_at IS NOT NULL THEN
            RAISE EXCEPTION 'a new activation starts as reserved and wanted, with nothing observed and no operation' USING ERRCODE = 'check_violation';
        END IF;
        IF NOT is_current THEN
            RAISE EXCEPTION 'a new activation needs a call of the current store epoch' USING ERRCODE = 'check_violation';
        END IF;
        IF NOT is_owned THEN
            RAISE EXCEPTION 'a new activation needs a call with an owner whose lease runs' USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.owner_epoch IS DISTINCT FROM parent.epoch THEN
            RAISE EXCEPTION 'a new activation carries the epoch of its call' USING ERRCODE = 'check_violation';
        END IF;
        RETURN NEW;
    END IF;

    IF NEW.owner_epoch IS DISTINCT FROM OLD.owner_epoch THEN
        RAISE EXCEPTION 'the owner epoch of an activation never changes' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.state IS DISTINCT FROM OLD.state AND ((OLD.state, NEW.state) IN (
        ('reserved', 'active'), ('reserved', 'closing'), ('reserved', 'ended'), ('active', 'closing'),
        ('closing', 'ended'), ('closing', 'written_off'))) IS NOT TRUE THEN
        RAISE EXCEPTION 'an activation does not go from % to %', OLD.state, NEW.state USING ERRCODE = 'check_violation';
    END IF;
    IF OLD.wanted = 'absent' AND NEW.wanted IS DISTINCT FROM 'absent' THEN
        RAISE EXCEPTION 'a wish for absence is final' USING ERRCODE = 'check_violation';
    END IF;
    IF OLD.settle_after IS NOT NULL AND (NEW.settle_after IS NULL OR NEW.settle_after < OLD.settle_after) THEN
        RAISE EXCEPTION 'settle_after never falls and is never removed' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.observed = 'none' AND OLD.observed IS DISTINCT FROM 'none'
        AND (OLD.observed = 'unknown' AND OLD.operation = 'create' AND NEW.operation = '') IS NOT TRUE THEN
        RAISE EXCEPTION 'only the end of a create proves that nothing was left' USING ERRCODE = 'check_violation';
    END IF;
    IF begins AND (NEW.state IS DISTINCT FROM 'reserved' OR NEW.wanted IS DISTINCT FROM 'present') THEN
        RAISE EXCEPTION 'a create or attach needs a reserved and wanted activation' USING ERRCODE = 'check_violation';
    END IF;
    IF becomes_active AND NEW.wanted IS DISTINCT FROM 'present' THEN
        RAISE EXCEPTION 'only a wanted activation becomes active' USING ERRCODE = 'check_violation';
    END IF;

    -- After a restore the row may be older than what happened on the media server: nothing new starts, and "none" proves nothing.
    IF (begins OR becomes_active) AND NOT is_current THEN
        RAISE EXCEPTION 'a call of an older store epoch can only be cleaned up' USING ERRCODE = 'check_violation';
    END IF;
    IF (begins OR becomes_active) AND NOT is_owned THEN
        RAISE EXCEPTION 'a call without an owner whose lease runs can only be cleaned up' USING ERRCODE = 'check_violation';
    END IF;
    -- operation_epoch can be written again, owner_epoch cannot. So a new owner never brings in what the old one reserved.
    IF (begins OR becomes_active) AND NEW.owner_epoch IS DISTINCT FROM parent.epoch THEN
        RAISE EXCEPTION 'only the owner that reserved an activation brings it in' USING ERRCODE = 'check_violation';
    END IF;
    IF begins AND NEW.operation_epoch IS DISTINCT FROM parent.epoch THEN
        RAISE EXCEPTION 'only the current epoch of a call brings an assistant in' USING ERRCODE = 'check_violation';
    END IF;

    -- A create or attach with an unclear result is never repeated: the proof of the second one would say nothing about the first.
    IF begins AND NEW.operation = 'create' AND OLD.observed IS DISTINCT FROM 'none' THEN
        RAISE EXCEPTION 'a create begins only when nothing was created' USING ERRCODE = 'check_violation';
    END IF;
    IF begins AND NEW.operation = 'create' AND OLD.settle_after > clock_timestamp() THEN
        RAISE EXCEPTION 'a create begins only after settle_after' USING ERRCODE = 'check_violation';
    END IF;
    IF begins AND NEW.operation = 'attach' AND OLD.observed IS DISTINCT FROM 'present' THEN
        RAISE EXCEPTION 'an attach begins only for a resource that was seen' USING ERRCODE = 'check_violation';
    END IF;
    IF begins AND NEW.operation_deadline <= clock_timestamp() THEN
        RAISE EXCEPTION 'a create or attach begins only before its deadline' USING ERRCODE = 'check_violation';
    END IF;

    IF grows AND NOT is_current THEN
        RAISE EXCEPTION 'the permission does not grow in a call of an older store epoch' USING ERRCODE = 'check_violation';
    END IF;
    IF grows AND NEW.owner_epoch IS DISTINCT FROM parent.epoch THEN
        RAISE EXCEPTION 'the permission grows only for the owner that reserved the activation' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.state = 'ended' AND OLD.state IS DISTINCT FROM 'ended' THEN
        IF NEW.observed IS DISTINCT FROM 'absent' AND NOT is_current THEN
            RAISE EXCEPTION 'an activation of an older store epoch ends only when its resource is absent' USING ERRCODE = 'check_violation';
        END IF;
        -- The clock of the database, not the start of the transaction. This sees when "ended" is written, not when the absence was
        -- observed: the sweep has to look again after settle_after (slice P3). Without a settle time no create or attach was begun.
        IF NEW.settle_after > clock_timestamp() THEN
            RAISE EXCEPTION 'an activation ends only after settle_after' USING ERRCODE = 'check_violation';
        END IF;
    END IF;
    RETURN NEW;
END
$$;

-- The tables are in the schema of the migration. pg_temp comes last: without it PostgreSQL looks there first, and a temporary table
-- of the caller could stand in for the store epoch.
DO $$
BEGIN
    EXECUTE format('ALTER FUNCTION robotelos_participation_calls_guard() SET search_path = %I, pg_temp', current_schema());
    EXECUTE format('ALTER FUNCTION robotelos_participations_guard() SET search_path = %I, pg_temp', current_schema());
END
$$;

DROP TRIGGER IF EXISTS robotelos_participation_calls_guard ON robotelos_participation_calls;
CREATE TRIGGER robotelos_participation_calls_guard BEFORE INSERT OR UPDATE ON robotelos_participation_calls
    FOR EACH ROW EXECUTE FUNCTION robotelos_participation_calls_guard();
DROP TRIGGER IF EXISTS robotelos_participations_guard ON robotelos_participations;
CREATE TRIGGER robotelos_participations_guard BEFORE INSERT OR UPDATE ON robotelos_participations
    FOR EACH ROW EXECUTE FUNCTION robotelos_participations_guard();

-- Rights --------------------------------------------------------------------------------------------------------------------------

REVOKE ALL ON robotelos_participation_store, robotelos_participation_calls, robotelos_participations FROM PUBLIC;

GRANT SELECT ON robotelos_participation_store TO robotelos_participation, robotelos_participation_sweeper;

-- Identity, owner epoch, digest, grant and resource name are not in these lists, so they never change. Nothing grants DELETE.
GRANT SELECT, INSERT ON robotelos_participation_calls, robotelos_participations TO robotelos_participation;
GRANT UPDATE (owner, epoch, lease_until, store_epoch, authority_revision, event_cursor, updated_at)
    ON robotelos_participation_calls TO robotelos_participation;
GRANT UPDATE (permission_until, state, wanted, observed, operation, operation_epoch, operation_deadline, settle_after, next_check, checks,
              updated_at, ended_at)
    ON robotelos_participations TO robotelos_participation;

-- The sweeper never reads who asked, for which agent, for whom or with which grant. It does not need the owner epoch either.
GRANT SELECT (account_id, call_id, generation, owner, epoch, lease_until, store_epoch) ON robotelos_participation_calls TO robotelos_participation_sweeper;
GRANT SELECT (account_id, call_id, generation, provider, resource_id, state, settle_after, next_check, created_at)
    ON robotelos_participations TO robotelos_participation_sweeper;

-- Row level security: one account for the controller, as for robotelos_app. No account set, no row.
DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['robotelos_participation_calls', 'robotelos_participations']
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('DROP POLICY IF EXISTS account_isolation ON %I', t);
        EXECUTE format(
            'CREATE POLICY account_isolation ON %I FOR ALL TO robotelos_participation '
            'USING (account_id = (SELECT NULLIF(current_setting(''robotelos.account_id'', true), ''''))) '
            'WITH CHECK (account_id = (SELECT NULLIF(current_setting(''robotelos.account_id'', true), '''')))',
            t);
    END LOOP;
END
$$;

-- Only an operator writes an activation off. How it is done comes with slice P3.
DROP POLICY IF EXISTS written_off_by_operator ON robotelos_participations;
CREATE POLICY written_off_by_operator ON robotelos_participations AS RESTRICTIVE FOR ALL TO robotelos_participation
    USING (true) WITH CHECK (state <> 'written_off');

DROP POLICY IF EXISTS participation_sweep ON robotelos_participation_calls;
CREATE POLICY participation_sweep ON robotelos_participation_calls FOR SELECT TO robotelos_participation_sweeper USING (true);
DROP POLICY IF EXISTS participation_sweep ON robotelos_participations;
CREATE POLICY participation_sweep ON robotelos_participations FOR SELECT TO robotelos_participation_sweeper USING (state <> 'ended');
