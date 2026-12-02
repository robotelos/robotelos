-- Commands to a run (ADR 0002; docs/architecture/goal-planner-behavior-plan.md, slice 2).
--
-- The person can ask to stop what is being worked on. The application does not change a run: it
-- records the wish as a command, and the engine, which owns the progress of the run, decides what
-- it means (abandon the goal, cancel what was never sent, settle what may have taken effect).
-- The id of a command is made from the message that asked, so a delivery that is repeated names
-- the same command.
--
-- A run can now end as CANCELLED, and an operation that was never sent can be CANCELLED. What
-- may have been sent is never cancelled: its outcome is settled by evidence, as before.

ALTER TABLE robotelos_engine_runs DROP CONSTRAINT IF EXISTS robotelos_engine_runs_status_check;
ALTER TABLE robotelos_engine_runs ADD CONSTRAINT robotelos_engine_runs_status_check
    CHECK (status IN ('RUNNING', 'COMPLETED', 'PAUSED', 'CANCELLED'));

ALTER TABLE robotelos_engine_operations DROP CONSTRAINT IF EXISTS robotelos_engine_operations_state_check;
ALTER TABLE robotelos_engine_operations ADD CONSTRAINT robotelos_engine_operations_state_check
    CHECK (state IN ('AUTHORIZED', 'DISPATCHING', 'SUCCEEDED', 'FAILED', 'UNKNOWN', 'CANCELLED'));

CREATE TABLE IF NOT EXISTS robotelos_engine_commands (
    command_id text PRIMARY KEY,
    account_id text NOT NULL,
    conversation_id text NOT NULL,
    run_id text NOT NULL REFERENCES robotelos_engine_runs (run_id),
    kind text NOT NULL CHECK (kind IN ('ABANDON')),
    reason text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'APPLIED', 'REJECTED')),
    outcome text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- The claim of a run looks for commands that wait for it.
CREATE INDEX IF NOT EXISTS robotelos_engine_commands_pending ON robotelos_engine_commands (run_id) WHERE status = 'PENDING';

GRANT SELECT, UPDATE ON robotelos_engine_commands TO robotelos_engine;
GRANT SELECT, INSERT ON robotelos_engine_commands TO robotelos_app;

ALTER TABLE robotelos_engine_commands ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_engine_commands FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS engine_all ON robotelos_engine_commands;
CREATE POLICY engine_all ON robotelos_engine_commands FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);

DROP POLICY IF EXISTS account_isolation ON robotelos_engine_commands;
CREATE POLICY account_isolation ON robotelos_engine_commands FOR ALL TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')))
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
