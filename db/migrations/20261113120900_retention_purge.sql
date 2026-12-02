-- Expiry and purge of conversations (ADR 0004 decisions 1, 5, 8, 9 and 10).
--
--   * robotelos_retention is the only role that may delete journal rows. The
--     application role stays append-only. Like the worker role it works across
--     accounts, and since BYPASSRLS is not inherited through membership it has
--     explicit policies, limited by its grants.
--   * A conversation that has had no event for idle_days of its class is closed
--     (closed_at) and gets retention_until = closed_at + content_days. New activity
--     clears both: the retention clock restarts.
--   * A conversation past retention_until, without a legal hold, is deleted in one
--     transaction and leaves a tombstone. A tombstoned id is never reused.
--
-- This deletes rows. It does not yet destroy encryption keys (the journal is not
-- encrypted yet), so backups and replicas keep the data until they age out.

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_retention') THEN
        BEGIN
            CREATE ROLE robotelos_retention NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
END
$$;

DO $$
BEGIN
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO robotelos_retention', current_schema());
END
$$;

ALTER TABLE robotelos_retention_classes ADD COLUMN IF NOT EXISTS idle_days integer NOT NULL DEFAULT 30 CHECK (idle_days > 0);

-- The time of the last event, to find idle conversations. Rows that existed before
-- take the time of their newest event.
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM information_schema.columns
                   WHERE table_schema = current_schema() AND table_name = 'robotelos_conversations'
                     AND column_name = 'last_event_at') THEN
        ALTER TABLE robotelos_conversations ADD COLUMN last_event_at timestamptz NOT NULL DEFAULT now();
        UPDATE robotelos_conversations c
        SET last_event_at = COALESCE(
            (SELECT max(e.created_at) FROM robotelos_conversation_events e
              WHERE e.conversation_id = c.conversation_id AND e.retention_class = c.retention_class
                AND e.partition_month = c.partition_month),
            c.created_at);
    END IF;
END
$$;

-- Candidates for closing and for purging are found through these.
CREATE INDEX IF NOT EXISTS robotelos_conversations_idle_idx
    ON robotelos_conversations (last_event_at) WHERE closed_at IS NULL AND legal_hold = false;
CREATE INDEX IF NOT EXISTS robotelos_conversations_expiry_idx
    ON robotelos_conversations (retention_until) WHERE retention_until IS NOT NULL AND legal_hold = false;

-- Proof of deletion without the data (ADR 0004 decision 9).
CREATE TABLE IF NOT EXISTS robotelos_purged_conversations (
    conversation_id text PRIMARY KEY,
    account_id text NOT NULL,
    retention_class text NOT NULL,
    purged_at timestamptz NOT NULL DEFAULT now(),
    reason text NOT NULL CHECK (reason IN ('retention_expired', 'erasure_request'))
);

-- A purged conversation id is not reused. The error code is the one a duplicate
-- primary key raises, so the store reports it as an existing conversation.
CREATE OR REPLACE FUNCTION robotelos_conversations_refuse_purged_id() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT FROM robotelos_purged_conversations WHERE conversation_id = NEW.conversation_id) THEN
        RAISE EXCEPTION 'conversation id % was purged and cannot be reused', NEW.conversation_id
            USING ERRCODE = 'unique_violation';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS robotelos_conversations_refuse_purged_id ON robotelos_conversations;
CREATE TRIGGER robotelos_conversations_refuse_purged_id
    BEFORE INSERT ON robotelos_conversations
    FOR EACH ROW EXECUTE FUNCTION robotelos_conversations_refuse_purged_id();

-- What each role may do ----------------------------------------------------------

GRANT SELECT ON robotelos_purged_conversations TO robotelos_app;
GRANT SELECT, INSERT ON robotelos_purged_conversations TO robotelos_retention;

GRANT SELECT ON robotelos_retention_classes TO robotelos_retention;
GRANT SELECT, DELETE ON robotelos_conversations TO robotelos_retention;
GRANT UPDATE (closed_at, retention_until) ON robotelos_conversations TO robotelos_retention;
GRANT SELECT, DELETE ON robotelos_conversation_homes TO robotelos_retention;
GRANT SELECT, DELETE ON robotelos_conversation_events TO robotelos_retention;
GRANT SELECT, DELETE ON robotelos_conversation_members TO robotelos_retention;
GRANT SELECT, DELETE ON robotelos_pending_approvals TO robotelos_retention;
GRANT SELECT, DELETE ON robotelos_command_receipts TO robotelos_retention;
GRANT SELECT, DELETE ON robotelos_agent_turns TO robotelos_retention;

-- Row level security: the application sees its own account's tombstones; the
-- retention role sees every table it is granted, across accounts.
ALTER TABLE robotelos_purged_conversations ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_purged_conversations FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS account_isolation ON robotelos_purged_conversations;
CREATE POLICY account_isolation ON robotelos_purged_conversations FOR SELECT TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'robotelos_conversations',
        'robotelos_conversation_events',
        'robotelos_conversation_members',
        'robotelos_command_receipts',
        'robotelos_pending_approvals',
        'robotelos_agent_turns',
        'robotelos_purged_conversations'
    ]
    LOOP
        EXECUTE format('DROP POLICY IF EXISTS retention_all ON %I', t);
        EXECUTE format('CREATE POLICY retention_all ON %I FOR ALL TO robotelos_retention USING (true) WITH CHECK (true)', t);
    END LOOP;
END
$$;
