-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The platform administration lists and reads accounts across tenants. A platform administrator is not a member of
-- every account and the control login has no right on the tenant tables, so the reads are definer functions that only
-- the control login may run. The API refuses a caller who is not a platform administrator before it runs them.

CREATE OR REPLACE FUNCTION robotelos_platform_list_accounts(p_query text, p_type text, p_limit integer, p_offset integer)
    RETURNS TABLE (id uuid, name text, slug text, is_personal_account boolean, primary_owner_user_id uuid, owner_email text,
                   created_at timestamptz, members bigint, total bigint)
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT
AS $$
    WITH matched AS (
        SELECT a.id, a.name::text, a.slug, a.is_personal_account, a.primary_owner_user_id, u.email::text AS owner_email, a.created_at,
               (SELECT count(*) FROM accounts_memberships m WHERE m.account_id = a.id) AS members
        FROM accounts a
        JOIN robotelos_users u ON u.user_id = a.primary_owner_user_id
        WHERE (p_type = 'all' OR (p_type = 'personal' AND a.is_personal_account) OR (p_type = 'team' AND NOT a.is_personal_account))
          AND (coalesce(p_query, '') = '' OR a.name ILIKE '%' || p_query || '%' OR coalesce(a.slug, '') ILIKE '%' || p_query || '%'
               OR u.email ILIKE '%' || p_query || '%')
    )
    SELECT m.id, m.name, m.slug, m.is_personal_account, m.primary_owner_user_id, m.owner_email, m.created_at, m.members,
           count(*) OVER () AS total
    FROM matched m
    ORDER BY m.created_at DESC, m.id
    LIMIT greatest(p_limit, 1) OFFSET greatest(p_offset, 0)
$$;

CREATE OR REPLACE FUNCTION robotelos_platform_account(p_id uuid)
    RETURNS TABLE (id uuid, name text, slug text, is_personal_account boolean, primary_owner_user_id uuid, owner_email text,
                   created_at timestamptz, members bigint)
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT
AS $$
    SELECT a.id, a.name::text, a.slug, a.is_personal_account, a.primary_owner_user_id, u.email::text, a.created_at,
           (SELECT count(*) FROM accounts_memberships m WHERE m.account_id = a.id)
    FROM accounts a
    JOIN robotelos_users u ON u.user_id = a.primary_owner_user_id
    WHERE a.id = p_id
$$;

CREATE OR REPLACE FUNCTION robotelos_platform_account_members(p_id uuid)
    RETURNS TABLE (user_id uuid, email text, display_name text, account_role text, created_at timestamptz, is_primary_owner boolean)
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT
AS $$
    SELECT m.user_id, u.email::text, u.display_name, m.account_role::text, m.created_at, m.user_id = a.primary_owner_user_id
    FROM accounts_memberships m
    JOIN accounts a ON a.id = m.account_id
    JOIN robotelos_users u ON u.user_id = m.user_id
    WHERE m.account_id = p_id
    ORDER BY m.created_at, u.email
$$;

REVOKE ALL ON FUNCTION robotelos_platform_list_accounts(text, text, integer, integer), robotelos_platform_account(uuid), robotelos_platform_account_members(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION robotelos_platform_list_accounts(text, text, integer, integer), robotelos_platform_account(uuid), robotelos_platform_account_members(uuid) TO robotelos_control;
