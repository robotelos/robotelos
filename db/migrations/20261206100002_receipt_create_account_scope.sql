-- Create commands have no conversation_id, so their idempotency key is
-- scoped by account as well as subject. The partial unique index from the
-- preceding online migration keeps existing conversation-scoped uniqueness.
-- Keep the exclusive lock window to the metadata-only primary-key swap. If a
-- long transaction prevents the swap, fail this migration and retry later.
SET LOCAL lock_timeout = '2s';
LOCK TABLE robotelos_command_receipts IN ACCESS EXCLUSIVE MODE;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_index i
        WHERE i.indexrelid = to_regclass('robotelos_command_receipts_account_idempotency_idx')
          AND i.indrelid = 'robotelos_command_receipts'::regclass
          AND i.indisunique AND i.indisvalid AND i.indisready
          AND i.indpred IS NULL
          AND i.indnkeyatts = 4
          AND pg_get_indexdef(i.indexrelid, 1, false) = 'account_id'
          AND pg_get_indexdef(i.indexrelid, 2, false) = 'sender'
          AND pg_get_indexdef(i.indexrelid, 3, false) = 'conversation_id'
          AND pg_get_indexdef(i.indexrelid, 4, false) = 'command_id'
    ) THEN
        RAISE EXCEPTION 'account receipt index is missing, invalid, or has the wrong definition; repair it with DROP INDEX CONCURRENTLY and CREATE UNIQUE INDEX CONCURRENTLY before retrying this migration';
    END IF;

    IF NOT EXISTS (
        SELECT 1
        FROM pg_index i
        WHERE i.indexrelid = to_regclass('robotelos_command_receipts_conversation_idempotency_idx')
          AND i.indrelid = 'robotelos_command_receipts'::regclass
          AND i.indisunique AND i.indisvalid AND i.indisready
          AND i.indpred IS NOT NULL
          AND pg_get_expr(i.indpred, i.indrelid) = '(conversation_id <> ''''::text)'
          AND i.indnkeyatts = 3
          AND pg_get_indexdef(i.indexrelid, 1, false) = 'sender'
          AND pg_get_indexdef(i.indexrelid, 2, false) = 'conversation_id'
          AND pg_get_indexdef(i.indexrelid, 3, false) = 'command_id'
    ) THEN
        RAISE EXCEPTION 'conversation receipt index is missing, invalid, or has the wrong definition; repair it with DROP INDEX CONCURRENTLY and CREATE UNIQUE INDEX CONCURRENTLY before retrying this migration';
    END IF;
END $$;

ALTER TABLE robotelos_command_receipts
    DROP CONSTRAINT robotelos_command_receipts_pkey;

ALTER TABLE robotelos_command_receipts
    ADD CONSTRAINT robotelos_command_receipts_pkey
    PRIMARY KEY USING INDEX robotelos_command_receipts_account_idempotency_idx;
