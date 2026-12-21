-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Since when an activation is closing (issue #533, slice P3). An assistant that cannot be proven gone stays "closing". The question
-- "since when?" needs the time of that change. created_at is the time of the request and says nothing about it: an activation that
-- was active for an hour and has just begun to close is not an hour old in the sense that matters.
--
--   closing_at  set by a trigger of the database when the state becomes "closing", and by nothing else.
--
-- A trigger and not Go code: two statements write "closing" (the controller of the call and the sweep take-over repeats it), and a
-- process of an older version writes a correct time too. Nobody gets a right to write the column, and a value that is given is
-- replaced, so a privileged login cannot forge it either.
--
-- No backfill. No process writes these tables yet, and forced row-level security would hide the rows from an owner that is no
-- superuser. A row that was closing before this migration has no time. Readers use COALESCE(closing_at, created_at): too old, never
-- too young.

ALTER TABLE robotelos_participations ADD COLUMN IF NOT EXISTS closing_at timestamptz;

-- It reads no table. A new activation is reserved, so its time is empty whatever was given. Every update keeps the old value, except
-- the one that makes the state "closing": that one sets the time from the clock of the database. So a repeat, a postponed check, a
-- write-off and the end of the activation do not move it.
CREATE OR REPLACE FUNCTION robotelos_participations_closing_since() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.closing_at := NULL;
    ELSIF NEW.state = 'closing' AND OLD.state IS DISTINCT FROM 'closing' THEN
        NEW.closing_at := clock_timestamp();
    ELSE
        NEW.closing_at := OLD.closing_at;
    END IF;
    RETURN NEW;
END
$$;

DO $$
BEGIN
    EXECUTE format('ALTER FUNCTION robotelos_participations_closing_since() SET search_path = %I, pg_temp', current_schema());
END
$$;

DROP TRIGGER IF EXISTS robotelos_participations_closing_since ON robotelos_participations;
CREATE TRIGGER robotelos_participations_closing_since BEFORE INSERT OR UPDATE ON robotelos_participations
    FOR EACH ROW EXECUTE FUNCTION robotelos_participations_closing_since();

-- Rights --------------------------------------------------------------------------------------------------------------------------

-- The sweeper and the operator read the time. Nobody gets a right to write it by name: the controller has no UPDATE of the column.
GRANT SELECT (closing_at) ON robotelos_participations TO robotelos_participation_sweeper, robotelos_participation_operator;
