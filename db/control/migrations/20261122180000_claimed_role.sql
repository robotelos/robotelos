-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Membership as a claim (ADR-MA-009). After the Control API has verified a token signed by the control plane it sets, for the
-- transaction only, robotelos.claimed_account and robotelos.claimed_role. The permission functions then use that role for that
-- account instead of looking the caller up in accounts_memberships. The settings are written by the server and never from a
-- request field; the same trust that already holds for robotelos.user_id and robotelos.account_id. A claim covers one account: for
-- any other account, for an empty claim and for no claim, the membership lookup applies exactly as before. A role that does not
-- exist holds no permission, because the lookup finds nothing in role_permissions.

CREATE OR REPLACE FUNCTION robotelos_claimed_role(p_account uuid) RETURNS text
    LANGUAGE sql STABLE
AS $$
    SELECT NULLIF(current_setting('robotelos.claimed_role', true), '')
    WHERE NULLIF(current_setting('robotelos.claimed_account', true), '') = p_account::text
$$;

CREATE OR REPLACE FUNCTION robotelos_has_permission(p_account uuid, p_permission text) RETURNS boolean
    LANGUAGE sql STABLE
AS $$
    SELECT CASE
        WHEN robotelos_claimed_role(p_account) IS NOT NULL THEN EXISTS (
            SELECT 1 FROM role_permissions rp WHERE rp.role = robotelos_claimed_role(p_account) AND rp.permission = p_permission)
        ELSE EXISTS (
            SELECT 1
            FROM accounts_memberships m
            JOIN role_permissions rp ON rp.role = m.account_role AND rp.permission = p_permission
            WHERE m.account_id = p_account
              AND m.user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid)
    END
$$;

CREATE OR REPLACE FUNCTION robotelos_has_any_permission(p_account uuid, VARIADIC p_permissions text[]) RETURNS boolean
    LANGUAGE sql STABLE
AS $$
    SELECT CASE
        WHEN robotelos_claimed_role(p_account) IS NOT NULL THEN EXISTS (
            SELECT 1 FROM role_permissions rp WHERE rp.role = robotelos_claimed_role(p_account) AND rp.permission = ANY (p_permissions))
        ELSE EXISTS (
            SELECT 1
            FROM accounts_memberships m
            JOIN role_permissions rp ON rp.role = m.account_role AND rp.permission = ANY (p_permissions)
            WHERE m.account_id = p_account
              AND m.user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid)
    END
$$;

CREATE OR REPLACE FUNCTION robotelos_can_manage_models(p_account UUID) RETURNS BOOLEAN
    LANGUAGE sql STABLE
AS $$
    SELECT robotelos_has_permission(p_account, 'models.manage')
$$;
