-- Waits of a run (ADR 0002; docs/architecture/goal-planner-behavior-plan.md, slice 3).
--
-- A run that cannot go on without the person does not keep a worker busy: it ends with a wait,
-- and the person's next message resolves it. The first kind is INPUT, a question about a value
-- that the request did not give. APPROVAL and TIMER are added with their scenarios.
--
--   request     the person's original request, so that the answer can be planned with it.
--   payload     what was asked, as the narrator was told (the asks).
--   asked       how often the person has been asked in this chain of questions; the limit
--               (taskplanner.NextInteraction) stops it from going on for ever.
--   expires_at  a question that is not answered in time lapses; the next message is a new request.
--
-- The engine opens a wait in the decision that completes the run. The application closes it, in
-- the transaction that submits the run which carries the answer, so that one answer cannot be
-- taken twice.

CREATE TABLE IF NOT EXISTS robotelos_engine_waits (
    wait_id text PRIMARY KEY,
    account_id text NOT NULL,
    conversation_id text NOT NULL,
    run_id text NOT NULL REFERENCES robotelos_engine_runs (run_id),
    kind text NOT NULL CHECK (kind IN ('INPUT')),
    status text NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'RESOLVED', 'EXPIRED', 'CANCELLED')),
    request text NOT NULL,
    payload json NOT NULL,
    asked integer NOT NULL CHECK (asked >= 1),
    resolution text NOT NULL DEFAULT '',
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- A conversation asks one question at a time.
CREATE UNIQUE INDEX IF NOT EXISTS robotelos_engine_waits_one_open_input
    ON robotelos_engine_waits (conversation_id) WHERE status = 'OPEN' AND kind = 'INPUT';

GRANT SELECT, INSERT, UPDATE ON robotelos_engine_waits TO robotelos_engine;
GRANT SELECT, UPDATE ON robotelos_engine_waits TO robotelos_app;

ALTER TABLE robotelos_engine_waits ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_engine_waits FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS engine_all ON robotelos_engine_waits;
CREATE POLICY engine_all ON robotelos_engine_waits FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);

DROP POLICY IF EXISTS account_isolation ON robotelos_engine_waits;
CREATE POLICY account_isolation ON robotelos_engine_waits FOR ALL TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')))
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
