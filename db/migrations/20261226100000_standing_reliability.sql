-- Reliable standing goals (robotelos/robotelos#824, ADR 0052 decision 10), after Temporal's schedule policies:
--
--   * catch_up_window_seconds: a slot that is found later than this after its due time is not made but skipped as SKIPPED_LATE, and
--     the person is told once per streak. Zero means no window: a late slot is made however late.
--   * A standing goal also pauses after a failed round (end_reason 'failure'); that needs no column, only the decision below.

ALTER TABLE robotelos_standing_goals ADD COLUMN IF NOT EXISTS catch_up_window_seconds integer NOT NULL DEFAULT 0;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'standing_catch_up_window') THEN
        ALTER TABLE robotelos_standing_goals ADD CONSTRAINT standing_catch_up_window
            CHECK (catch_up_window_seconds BETWEEN 0 AND 34560000);
    END IF;
END $$;

ALTER TABLE robotelos_standing_slots DROP CONSTRAINT IF EXISTS robotelos_standing_slots_decision_check;
ALTER TABLE robotelos_standing_slots ADD CONSTRAINT robotelos_standing_slots_decision_check
    CHECK (decision IN ('SPAWNED', 'SKIPPED_CATCHUP', 'SKIPPED_OVERLAP', 'SKIPPED_FULL', 'SKIPPED_BUDGET', 'SKIPPED_LATE', 'SKIPPED_FAILED'));
