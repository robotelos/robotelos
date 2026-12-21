-- Signed observation ingress (ADR 0052 decision 3, robotelos/robotelos#834). The gateway verifies who sent an event and puts it here;
-- the engine takes it from here and records it as an observation (engine.Observe). The gateway never wakes a run itself: the engine
-- stays the only authority of progression (decision 1).
--
--   * (account_id, source, delivery_id) is the delivery id of the source: a replayed delivery is not stored twice.
--   * A row is kept for a day after it arrived, longer than any timestamp the ingress accepts, so a replay within the window is a
--     duplicate and one after it is refused for its timestamp.

CREATE TABLE IF NOT EXISTS robotelos_observation_inbox (
    account_id text NOT NULL,
    source text NOT NULL CHECK (length(source) BETWEEN 1 AND 100),
    delivery_id text NOT NULL CHECK (length(delivery_id) BETWEEN 1 AND 200),
    key text NOT NULL CHECK (length(key) BETWEEN 1 AND 200),
    version bigint NOT NULL CHECK (version >= 0),
    value json NOT NULL DEFAULT '{}',
    received_at timestamptz NOT NULL DEFAULT now(),
    taken_at timestamptz,                            -- when the engine recorded it; NULL while it waits
    PRIMARY KEY (account_id, source, delivery_id)
);

CREATE INDEX IF NOT EXISTS robotelos_observation_inbox_waiting ON robotelos_observation_inbox (received_at) WHERE taken_at IS NULL;
CREATE INDEX IF NOT EXISTS robotelos_observation_inbox_received ON robotelos_observation_inbox (received_at);

GRANT INSERT ON robotelos_observation_inbox TO robotelos_app;
GRANT SELECT, UPDATE, DELETE ON robotelos_observation_inbox TO robotelos_engine;

ALTER TABLE robotelos_observation_inbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_observation_inbox FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS engine_all ON robotelos_observation_inbox;
CREATE POLICY engine_all ON robotelos_observation_inbox FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_insert ON robotelos_observation_inbox;
CREATE POLICY account_insert ON robotelos_observation_inbox FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
