-- Event-triggered standing goals (robotelos/robotelos#836, ADR 0052 decisions 7 and 8): a standing goal falls due by a period, by the
-- calendar, or by observations of keys it names.
--
--   * trigger_keys: the observation keys of a standing goal that events start. Exactly one of every_seconds, calendar and trigger_keys
--     is set. An observation of such a key within the horizon decides one slot; the slot names the key and the version of the event, and
--     that pair is unique per standing goal, so a duplicate event starts nothing.
--   * max_per_period, limit_period_seconds: the firing limit. At most max_per_period slots of an event-triggered goal make a run within
--     any limit_period_seconds; an event beyond is a slot SKIPPED_LIMIT, told once per streak. Default 4 a day; 96 is the platform maximum.
--   * next_slot_at of an event-triggered goal is its end, so that the schedule pass ends it when the horizon passes.

ALTER TABLE robotelos_standing_goals ADD COLUMN IF NOT EXISTS trigger_keys text[];
ALTER TABLE robotelos_standing_goals ADD COLUMN IF NOT EXISTS max_per_period integer NOT NULL DEFAULT 4;
ALTER TABLE robotelos_standing_goals ADD COLUMN IF NOT EXISTS limit_period_seconds integer NOT NULL DEFAULT 86400;

ALTER TABLE robotelos_standing_goals DROP CONSTRAINT IF EXISTS standing_one_schedule;
ALTER TABLE robotelos_standing_goals ADD CONSTRAINT standing_one_schedule CHECK (num_nonnulls(every_seconds, calendar, trigger_keys) = 1);

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'standing_trigger_keys') THEN
        ALTER TABLE robotelos_standing_goals ADD CONSTRAINT standing_trigger_keys
            CHECK (trigger_keys IS NULL OR cardinality(trigger_keys) BETWEEN 1 AND 8);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'standing_firing_limit') THEN
        ALTER TABLE robotelos_standing_goals ADD CONSTRAINT standing_firing_limit
            CHECK (max_per_period BETWEEN 1 AND 96 AND limit_period_seconds BETWEEN 60 AND 34560000);
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS robotelos_standing_goals_trigger ON robotelos_standing_goals USING gin (trigger_keys) WHERE status = 'ACTIVE';

ALTER TABLE robotelos_standing_slots ADD COLUMN IF NOT EXISTS event_key text;
ALTER TABLE robotelos_standing_slots ADD COLUMN IF NOT EXISTS event_version bigint;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'standing_slot_event') THEN
        ALTER TABLE robotelos_standing_slots ADD CONSTRAINT standing_slot_event CHECK ((event_key IS NULL) = (event_version IS NULL));
    END IF;
END $$;

CREATE UNIQUE INDEX IF NOT EXISTS robotelos_standing_slots_event ON robotelos_standing_slots (standing_id, event_key, event_version)
    WHERE event_key IS NOT NULL;

ALTER TABLE robotelos_standing_slots DROP CONSTRAINT IF EXISTS robotelos_standing_slots_decision_check;
ALTER TABLE robotelos_standing_slots ADD CONSTRAINT robotelos_standing_slots_decision_check
    CHECK (decision IN ('SPAWNED', 'SKIPPED_CATCHUP', 'SKIPPED_OVERLAP', 'SKIPPED_FULL', 'SKIPPED_BUDGET', 'SKIPPED_LATE', 'SKIPPED_FAILED',
                        'SKIPPED_LIMIT'));
