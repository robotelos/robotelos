-- Allowances: what a person said yes to in advance. An allowance lets steps that need approval go on without asking while they stay inside
-- it: one capability, conditions on the input that is sent (a cap, a list of choices, a time), a time and a number of uses. A step outside
-- it is asked as before. An allowance is written with the role of the engine, by whoever has verified the person's yes; the person's own
-- role may read and revoke it.

CREATE TABLE IF NOT EXISTS robotelos_allowances (
    allowance_id text PRIMARY KEY,
    account_id text NOT NULL,
    principal_id text NOT NULL,     -- the person who said yes; only the runs that they started use it
    capability text NOT NULL,
    conds json NOT NULL DEFAULT '[]', -- conditions in the language of a watch, on the input of the step as it is sent
    valid_until timestamptz NOT NULL,
    max_uses integer NOT NULL CHECK (max_uses >= 1),
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT robotelos_allowances_horizon CHECK (valid_until <= created_at + interval '401 days')
);

CREATE INDEX IF NOT EXISTS robotelos_allowances_lookup ON robotelos_allowances (account_id, principal_id, capability) WHERE revoked_at IS NULL;

-- One row per approval that an allowance gave: keyed by the step and its fingerprint, so that a repeated decision, a replan that pins the
-- step again or a second engine does not count a use twice. The uses of an allowance are the rows here.
CREATE TABLE IF NOT EXISTS robotelos_allowance_uses (
    allowance_id text NOT NULL REFERENCES robotelos_allowances (allowance_id),
    run_id text NOT NULL,
    node_key text NOT NULL,
    fingerprint text NOT NULL,
    account_id text NOT NULL,
    used_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (allowance_id, run_id, node_key, fingerprint)
);

GRANT SELECT, INSERT ON robotelos_allowances TO robotelos_engine;
GRANT UPDATE (revoked_at) ON robotelos_allowances TO robotelos_engine;
GRANT SELECT, INSERT ON robotelos_allowance_uses TO robotelos_engine;
GRANT SELECT ON robotelos_allowances, robotelos_allowance_uses TO robotelos_app;
GRANT UPDATE (revoked_at) ON robotelos_allowances TO robotelos_app;

ALTER TABLE robotelos_allowances ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_allowances FORCE ROW LEVEL SECURITY;
ALTER TABLE robotelos_allowance_uses ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_allowance_uses FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS engine_all ON robotelos_allowances;
CREATE POLICY engine_all ON robotelos_allowances FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_isolation ON robotelos_allowances;
CREATE POLICY account_isolation ON robotelos_allowances FOR ALL TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')))
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));

DROP POLICY IF EXISTS engine_all ON robotelos_allowance_uses;
CREATE POLICY engine_all ON robotelos_allowance_uses FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_isolation ON robotelos_allowance_uses;
CREATE POLICY account_isolation ON robotelos_allowance_uses FOR SELECT TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));

-- A revocation is final: the person's own role may set revoked_at once and may not clear or move it, so that it cannot bring an allowance back.
CREATE OR REPLACE FUNCTION robotelos_allowance_revoked_once() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.revoked_at IS NOT NULL AND NEW.revoked_at IS DISTINCT FROM OLD.revoked_at THEN
        RAISE EXCEPTION 'allowance % is revoked for good', OLD.allowance_id USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS robotelos_allowance_revoked_once ON robotelos_allowances;
CREATE TRIGGER robotelos_allowance_revoked_once BEFORE UPDATE OF revoked_at ON robotelos_allowances
    FOR EACH ROW EXECUTE FUNCTION robotelos_allowance_revoked_once();
