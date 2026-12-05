-- Usage inbox: the usage rows a fleet reports (ADR 0038, plan tasks U2.2).
--
--   * A fleet agent reports the rows of its accounts' model calls. The control plane keeps each in this inbox until the
--     forwarder has handed it to the meter, and then for 35 days more (a replay after a meter restore needs them).
--   * source_key is the key: a row reported twice is stored once. It is also the event id sent to the meter.
--   * A fleet inserts only rows of an account it was granted, and nothing else; the control role forwards, retries and sweeps.
--   * usage_report_state remembers the last batch number per fleet and epoch, so that a gap is visible. It decides nothing:
--     the rows are acknowledged one by one.

CREATE TABLE IF NOT EXISTS usage_inbox (
    source_key text PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    fleet_id uuid NOT NULL REFERENCES fleets(id) ON DELETE CASCADE,
    occurred_at timestamptz NOT NULL,
    conversation_id text NOT NULL DEFAULT '',
    turn_id text NOT NULL DEFAULT '',
    attempt integer NOT NULL DEFAULT 0 CHECK (attempt >= 0),
    agent_id text NOT NULL DEFAULT '',
    member_id text NOT NULL DEFAULT '',
    provider text NOT NULL,
    model text NOT NULL,
    input_tokens bigint NOT NULL DEFAULT 0 CHECK (input_tokens >= 0),
    output_tokens bigint NOT NULL DEFAULT 0 CHECK (output_tokens >= 0),
    cached_input_tokens bigint NOT NULL DEFAULT 0 CHECK (cached_input_tokens >= 0),
    reasoning_tokens bigint NOT NULL DEFAULT 0 CHECK (reasoning_tokens >= 0),
    traffic_class text NOT NULL CHECK (traffic_class IN
        ('live', 'control_plane', 'evaluation', 'test_playground', 'test_automation', 'test_workflow')),
    status text NOT NULL CHECK (status IN ('ok', 'failed', 'unmetered')),
    received_at timestamptz NOT NULL DEFAULT now(),
    forwarded_at timestamptz,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_error text NOT NULL DEFAULT ''
);

-- The forwarder claims what is not yet forwarded and due; the sweep finds what was forwarded long ago.
CREATE INDEX IF NOT EXISTS usage_inbox_pending ON usage_inbox (next_attempt_at, received_at) WHERE forwarded_at IS NULL;
CREATE INDEX IF NOT EXISTS usage_inbox_forwarded ON usage_inbox (forwarded_at) WHERE forwarded_at IS NOT NULL;

CREATE TABLE IF NOT EXISTS usage_report_state (
    fleet_id uuid PRIMARY KEY REFERENCES fleets(id) ON DELETE CASCADE,
    epoch text NOT NULL,
    last_seq bigint NOT NULL DEFAULT 0 CHECK (last_seq >= 0),
    gaps bigint NOT NULL DEFAULT 0 CHECK (gaps >= 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);

GRANT SELECT, INSERT ON usage_inbox TO robotelos_fleet;
GRANT SELECT, INSERT, UPDATE ON usage_report_state TO robotelos_fleet;
GRANT SELECT, UPDATE, DELETE ON usage_inbox TO robotelos_control;
GRANT SELECT ON usage_report_state TO robotelos_control;

ALTER TABLE usage_inbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_inbox FORCE ROW LEVEL SECURITY;
ALTER TABLE usage_report_state ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_report_state FORCE ROW LEVEL SECURITY;

-- A fleet writes rows of an account it was granted and reads back its own.
DROP POLICY IF EXISTS fleet_insert ON usage_inbox;
CREATE POLICY fleet_insert ON usage_inbox FOR INSERT TO robotelos_fleet
    WITH CHECK (fleet_id = (SELECT robotelos_fleet_id()) AND EXISTS (
        SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = (SELECT robotelos_fleet_id()) AND g.account_id = usage_inbox.account_id));
DROP POLICY IF EXISTS fleet_self ON usage_inbox;
CREATE POLICY fleet_self ON usage_inbox FOR SELECT TO robotelos_fleet USING (fleet_id = (SELECT robotelos_fleet_id()));
DROP POLICY IF EXISTS control_all ON usage_inbox;
CREATE POLICY control_all ON usage_inbox FOR ALL TO robotelos_control USING (true) WITH CHECK (true);

DROP POLICY IF EXISTS fleet_self ON usage_report_state;
CREATE POLICY fleet_self ON usage_report_state FOR ALL TO robotelos_fleet
    USING (fleet_id = (SELECT robotelos_fleet_id())) WITH CHECK (fleet_id = (SELECT robotelos_fleet_id()));
DROP POLICY IF EXISTS control_read ON usage_report_state;
CREATE POLICY control_read ON usage_report_state FOR SELECT TO robotelos_control USING (true);
