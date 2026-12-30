-- What a person is told when a thing begins (robotelos/robotelos#943).
--
--   * robotelos_tellings: one row for each thing whose capability declares that the person is told when it starts (taskplanner.Thing.Tells),
--     such as a reminder. The engine writes the row in the transaction that records the Operation's result, and a model writes none of it.
--   * telling_id is the identity of the thing (account, owner, source, type and the provider's identifier), so the same thing recorded
--     again makes no second row. It is no foreign key into robotelos_things: a telling is kept whether or not things are
--     (engine.Config.KeepThings).
--   * decision is NULL until the time has come. One transaction then decides the row once and makes the run that tells the person, so a
--     restart or a second engine tells nothing twice: TOLD in time, TOLD_LATE found later than the window allows, LOST when the run that
--     made the thing is gone and nobody can be told. ENDED is set with the result of a step that ended the thing before its time: there is
--     nothing to tell.
--   * The row holds no words of the person: what is told is read from the Operation named by run_id and op_key when the time comes.

CREATE TABLE IF NOT EXISTS robotelos_tellings (
    telling_id text PRIMARY KEY CHECK (telling_id ~ '^thing_[0-9a-f]{32}$'),
    account_id text NOT NULL,
    owner_id text NOT NULL CHECK (owner_id <> ''),      -- the principal of the run that made the thing, and the one who is told
    run_id text NOT NULL,
    op_key text NOT NULL,
    due_at timestamptz NOT NULL,
    decision text CHECK (decision IN ('TOLD', 'TOLD_LATE', 'LOST', 'ENDED')),
    notice_run_id text,
    decided_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((decision IS NULL) = (decided_at IS NULL)),
    CHECK (notice_run_id IS NULL OR decision IN ('TOLD', 'TOLD_LATE'))
);

-- The due ones are found by their time.
CREATE INDEX IF NOT EXISTS robotelos_tellings_due ON robotelos_tellings (due_at) WHERE decision IS NULL;

GRANT SELECT, INSERT, UPDATE (decision, notice_run_id, decided_at) ON robotelos_tellings TO robotelos_engine;
GRANT SELECT ON robotelos_tellings TO robotelos_app;

ALTER TABLE robotelos_tellings ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_tellings FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS engine_all ON robotelos_tellings;
CREATE POLICY engine_all ON robotelos_tellings FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_isolation ON robotelos_tellings;
CREATE POLICY account_isolation ON robotelos_tellings FOR SELECT TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
