-- Roles and row level security for the conversation tables.
--
-- Roles are cluster-wide, so they are created only if missing. They cannot log in:
-- a deployment creates login roles and makes them members, for example
--   CREATE ROLE svc_gateway LOGIN PASSWORD '...' IN ROLE robotelos_app;
--   CREATE ROLE svc_engine  LOGIN PASSWORD '...' IN ROLE robotelos_worker;
--
--   robotelos_app     works for one account at a time. It is not the table owner and
--                  has no BYPASSRLS, so the policies below always apply to it.
--   robotelos_worker  claims queued work across accounts. It may bypass row level
--                  security, so its grants are limited to the queue table
--                  (migration 20261113120300). It never touches conversation data.

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_app') THEN
        BEGIN
            CREATE ROLE robotelos_app NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_worker') THEN
        BEGIN
            CREATE ROLE robotelos_worker NOLOGIN NOSUPERUSER BYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
END
$$;

-- The tables live in whatever schema the migrations run in (public in a normal
-- deployment, a private one in tests).
DO $$
BEGIN
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO robotelos_app, robotelos_worker', current_schema());
END
$$;

-- What each role may do. The journal and the receipts are append-only for the
-- application: it can insert and read them, never change or delete a row.
-- The processes check at startup that the schema is new enough.
-- (The version table belongs to the runner; it is absent when the SQL is applied by hand.)
DO $$
BEGIN
    IF to_regclass('robotelos_schema_migrations') IS NOT NULL THEN
        GRANT SELECT ON robotelos_schema_migrations TO robotelos_app, robotelos_worker;
    END IF;
END
$$;

GRANT SELECT, INSERT, UPDATE ON robotelos_conversations TO robotelos_app;
GRANT SELECT, INSERT ON robotelos_conversation_homes TO robotelos_app;
GRANT SELECT, INSERT ON robotelos_conversation_events TO robotelos_app;
GRANT SELECT, INSERT, UPDATE ON robotelos_conversation_members TO robotelos_app;
GRANT SELECT, INSERT ON robotelos_command_receipts TO robotelos_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON robotelos_pending_approvals TO robotelos_app;

-- Row level security. FORCE makes the policies apply to the table owner as well.
-- The tenant is the transaction-local setting robotelos.account_id, set by the store
-- with set_config(..., true). NULLIF turns the empty string (what an unset custom
-- setting reads as after it was once set) into NULL, and a missing or empty tenant
-- matches no row: the policies fail closed. The sub-select lets PostgreSQL
-- evaluate the setting once per statement instead of once per row.
DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'robotelos_conversations',
        'robotelos_conversation_events',
        'robotelos_conversation_members',
        'robotelos_command_receipts',
        'robotelos_pending_approvals'
    ]
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('DROP POLICY IF EXISTS account_isolation ON %I', t);
        EXECUTE format(
            'CREATE POLICY account_isolation ON %I FOR ALL TO robotelos_app '
            'USING (account_id = (SELECT NULLIF(current_setting(''robotelos.account_id'', true), ''''))) '
            'WITH CHECK (account_id = (SELECT NULLIF(current_setting(''robotelos.account_id'', true), '''')))',
            t);
    END LOOP;
END
$$;
