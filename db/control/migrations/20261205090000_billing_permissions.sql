-- Plans and subscriptions of an account (ADR 0041, slice S3).
--
--   * billing.read: owners and maintainers see the plan of the account and the plans it can move to.
--   * billing.manage: only owners subscribe the account to a plan, change it or cancel it. A change moves money, so it is not a
--     permission of every maintainer.

INSERT INTO role_permissions (role, permission) VALUES
    ('owner', 'billing.read'),
    ('maintainer', 'billing.read'),
    ('owner', 'billing.manage')
ON CONFLICT (role, permission) DO NOTHING;

-- A plan takes over the allowance of an account: the row an administrator set outside a plan is removed when the account
-- subscribes (usage.Service.ClearAllowance). The control role may delete it; the account's own login still reaches no row.
GRANT DELETE ON usage_allowances TO robotelos_control;
