-- The requests that research capabilities (web.search, offers.compare; robotelos/robotelos#779) sent to a source: one row per attempt,
-- written before it is sent, so that the limits per task and per account hold over restarts and engines, also after the readings of a
-- watch were compacted. It says who asked, which source, what became of it and what it cost, and never what was asked.

CREATE TABLE IF NOT EXISTS robotelos_research_requests (
    run_id text NOT NULL,
    op_key text NOT NULL,
    attempt integer NOT NULL CHECK (attempt >= 1),
    account_id text NOT NULL,
    capability text NOT NULL,
    source text NOT NULL,           -- the configured name of the service
    requested_at timestamptz NOT NULL DEFAULT now(),
    outcome text CHECK (outcome IN ('answered', 'rejected', 'rate_limited', 'failed')), -- NULL: sent, and what became of it is not known
    cost_micros bigint NOT NULL DEFAULT 0 CHECK (cost_micros >= 0), -- list price in millionths of a US dollar
    settled_at timestamptz,
    PRIMARY KEY (run_id, op_key, attempt)
);

CREATE INDEX IF NOT EXISTS robotelos_research_requests_account ON robotelos_research_requests (account_id, requested_at);

GRANT SELECT, INSERT ON robotelos_research_requests TO robotelos_engine;
GRANT UPDATE (outcome, cost_micros, settled_at) ON robotelos_research_requests TO robotelos_engine;
GRANT SELECT ON robotelos_research_requests TO robotelos_app;

ALTER TABLE robotelos_research_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_research_requests FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS engine_all ON robotelos_research_requests;
CREATE POLICY engine_all ON robotelos_research_requests FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_isolation ON robotelos_research_requests;
CREATE POLICY account_isolation ON robotelos_research_requests FOR SELECT TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
