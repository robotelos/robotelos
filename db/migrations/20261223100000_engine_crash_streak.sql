-- Quarantine of a run that kills the engines that take it (epic #592, M7, R3). A claim that finds the lease of the claim before it still
-- set adds one; a release (the run was given back) sets it to zero. From DefaultMaxCrashes the engine only tells the person and pauses the
-- run; from twice that the run is not claimed at all (runtime/dataplane/engine/quarantine.go). An operator resets it to take the run up again.
ALTER TABLE robotelos_engine_runs ADD COLUMN IF NOT EXISTS crash_streak integer NOT NULL DEFAULT 0;

DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'robotelos_engine_runs_crash_streak') THEN
        ALTER TABLE robotelos_engine_runs ADD CONSTRAINT robotelos_engine_runs_crash_streak CHECK (crash_streak >= 0);
    END IF;
END $$;
