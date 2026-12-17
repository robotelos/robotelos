-- The limit state the data plane refuses on (ADR 0041, slice S6, Q13).
--
--   * The usage role computes, for the whole platform, which accounts are suspended and which members used up their budget, and
--     replaces this table with it in one transaction. usage_limit_meta says when. The data plane never reads the meter.
--   * A fleet reads the rows of the accounts it was granted and the time of the state, and writes nothing.

CREATE TABLE IF NOT EXISTS usage_limit_state (
    account_id uuid PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    -- reason is empty when only members are blocked.
    reason text NOT NULL DEFAULT '' CHECK (reason IN ('', 'suspended')),
    blocked_members text[] NOT NULL DEFAULT '{}'
);

CREATE TABLE IF NOT EXISTS usage_limit_meta (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    computed_at timestamptz NOT NULL
);

GRANT SELECT, INSERT, UPDATE, DELETE ON usage_limit_state, usage_limit_meta TO robotelos_control;
GRANT SELECT ON usage_limit_state, usage_limit_meta TO robotelos_fleet;

ALTER TABLE usage_limit_state ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_limit_state FORCE ROW LEVEL SECURITY;
ALTER TABLE usage_limit_meta ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_limit_meta FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS control_all ON usage_limit_state;
CREATE POLICY control_all ON usage_limit_state FOR ALL TO robotelos_control USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS fleet_granted ON usage_limit_state;
CREATE POLICY fleet_granted ON usage_limit_state FOR SELECT TO robotelos_fleet
    USING (EXISTS (SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = (SELECT robotelos_fleet_id()) AND g.account_id = usage_limit_state.account_id));
DROP POLICY IF EXISTS control_all ON usage_limit_meta;
CREATE POLICY control_all ON usage_limit_meta FOR ALL TO robotelos_control USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS fleet_read ON usage_limit_meta;
CREATE POLICY fleet_read ON usage_limit_meta FOR SELECT TO robotelos_fleet USING (true);
