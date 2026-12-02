-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A platform administrator changes the role of a member of a team account. The primary owner keeps the owner role (the
-- account always has an owner), a personal account has no roles to change, and the change is written to the audit trail
-- of the account with both roles. Only the control login may run it; the API refuses a caller who is not a platform
-- administrator before it does.

CREATE OR REPLACE FUNCTION robotelos_platform_update_member_role(p_admin uuid, p_account uuid, p_user uuid, p_role text)
    RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT
AS $$
DECLARE
    v_personal boolean;
    v_primary uuid;
    v_from text;
    v_actor uuid;
BEGIN
    SELECT a.is_personal_account, a.primary_owner_user_id INTO v_personal, v_primary FROM accounts a WHERE a.id = p_account;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'account not found' USING ERRCODE = 'P0002';
    END IF;
    IF v_personal THEN
        RAISE EXCEPTION 'a personal account has no roles to change' USING ERRCODE = '22023';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM roles r WHERE r.name = p_role) THEN
        RAISE EXCEPTION 'the role does not exist' USING ERRCODE = '22023';
    END IF;
    SELECT m.account_role INTO v_from FROM accounts_memberships m WHERE m.account_id = p_account AND m.user_id = p_user FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'the user is not a member of the account' USING ERRCODE = 'P0002';
    END IF;
    IF p_user = v_primary AND p_role <> 'owner' THEN
        RAISE EXCEPTION 'the primary owner keeps the owner role' USING ERRCODE = '22023';
    END IF;
    SELECT u.user_id INTO v_actor FROM robotelos_users u WHERE u.user_id = p_admin;
    UPDATE accounts_memberships SET account_role = p_role, updated_at = now(), updated_by = v_actor
    WHERE account_id = p_account AND user_id = p_user;
    INSERT INTO audit_events (account_id, actor_user_id, action, resource_type, resource_id, detail)
    VALUES (p_account, p_admin, 'platform.account.member_role', 'account', p_account::text,
            jsonb_build_object('userId', p_user, 'from', v_from, 'to', p_role));
END
$$;

REVOKE ALL ON FUNCTION robotelos_platform_update_member_role(uuid, uuid, uuid, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION robotelos_platform_update_member_role(uuid, uuid, uuid, text) TO robotelos_control;
