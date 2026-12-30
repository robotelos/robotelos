-- Jitter for standing goals (robotelos/robotelos#827, ADR 0052 decision 10, after Temporal's schedule jitter): the run of a slot starts
-- up to jitter_seconds after the slot was decided, by an offset derived from the slot, so that rounds of many goals that fall due at the
-- same minute do not all start at once. The decision itself stays exactly once and on time. Zero means no jitter.

ALTER TABLE robotelos_standing_goals ADD COLUMN IF NOT EXISTS jitter_seconds integer NOT NULL DEFAULT 0;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'standing_jitter') THEN
        ALTER TABLE robotelos_standing_goals ADD CONSTRAINT standing_jitter CHECK (jitter_seconds BETWEEN 0 AND 3600);
    END IF;
END $$;
