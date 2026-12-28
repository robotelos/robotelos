-- A standing goal may fall due by the calendar instead of a fixed period (robotelos/robotelos#780): at a local time of day, on some
-- days of the week, in a named time zone, so that "every weekday at 07:00 in Berlin" stays at 07:00 across a change of daylight saving
-- time. Exactly one of every_seconds and calendar is set. The engine computes each next slot from the calendar (engine/calendar.go).

ALTER TABLE robotelos_standing_goals ALTER COLUMN every_seconds DROP NOT NULL;
ALTER TABLE robotelos_standing_goals ADD COLUMN IF NOT EXISTS calendar jsonb;
ALTER TABLE robotelos_standing_goals DROP CONSTRAINT IF EXISTS standing_one_schedule;
ALTER TABLE robotelos_standing_goals ADD CONSTRAINT standing_one_schedule CHECK ((every_seconds IS NULL) <> (calendar IS NULL));
