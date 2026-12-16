-- robotelos:online
-- Preserve the existing global uniqueness rule for conversation receipts.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS robotelos_command_receipts_conversation_idempotency_idx
    ON robotelos_command_receipts (sender, conversation_id, command_id)
    WHERE conversation_id <> '';
