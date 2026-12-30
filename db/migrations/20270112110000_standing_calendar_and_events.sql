-- A standing goal whose rounds fall due by a period or a calendar and also by events (ADR 0056 decision 5, robotelos/robotelos#785): the
-- weekly view runs on Sunday evening, and a new letter in a shared folder brings a round forward. The keys keep their meaning (an event
-- makes a slot, keyed by its key and version, within the firing limit); what changes is that they may stand beside a period or a calendar.
-- A goal still has at most one of a period and a calendar, and at least one of a period, a calendar and keys.

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'standing_one_time') THEN
        ALTER TABLE robotelos_standing_goals ADD CONSTRAINT standing_one_time
            CHECK (num_nonnulls(every_seconds, calendar) <= 1 AND num_nonnulls(every_seconds, calendar, trigger_keys) >= 1);
    END IF;
END $$;

ALTER TABLE robotelos_standing_goals DROP CONSTRAINT IF EXISTS standing_one_schedule;
