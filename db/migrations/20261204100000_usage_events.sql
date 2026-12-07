-- Usage events: one row per model call, the durable record of tenant usage
-- (docs/adr/0041-metering-and-billing-on-the-openmeter-data-model.md point 3,
-- docs/architecture/tenant-usage-and-billing-plan.md, U1.2).
--
--   * The row holds counts and identifiers, never a prompt, an answer or a fact. It has no foreign key:
--     a usage row outlives the conversation that caused it.
--   * source_key is the key (turn, attempt, ordinal of the call in the attempt): writing the same call
--     twice stores it once. It is also the OpenMeter event id, so no second identifier exists.
--   * The platform roles insert only. robotelos_usage_reader (the fleet agent, ADR 0013) reads rows of
--     every account to report them and may change reported_at and nothing else: a row is acknowledged
--     one by one, not by a cursor, because ids commit out of order.
--   * Only robotelos_retention deletes, and the conditions of that deletion belong to the retention
--     command (db/AGENTS.md records the owner's exception).

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_usage_reader') THEN
        BEGIN
            CREATE ROLE robotelos_usage_reader NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
END
$$;

DO $$
BEGIN
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO robotelos_usage_reader', current_schema());
END
$$;

CREATE TABLE IF NOT EXISTS robotelos_usage_events (
    source_key text PRIMARY KEY,
    account_id text NOT NULL,
    occurred_at timestamptz NOT NULL,
    conversation_id text NOT NULL DEFAULT '',
    turn_id text NOT NULL DEFAULT '',
    attempt integer NOT NULL DEFAULT 0 CHECK (attempt >= 0),
    agent_id text NOT NULL DEFAULT '',
    member_id text NOT NULL DEFAULT '',
    provider text NOT NULL,
    model text NOT NULL,
    input_tokens bigint NOT NULL DEFAULT 0 CHECK (input_tokens >= 0),
    output_tokens bigint NOT NULL DEFAULT 0 CHECK (output_tokens >= 0),
    cached_input_tokens bigint NOT NULL DEFAULT 0 CHECK (cached_input_tokens >= 0),
    reasoning_tokens bigint NOT NULL DEFAULT 0 CHECK (reasoning_tokens >= 0),
    traffic_class text NOT NULL CHECK (traffic_class IN
        ('live', 'control_plane', 'evaluation', 'test_playground', 'test_automation', 'test_workflow')),
    status text NOT NULL CHECK (status IN ('ok', 'failed', 'unmetered')),
    reported_at timestamptz
);

-- The reporter finds what is still to send; the retention command finds what is old and reported (it
-- deletes nothing else), so both indexes are partial and each row sits in exactly one of them.
CREATE INDEX IF NOT EXISTS robotelos_usage_events_unreported
    ON robotelos_usage_events (occurred_at) WHERE reported_at IS NULL;
CREATE INDEX IF NOT EXISTS robotelos_usage_events_reported
    ON robotelos_usage_events (occurred_at) WHERE reported_at IS NOT NULL;

GRANT INSERT ON robotelos_usage_events TO robotelos_app;
GRANT INSERT ON robotelos_usage_events TO robotelos_engine;
GRANT SELECT ON robotelos_usage_events TO robotelos_usage_reader;
GRANT UPDATE (reported_at) ON robotelos_usage_events TO robotelos_usage_reader;
GRANT SELECT, DELETE ON robotelos_usage_events TO robotelos_retention;

ALTER TABLE robotelos_usage_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_usage_events FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS app_insert_own_account ON robotelos_usage_events;
CREATE POLICY app_insert_own_account ON robotelos_usage_events FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));

DROP POLICY IF EXISTS engine_insert ON robotelos_usage_events;
CREATE POLICY engine_insert ON robotelos_usage_events FOR INSERT TO robotelos_engine WITH CHECK (true);

DROP POLICY IF EXISTS usage_reader ON robotelos_usage_events;
CREATE POLICY usage_reader ON robotelos_usage_events FOR ALL TO robotelos_usage_reader USING (true) WITH CHECK (true);

DROP POLICY IF EXISTS retention_all ON robotelos_usage_events;
CREATE POLICY retention_all ON robotelos_usage_events FOR ALL TO robotelos_retention USING (true) WITH CHECK (true);
