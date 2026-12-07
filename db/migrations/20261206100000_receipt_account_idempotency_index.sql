-- robotelos:online
-- Build the replacement account-scoped key without blocking receipt inserts.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS robotelos_command_receipts_account_idempotency_idx
    ON robotelos_command_receipts (account_id, sender, conversation_id, command_id);
