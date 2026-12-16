-- Tenant usage in the control plane (ADR 0041, plan tasks U3.5, U4.1 and U4.2).
--
--   * usage.read: owners and maintainers read what the account has used of its allowance. It is not a permission of every member.
--   * usage_customers: the customer that the meter holds for an account, and how far its set-up is. A reconciler creates it for every
--     account that has none, so an account without a customer is a visible, retried state and not a silent gap.
--   * usage_allowances: the allowance a platform administrator set for an account, with a version for optimistic locking and a
--     suspension that is not the same as exhaustion. An account with no row has no allowance: unlimited.
-- Both tables are the control role's; the account's own login reads them through the service, after the permission check.

INSERT INTO role_permissions (role, permission) VALUES
    ('owner', 'usage.read'),
    ('maintainer', 'usage.read')
ON CONFLICT (role, permission) DO NOTHING;

CREATE TABLE IF NOT EXISTS usage_customers (
    account_id uuid PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    customer_key text NOT NULL UNIQUE,
    customer_id text NOT NULL DEFAULT '',
    -- pending until the customer, its subject and its entitlement exist in the meter; ready after.
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'ready')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_error text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS usage_customers_pending ON usage_customers (next_attempt_at) WHERE state = 'pending';

CREATE TABLE IF NOT EXISTS usage_allowances (
    account_id uuid PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    -- credits per month, as granted in the meter.
    credits bigint NOT NULL CHECK (credits >= 0),
    version bigint NOT NULL DEFAULT 1 CHECK (version >= 1),
    suspended boolean NOT NULL DEFAULT false,
    suspended_reason text NOT NULL DEFAULT '',
    suspended_at timestamptz,
    updated_by uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (suspended OR suspended_reason = '')
);

GRANT SELECT, INSERT, UPDATE ON usage_customers TO robotelos_control;
GRANT SELECT, INSERT, UPDATE ON usage_allowances TO robotelos_control;

-- The control login has no right on the tenant tables, so the accounts without a customer are found by a definer function
-- that only that login may run (the pattern of the platform administration reads).
CREATE OR REPLACE FUNCTION robotelos_usage_accounts_without_customer(p_limit integer)
    RETURNS SETOF uuid
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT
AS $$
    SELECT a.id FROM accounts a WHERE NOT EXISTS (SELECT 1 FROM usage_customers c WHERE c.account_id = a.id) LIMIT greatest(p_limit, 1)
$$;
REVOKE ALL ON FUNCTION robotelos_usage_accounts_without_customer(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION robotelos_usage_accounts_without_customer(integer) TO robotelos_control;

ALTER TABLE usage_customers ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_customers FORCE ROW LEVEL SECURITY;
ALTER TABLE usage_allowances ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_allowances FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS control_all ON usage_customers;
CREATE POLICY control_all ON usage_customers FOR ALL TO robotelos_control USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS control_all ON usage_allowances;
CREATE POLICY control_all ON usage_allowances FOR ALL TO robotelos_control USING (true) WITH CHECK (true);
