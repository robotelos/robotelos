-- Retention classes, conversation segments and the partitioned journal
-- (ADR 0003 decision 4, ADR 0004 decisions 1, 2, 9 and 11).
--
--   * A retention class says how long conversation content may be kept. Every
--     conversation has one, fixed at creation.
--   * A conversation is a segment with a bounded lifetime (segment_ends_at). A longer
--     customer thread is a chain of segments sharing a thread_id. The cap is what
--     lets a whole partition expire. (Enforcing the cap and rolling over to a new
--     segment is not implemented yet; the column only records the intended end.)
--   * The journal is partitioned by retention class and then by the month the
--     conversation was created. Both values are constant for the life of a
--     conversation and are part of every key, so uniqueness keeps its meaning even
--     though PostgreSQL enforces unique keys per partition. A composite foreign key
--     to the conversation row makes the database refuse an event whose class or month
--     differs from its conversation's.
--
-- The migration can be applied twice: the one-time steps (new columns and their
-- backfill, the rewrite of the journal table) are guarded. The rewrite copies
-- robotelos_conversation_events into a temporary table, drops it and recreates it as a
-- partitioned table. That is acceptable before the first production data; a later
-- change of the key on a table with data needs an online copy instead.
--
-- Monthly partitions must exist for every month a conversation can be created in.
-- robotelos_ensure_event_partitions creates them; run it from a maintenance job at
-- least monthly (see db/README.md). Rows that match no month partition land in the
-- class's DEFAULT partition, which should always be empty: alert when it is not,
-- because a month partition cannot be added while the default partition holds rows
-- for that month.

-- ---- classes and per-account policy ---------------------------------------------

CREATE TABLE IF NOT EXISTS robotelos_retention_classes (
    retention_class text PRIMARY KEY
        CHECK (retention_class ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND length(retention_class) <= 24),
    content_days integer NOT NULL CHECK (content_days > 0),
    segment_cap_months integer NOT NULL DEFAULT 12 CHECK (segment_cap_months > 0)
);

INSERT INTO robotelos_retention_classes (retention_class, content_days) VALUES
    ('content-30d', 30),
    ('content-90d', 90),
    ('content-1y', 365)
ON CONFLICT (retention_class) DO NOTHING;

-- The class an account's new conversations get. Without a row the store's default
-- class applies.
CREATE TABLE IF NOT EXISTS robotelos_account_retention (
    account_id text PRIMARY KEY,
    retention_class text NOT NULL REFERENCES robotelos_retention_classes (retention_class)
);

-- ---- conversations and their home index -------------------------------------------

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM information_schema.columns
                   WHERE table_schema = current_schema() AND table_name = 'robotelos_conversations'
                     AND column_name = 'retention_class') THEN
        ALTER TABLE robotelos_conversations
            ADD COLUMN retention_class text NOT NULL DEFAULT 'content-1y' REFERENCES robotelos_retention_classes (retention_class),
            ADD COLUMN partition_month date NOT NULL DEFAULT (date_trunc('month', now() AT TIME ZONE 'UTC'))::date,
            ADD COLUMN thread_id text,                      -- null: the conversation is its own thread
            ADD COLUMN segment_no integer NOT NULL DEFAULT 1,
            ADD COLUMN segment_ends_at timestamptz NOT NULL DEFAULT now() + interval '12 months',
            ADD COLUMN closed_at timestamptz,
            ADD COLUMN retention_until timestamptz,
            ADD COLUMN legal_hold boolean NOT NULL DEFAULT false;
        -- Rows that existed before keep the month they were created in.
        UPDATE robotelos_conversations
        SET partition_month = (date_trunc('month', created_at AT TIME ZONE 'UTC'))::date,
            segment_ends_at = created_at + interval '12 months';
    END IF;

    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conname = 'robotelos_conversations_placement_key'
                   AND conrelid = 'robotelos_conversations'::regclass) THEN
        ALTER TABLE robotelos_conversations
            ADD CONSTRAINT robotelos_conversations_placement_key UNIQUE (conversation_id, retention_class, partition_month);
    END IF;

    -- The store learns the account from the conversation id (this table is outside
    -- row level security); it learns the placement the same way, in the same lookup.
    IF NOT EXISTS (SELECT FROM information_schema.columns
                   WHERE table_schema = current_schema() AND table_name = 'robotelos_conversation_homes'
                     AND column_name = 'retention_class') THEN
        ALTER TABLE robotelos_conversation_homes
            ADD COLUMN retention_class text,
            ADD COLUMN partition_month date;
        UPDATE robotelos_conversation_homes h
        SET retention_class = c.retention_class, partition_month = c.partition_month
        FROM robotelos_conversations c WHERE c.conversation_id = h.conversation_id;
        ALTER TABLE robotelos_conversation_homes
            ALTER COLUMN retention_class SET NOT NULL,
            ALTER COLUMN partition_month SET NOT NULL;
    END IF;
END
$$;

-- The class and the month decide where the journal rows live, so they never change.
-- Moving a conversation to another class is a rewrite of its rows, not an UPDATE.
CREATE OR REPLACE FUNCTION robotelos_conversations_keep_placement() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.retention_class IS DISTINCT FROM OLD.retention_class
       OR NEW.partition_month IS DISTINCT FROM OLD.partition_month THEN
        RAISE EXCEPTION 'the retention class and partition month of conversation % cannot change', OLD.conversation_id
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS robotelos_conversations_keep_placement ON robotelos_conversations;
CREATE TRIGGER robotelos_conversations_keep_placement
    BEFORE UPDATE ON robotelos_conversations
    FOR EACH ROW EXECUTE FUNCTION robotelos_conversations_keep_placement();

-- ---- partition maintenance ----------------------------------------------------------

-- Row level security on a partition. Queries go through the parent, whose policy applies,
-- and the application roles hold no grant on partitions; the policy here is defence in
-- depth for a direct access by a role that does.
CREATE OR REPLACE FUNCTION robotelos_protect_partition(p_table text) RETURNS void
LANGUAGE plpgsql AS $fn$
BEGIN
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', p_table);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', p_table);
    EXECUTE format('DROP POLICY IF EXISTS account_isolation ON %I', p_table);
    EXECUTE format('CREATE POLICY account_isolation ON %I FOR ALL TO robotelos_app '
                   'USING (account_id = (SELECT NULLIF(current_setting(''robotelos.account_id'', true), ''''))) '
                   'WITH CHECK (account_id = (SELECT NULLIF(current_setting(''robotelos.account_id'', true), '''')))', p_table);
END
$fn$;

REVOKE ALL ON FUNCTION robotelos_protect_partition(text) FROM PUBLIC;

-- Creates the class partition (with a DEFAULT sub-partition) if missing, and one
-- monthly partition for each of p_months months starting at the month of p_from.
-- Safe to run repeatedly. Not granted to the application roles.
CREATE OR REPLACE FUNCTION robotelos_ensure_event_partitions(p_class text, p_from date, p_months integer)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    parent text := 'robotelos_conversation_events_' || replace(p_class, '-', '_');
    first_month date := (date_trunc('month', p_from))::date;
    m date;
    child text;
BEGIN
    IF NOT EXISTS (SELECT FROM robotelos_retention_classes WHERE retention_class = p_class) THEN
        RAISE EXCEPTION 'unknown retention class %', p_class;
    END IF;
    IF to_regclass(parent) IS NULL THEN
        EXECUTE format('CREATE TABLE %I PARTITION OF robotelos_conversation_events FOR VALUES IN (%L) PARTITION BY RANGE (partition_month)',
                       parent, p_class);
        PERFORM robotelos_protect_partition(parent);
        EXECUTE format('CREATE TABLE %I PARTITION OF %I DEFAULT', parent || '_default', parent);
        PERFORM robotelos_protect_partition(parent || '_default');
    END IF;
    FOR i IN 0 .. p_months - 1 LOOP
        m := (first_month + make_interval(months => i))::date;
        child := parent || '_' || to_char(m, 'YYYYMM');
        IF to_regclass(child) IS NULL THEN
            EXECUTE format('CREATE TABLE %I PARTITION OF %I FOR VALUES FROM (%L) TO (%L)',
                           child, parent, m, (m + interval '1 month')::date);
            PERFORM robotelos_protect_partition(child);
        END IF;
    END LOOP;
END
$$;

REVOKE ALL ON FUNCTION robotelos_ensure_event_partitions(text, date, integer) FROM PUBLIC;

-- ---- the partitioned journal --------------------------------------------------------

DO $$
DECLARE
    cls record;
    from_month date;
    months integer;
BEGIN
    IF EXISTS (SELECT FROM pg_partitioned_table WHERE partrelid = 'robotelos_conversation_events'::regclass) THEN
        RETURN; -- already rewritten
    END IF;

    CREATE TEMP TABLE robotelos_conversation_events_copy ON COMMIT DROP AS
        SELECT e.*, c.retention_class, c.partition_month
        FROM robotelos_conversation_events e
        JOIN robotelos_conversations c USING (conversation_id);

    DROP TABLE robotelos_conversation_events;

    CREATE TABLE robotelos_conversation_events (
        conversation_id text NOT NULL,
        seq bigint NOT NULL,
        retention_class text NOT NULL,
        partition_month date NOT NULL,
        account_id text NOT NULL,
        event_id text NOT NULL,
        event_type text NOT NULL,
        state_key text,                      -- null for timeline events
        event json NOT NULL,                 -- the full protocol event
        origin text NOT NULL DEFAULT '',     -- principal that issued the command, empty for server events
        command_id text NOT NULL DEFAULT '',
        created_at timestamptz NOT NULL DEFAULT now(),
        PRIMARY KEY (conversation_id, seq, retention_class, partition_month),
        UNIQUE (conversation_id, event_id, retention_class, partition_month),
        FOREIGN KEY (conversation_id, retention_class, partition_month)
            REFERENCES robotelos_conversations (conversation_id, retention_class, partition_month)
    ) PARTITION BY LIST (retention_class);

    -- The newest event of a state slot, and the tail of the timeline, are found through these.
    CREATE INDEX robotelos_conversation_events_state_idx
        ON robotelos_conversation_events (conversation_id, event_type, state_key, seq DESC)
        WHERE state_key IS NOT NULL;
    CREATE INDEX robotelos_conversation_events_timeline_idx
        ON robotelos_conversation_events (conversation_id, seq DESC)
        WHERE state_key IS NULL;

    -- Partitions for every class, from the oldest conversation to a year ahead.
    from_month := least(
        COALESCE((SELECT min(partition_month) FROM robotelos_conversations), (date_trunc('month', now()))::date),
        (date_trunc('month', now()))::date);
    months := (EXTRACT(YEAR FROM now())::integer - EXTRACT(YEAR FROM from_month)::integer) * 12
              + EXTRACT(MONTH FROM now())::integer - EXTRACT(MONTH FROM from_month)::integer + 13;
    FOR cls IN SELECT retention_class FROM robotelos_retention_classes LOOP
        PERFORM robotelos_ensure_event_partitions(cls.retention_class, from_month, months);
    END LOOP;

    INSERT INTO robotelos_conversation_events
        (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, state_key, event, origin, command_id, created_at)
    SELECT conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, state_key, event, origin, command_id, created_at
    FROM robotelos_conversation_events_copy;
END
$$;

-- ---- privileges and row level security (as in migration 20261113120200) ------------

GRANT SELECT, INSERT ON robotelos_conversation_events TO robotelos_app;
GRANT SELECT ON robotelos_retention_classes TO robotelos_app;
GRANT SELECT ON robotelos_account_retention TO robotelos_app;

ALTER TABLE robotelos_conversation_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_conversation_events FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS account_isolation ON robotelos_conversation_events;
CREATE POLICY account_isolation ON robotelos_conversation_events FOR ALL TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')))
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));

ALTER TABLE robotelos_account_retention ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_account_retention FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS account_isolation ON robotelos_account_retention;
CREATE POLICY account_isolation ON robotelos_account_retention FOR ALL TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')))
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
