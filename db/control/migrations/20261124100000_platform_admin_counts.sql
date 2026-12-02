-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The platform administration home shows how many accounts exist. The control login has no right on the tenant
-- tables, and a platform administrator is not a member of every account, so the two counts come from one function
-- that returns numbers and no rows. Only the control login may run it; the API refuses a caller who is not a platform
-- administrator before it does.

CREATE OR REPLACE FUNCTION robotelos_platform_account_counts()
    RETURNS TABLE (personal bigint, team bigint)
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT
AS $$
    SELECT count(*) FILTER (WHERE is_personal_account), count(*) FILTER (WHERE NOT is_personal_account) FROM accounts
$$;
REVOKE ALL ON FUNCTION robotelos_platform_account_counts() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION robotelos_platform_account_counts() TO robotelos_control;
