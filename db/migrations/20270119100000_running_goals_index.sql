-- The search for the next run looked at every run that ever ended (robotelos/robotelos#1057). This index holds only the running ones, so the time
-- of the search does not grow with the age of the installation (runtime/dataplane/engine/engine.go, claim). It is over run_id and not over
-- wake_at, because an indexed wake_at would be written to the index with every claim. An engine works without it, only slower.
CREATE INDEX IF NOT EXISTS robotelos_engine_runs_running ON robotelos_engine_runs (run_id) WHERE status = 'RUNNING';
