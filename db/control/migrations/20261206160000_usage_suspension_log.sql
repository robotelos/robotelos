-- Who suspended an account, who lifted it, and when (ADR 0038, review of 2026-12-06). usage_suspensions holds the state in force and
-- loses a row when the suspension is lifted; this log keeps the history. Append-only: the control role inserts and reads, and no
-- one updates or deletes a row. Forward-only and additive.

CREATE TABLE IF NOT EXISTS usage_suspension_log (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id uuid NOT NULL,
    suspended boolean NOT NULL,
    reason text NOT NULL DEFAULT '',
    actor uuid,
    at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS usage_suspension_log_account ON usage_suspension_log (account_id, at);

GRANT SELECT, INSERT ON usage_suspension_log TO robotelos_control;
ALTER TABLE usage_suspension_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_suspension_log FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS control_read ON usage_suspension_log;
CREATE POLICY control_read ON usage_suspension_log FOR SELECT TO robotelos_control USING (true);
DROP POLICY IF EXISTS control_insert ON usage_suspension_log;
CREATE POLICY control_insert ON usage_suspension_log FOR INSERT TO robotelos_control WITH CHECK (true);
