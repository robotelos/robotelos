-- Workspace audience and member budgets (ADR 0038, slice S5, members only).
--
--   * accounts.audience: who the workspace's users are. 'members' (the default: the people of the workspace use the product and
--     the workspace pays) or 'customers' (the workspace serves its own customers; built with ADR 0036). It is set when the account
--     is created and cannot change, because a change would move every member's usage into another meaning.
--   * usage.manage: owners set and clear a member's budget. Maintainers read budgets with usage.read, they do not set them.
--   * usage_member_budgets: the credits one member may use per period in one workspace. A row exists only for a member with a budget;
--     no row is no budget. Enforcement is slice S6; this table only states the limit. A version supports optimistic locking.

ALTER TABLE accounts ADD COLUMN IF NOT EXISTS audience text NOT NULL DEFAULT 'members' CHECK (audience IN ('members', 'customers'));

CREATE OR REPLACE FUNCTION robotelos_accounts_audience_immutable() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.audience IS DISTINCT FROM OLD.audience THEN
        RAISE EXCEPTION 'the audience of an account cannot change' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;
DROP TRIGGER IF EXISTS accounts_audience_immutable ON accounts;
CREATE TRIGGER accounts_audience_immutable BEFORE UPDATE OF audience ON accounts
    FOR EACH ROW EXECUTE FUNCTION robotelos_accounts_audience_immutable();

INSERT INTO role_permissions (role, permission) VALUES ('owner', 'usage.manage') ON CONFLICT (role, permission) DO NOTHING;

CREATE TABLE IF NOT EXISTS usage_member_budgets (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    member_id uuid NOT NULL REFERENCES robotelos_users(user_id) ON DELETE CASCADE,
    credits bigint NOT NULL CHECK (credits >= 0),
    version bigint NOT NULL DEFAULT 1 CHECK (version >= 1),
    updated_by uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, member_id)
);

GRANT SELECT, INSERT, UPDATE, DELETE ON usage_member_budgets TO robotelos_control;
ALTER TABLE usage_member_budgets ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_member_budgets FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS control_all ON usage_member_budgets;
CREATE POLICY control_all ON usage_member_budgets FOR ALL TO robotelos_control USING (true) WITH CHECK (true);
