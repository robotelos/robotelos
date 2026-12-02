-- The inspection of a conversation counts the operations of its runs by capability and state, so a
-- test can show that something was never sent (the ride that was not booked) from the ledger and not
-- from what the agent said. The application role gets the columns that say which capability was used
-- and how it ended, and no others: never an input, a result or an error. Rows are those of its own
-- account.

GRANT SELECT (run_id, op_key, account_id, kind, capability, state) ON robotelos_engine_operations TO robotelos_app;

DROP POLICY IF EXISTS account_isolation ON robotelos_engine_operations;
CREATE POLICY account_isolation ON robotelos_engine_operations FOR SELECT TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
