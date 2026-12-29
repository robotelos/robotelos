-- Which person of an account may use which capability (robotelos/robotelos#945, ADR 0035 decisions 10 and 11).
--
--   * robotelos_capability_policies: the version of the policy that holds for an account. An account without a row is
--     judged by the default rules of the engine (runtime/dataplane/capabilityrules); a version without a rule admits nothing. A version
--     never goes back.
--   * robotelos_capability_rules: the rules of a version. An empty column says nothing: a rule with an empty person_id is for everyone.
--     A rule is never changed: another version replaces it, so the rule that an Operation names is the one that admitted it.
--   * No role of the application may write either table yet. The rules arrive with the pull of the fleet agent, which is a slice of its own.
--   * robotelos_engine_operations.policy_rule and policy_version: the rule that admitted or refused the last send of the Operation.
--     They are empty for an Operation that the policy is not asked about (a model call, a message to the person).

CREATE TABLE IF NOT EXISTS robotelos_capability_policies (
    account_id text PRIMARY KEY CHECK (account_id <> ''),
    version bigint NOT NULL CHECK (version > 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS robotelos_capability_rules (
    account_id text NOT NULL CHECK (account_id <> ''),
    version bigint NOT NULL CHECK (version > 0),
    rule_id text NOT NULL CHECK (rule_id ~ '^[A-Za-z0-9_-]{1,64}$'),
    effect text NOT NULL CHECK (effect IN ('ALLOW', 'DENY')),
    person_id text NOT NULL DEFAULT '',
    capability text NOT NULL DEFAULT '',
    class text NOT NULL DEFAULT '' CHECK (class IN ('', 'QUERY', 'ACTION')),
    server_id text NOT NULL DEFAULT '',
    tool text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, version, rule_id),
    CHECK (tool = '' OR server_id <> '')
);

CREATE OR REPLACE FUNCTION robotelos_capability_policy_forward() RETURNS trigger
    LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF NEW.version <= OLD.version THEN
        RAISE EXCEPTION 'the capability policy of an account never goes back' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS capability_policy_forward ON robotelos_capability_policies;
CREATE TRIGGER capability_policy_forward BEFORE UPDATE ON robotelos_capability_policies
    FOR EACH ROW EXECUTE FUNCTION robotelos_capability_policy_forward();

CREATE OR REPLACE FUNCTION robotelos_capability_rule_fixed() RETURNS trigger
    LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    RAISE EXCEPTION 'a capability rule is never changed; write another version' USING ERRCODE = 'check_violation';
END $$;
DROP TRIGGER IF EXISTS capability_rule_fixed ON robotelos_capability_rules;
CREATE TRIGGER capability_rule_fixed BEFORE UPDATE ON robotelos_capability_rules
    FOR EACH ROW EXECUTE FUNCTION robotelos_capability_rule_fixed();

ALTER TABLE robotelos_engine_operations ADD COLUMN IF NOT EXISTS policy_rule text NOT NULL DEFAULT '';
ALTER TABLE robotelos_engine_operations ADD COLUMN IF NOT EXISTS policy_version bigint NOT NULL DEFAULT 0;

ALTER TABLE robotelos_engine_operations DROP CONSTRAINT IF EXISTS robotelos_engine_operations_outcome_code_check;
ALTER TABLE robotelos_engine_operations ADD CONSTRAINT robotelos_engine_operations_outcome_code_check
  CHECK (outcome_code IN ('', 'NOT_APPLIED', 'RESULT_UNREADABLE', 'NOT_ALLOWED', 'CAPABILITY_CHANGED', 'APPROVAL_WITHDRAWN', 'POLICY_UNREADABLE'));

GRANT SELECT ON robotelos_capability_policies, robotelos_capability_rules TO robotelos_engine;

ALTER TABLE robotelos_capability_policies ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_capability_policies FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS engine_read ON robotelos_capability_policies;
CREATE POLICY engine_read ON robotelos_capability_policies FOR SELECT TO robotelos_engine USING (true);
ALTER TABLE robotelos_capability_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_capability_rules FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS engine_read ON robotelos_capability_rules;
CREATE POLICY engine_read ON robotelos_capability_rules FOR SELECT TO robotelos_engine USING (true);
