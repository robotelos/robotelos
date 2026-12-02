-- Reminders: the first domain capability of the planner (docs/architecture/engine-and-harness.md).
--
-- A reminder is created by the engine on behalf of an account when a plan calls reminder.create.
-- The idempotency key is the Operation's, so a repeated attempt after a crash or an unknown outcome
-- finds the reminder that exists instead of creating a second one. The engine works across accounts
-- as robotelos_engine with explicit policies; the application only reads the reminders of its own
-- account. Nothing changes or deletes a reminder here: that is a later capability.

CREATE TABLE IF NOT EXISTS robotelos_reminders (
    reminder_id text PRIMARY KEY,
    account_id text NOT NULL,
    idempotency_key text NOT NULL UNIQUE,
    text text NOT NULL CHECK (char_length(text) BETWEEN 1 AND 200),
    remind_at timestamptz NOT NULL,
    zone text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS robotelos_reminders_due ON robotelos_reminders (remind_at);

GRANT SELECT, INSERT ON robotelos_reminders TO robotelos_engine;
GRANT SELECT ON robotelos_reminders TO robotelos_app;

ALTER TABLE robotelos_reminders ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_reminders FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS engine_all ON robotelos_reminders;
CREATE POLICY engine_all ON robotelos_reminders FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);

DROP POLICY IF EXISTS account_isolation ON robotelos_reminders;
CREATE POLICY account_isolation ON robotelos_reminders FOR SELECT TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
