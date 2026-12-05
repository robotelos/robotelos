-- The state the hard stop needs (ADR 0038, slice S6).
--
-- The control plane computes, for the whole platform, which accounts are suspended and which members used up their budget, and
-- sends it to the data plane. The control login has no right on the tenant tables, so the budgets that count are read by a definer
-- function that only that login may run: a budget counts when the account is for members and the person is still a member of it.

CREATE OR REPLACE FUNCTION robotelos_usage_member_budgets_in_force()
    RETURNS TABLE (account_id uuid, member_id uuid, credits bigint)
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT
AS $$
    SELECT b.account_id, b.member_id, b.credits
      FROM usage_member_budgets b
      JOIN accounts a ON a.id = b.account_id AND a.audience = 'members'
      JOIN accounts_memberships m ON m.account_id = b.account_id AND m.user_id = b.member_id
     ORDER BY b.account_id, b.member_id
$$;
REVOKE ALL ON FUNCTION robotelos_usage_member_budgets_in_force() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION robotelos_usage_member_budgets_in_force() TO robotelos_control;
