-- What a standing goal told (ADR 0056 decision 5, robotelos/robotelos#785).
--
--   * robotelos_standing_told: one row for each entry of a list output that a round of the standing goal told the person, by a hash of
--     the values that make the entry the same (taskplanner.News). A later round leaves out an entry whose hash is here, so the same item is
--     never told twice; an entry whose values changed has another hash and is told again. The engine writes the rows in the transaction
--     that completes the round, after its report was posted, from the facts the round recorded; the model writes none of it.
--   * Rows are never deleted: they go with nothing but their standing goal, which is never deleted either.

CREATE TABLE IF NOT EXISTS robotelos_standing_told (
    account_id text NOT NULL,
    standing_id text NOT NULL REFERENCES robotelos_standing_goals (standing_id),
    entry_key text NOT NULL CHECK (entry_key ~ '^[0-9a-f]{64}$'),   -- sha256 of the capability, the output and the entry's values
    run_id text NOT NULL,                                          -- the round that told it first
    told_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (standing_id, entry_key)
);

GRANT SELECT, INSERT ON robotelos_standing_told TO robotelos_engine;
GRANT SELECT ON robotelos_standing_told TO robotelos_app;

ALTER TABLE robotelos_standing_told ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_standing_told FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS engine_all ON robotelos_standing_told;
CREATE POLICY engine_all ON robotelos_standing_told FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_isolation ON robotelos_standing_told;
CREATE POLICY account_isolation ON robotelos_standing_told FOR SELECT TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));

-- A round is found by its run when it reports and when it completes (engine.roundOf), and so is who reads along (capabilities.AloneWith).
CREATE INDEX IF NOT EXISTS robotelos_standing_slots_run ON robotelos_standing_slots (run_id) WHERE run_id IS NOT NULL;
