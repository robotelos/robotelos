-- The limit state the data plane refuses on (ADR 0041, slice S6, Q13).
--
--   * The fleet agent copies the control plane's state here, whole, in one transaction: the accounts that may not spend and the
--     members who used up their budget, and the time the control plane computed it. The data plane never asks the meter.
--   * Only robotelos_usage_reader (the fleet agent, which already reports usage) writes these tables.
--   * The tables list members of every account, so the platform roles get no right on them: they read a snapshot through a
--     definer function, which is the only way a process that serves many accounts sees the whole state. The tables enable row
--     level security without forcing it, so that the function's owner reads them; no other role has a policy.

CREATE TABLE IF NOT EXISTS robotelos_usage_limits (
    account_id text PRIMARY KEY,
    -- reason is empty when only members are blocked.
    reason text NOT NULL DEFAULT '' CHECK (reason IN ('', 'suspended')),
    blocked_members text[] NOT NULL DEFAULT '{}'
);

CREATE TABLE IF NOT EXISTS robotelos_usage_limits_state (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    computed_at timestamptz NOT NULL
);

GRANT SELECT, INSERT, UPDATE, DELETE ON robotelos_usage_limits, robotelos_usage_limits_state TO robotelos_usage_reader;

ALTER TABLE robotelos_usage_limits ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_usage_limits_state ENABLE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS usage_reader ON robotelos_usage_limits;
CREATE POLICY usage_reader ON robotelos_usage_limits FOR ALL TO robotelos_usage_reader USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS usage_reader ON robotelos_usage_limits_state;
CREATE POLICY usage_reader ON robotelos_usage_limits_state FOR ALL TO robotelos_usage_reader USING (true) WITH CHECK (true);

-- One row per limit, plus the time on every row; no row at all means no state has arrived yet. A state without limits is one row
-- with no account.
CREATE OR REPLACE FUNCTION robotelos_usage_limits_snapshot()
    RETURNS TABLE (computed_at timestamptz, account_id text, reason text, blocked_members text[])
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT
AS $$
    SELECT s.computed_at, l.account_id, l.reason, l.blocked_members
      FROM robotelos_usage_limits_state s LEFT JOIN robotelos_usage_limits l ON true
     ORDER BY l.account_id
$$;
REVOKE ALL ON FUNCTION robotelos_usage_limits_snapshot() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION robotelos_usage_limits_snapshot() TO robotelos_app, robotelos_engine, robotelos_usage_reader;
