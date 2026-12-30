-- Observations: what the world said about a key (a booking, a stock level, a permit), with a version and where it came from.
-- An observation wakes the runs whose watch names its key; it never carries a decision. A run decides from a read of a capability.

CREATE TABLE IF NOT EXISTS robotelos_observations (
    account_id text NOT NULL,
    key text NOT NULL CHECK (length(key) BETWEEN 1 AND 200),
    version bigint NOT NULL CHECK (version >= 0),   -- the source's own order: an event with a version not above this one changes nothing
    value json NOT NULL DEFAULT '{}',               -- kept as a record; it is never given to a model or a step
    source text NOT NULL DEFAULT '',                -- who reported it: a provider and a channel, as the ingress names them
    observed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, key)
);

GRANT SELECT, INSERT, UPDATE ON robotelos_observations TO robotelos_engine;
GRANT SELECT ON robotelos_observations TO robotelos_app;

ALTER TABLE robotelos_observations ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_observations FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS engine_all ON robotelos_observations;
CREATE POLICY engine_all ON robotelos_observations FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_isolation ON robotelos_observations;
CREATE POLICY account_isolation ON robotelos_observations FOR SELECT TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));

-- The watch set of a run: every key that a step of its plan watches. Derived from the plan by the database, whoever writes the plan,
-- so an event finds the runs that care with one indexed lookup.
ALTER TABLE robotelos_engine_runs ADD COLUMN IF NOT EXISTS watch_keys text[] NOT NULL DEFAULT '{}';

CREATE OR REPLACE FUNCTION robotelos_run_watch_keys() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.plan IS NULL THEN
        NEW.watch_keys := '{}';
    ELSE
        NEW.watch_keys := COALESCE(ARRAY(SELECT jsonb_array_elements_text(jsonb_path_query_array(NEW.plan::jsonb, '$.steps[*].watch.keys[*]'))), '{}');
    END IF;
    RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS robotelos_run_watch_keys ON robotelos_engine_runs;
CREATE TRIGGER robotelos_run_watch_keys BEFORE INSERT OR UPDATE OF plan ON robotelos_engine_runs
    FOR EACH ROW EXECUTE FUNCTION robotelos_run_watch_keys();

CREATE INDEX IF NOT EXISTS robotelos_engine_runs_watch_keys ON robotelos_engine_runs USING gin (watch_keys) WHERE status = 'RUNNING';
