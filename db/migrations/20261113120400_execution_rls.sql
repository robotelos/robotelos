-- Row level security for the execution tables (executions, their events and the
-- dispatch outbox), and the split of duties between the two application roles.
--
--   robotelos_app     admits and reads executions of ONE account. The policy below binds
--                  it to the account named by the transaction-local setting
--                  robotelos.account_id, exactly as for the conversation tables.
--   robotelos_worker  claims dispatches across accounts and records their receipts. It
--                  bypasses row level security, so its grants are limited to what
--                  claiming and finishing need: it cannot create an execution.
--
-- FORCE is not used here (unlike the conversation tables): the table owner, which
-- is the migration role and the single-connection dev setup, keeps working. The
-- roles the services run as are never the owner.

GRANT SELECT, INSERT ON robotelos_executions, robotelos_execution_events, robotelos_dispatch_outbox TO robotelos_app;
GRANT SELECT, UPDATE ON robotelos_executions TO robotelos_worker;
GRANT SELECT, INSERT ON robotelos_execution_events TO robotelos_worker;
GRANT SELECT, UPDATE ON robotelos_dispatch_outbox TO robotelos_worker;

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['robotelos_executions', 'robotelos_execution_events', 'robotelos_dispatch_outbox']
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('DROP POLICY IF EXISTS tenant_isolation ON %I', t);
        EXECUTE format(
            'CREATE POLICY tenant_isolation ON %I FOR ALL TO robotelos_app '
            'USING (tenant_id = (SELECT NULLIF(current_setting(''robotelos.account_id'', true), ''''))) '
            'WITH CHECK (tenant_id = (SELECT NULLIF(current_setting(''robotelos.account_id'', true), '''')))',
            t);
    END LOOP;
END
$$;
