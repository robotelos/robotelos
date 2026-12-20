-- Shared readings (epic #592, M7, R2). A reading of a watch whose capability has a shared answer is served from a reading of the same
-- capability and input in its window (runtime/dataplane/engine/share.go). share_lead marks a reading that called the provider and may be
-- copied; shared_from names the reading (run_id/op_key) that a copy took its result from. A copy is never copied.
ALTER TABLE robotelos_engine_operations
    ADD COLUMN IF NOT EXISTS share_lead boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS shared_from text;

DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'robotelos_engine_operations_shared_once') THEN
        ALTER TABLE robotelos_engine_operations ADD CONSTRAINT robotelos_engine_operations_shared_once CHECK (NOT (share_lead AND shared_from IS NOT NULL));
    END IF;
END $$;

-- The readings that a watch of the same input may copy or wait for.
CREATE INDEX IF NOT EXISTS robotelos_engine_operations_shared ON robotelos_engine_operations (capability, requested_digest, updated_at)
    WHERE share_lead;
