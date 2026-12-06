-- A platform suspension is its own record (ADR 0038, review of 2026-12-06). It used to sit on usage_allowances, so removing the
-- allowance row (a plan takes the allowance over) removed the suspension with it, and an account on a plan could not be suspended.
-- Forward-only and additive: the old columns stay and are no longer read.

CREATE TABLE IF NOT EXISTS usage_suspensions (
    account_id uuid PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    reason text NOT NULL CHECK (reason <> ''),
    suspended_at timestamptz NOT NULL DEFAULT now(),
    updated_by uuid
);

INSERT INTO usage_suspensions (account_id, reason, suspended_at, updated_by)
    SELECT account_id, suspended_reason, coalesce(suspended_at, updated_at), updated_by FROM usage_allowances
     WHERE suspended AND suspended_reason <> ''
ON CONFLICT DO NOTHING;

GRANT SELECT, INSERT, UPDATE, DELETE ON usage_suspensions TO robotelos_control;
ALTER TABLE usage_suspensions ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_suspensions FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS control_all ON usage_suspensions;
CREATE POLICY control_all ON usage_suspensions FOR ALL TO robotelos_control USING (true) WITH CHECK (true);
