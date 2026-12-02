-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- What a platform administrator may do to an account they are not a member of: create a team account for an existing
-- user, and invite someone to a team account. Both are definer functions that only the control login may run; the API
-- refuses a caller who is not a platform administrator before it runs them. Each writes to the audit trail of the
-- account with the administrator as the actor.

CREATE OR REPLACE FUNCTION robotelos_platform_create_team_account(p_admin uuid, p_name text, p_slug text, p_owner_email text)
    RETURNS uuid
    LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT
AS $$
DECLARE
    v_owner uuid;
    v_id uuid := gen_random_uuid();
    v_actor uuid;
BEGIN
    IF p_name IS NULL OR length(btrim(p_name)) = 0 OR char_length(p_name) > 255 THEN
        RAISE EXCEPTION 'the account name is required and has at most 255 characters' USING ERRCODE = '22023';
    END IF;
    IF p_slug IS NULL OR p_slug !~ '^[a-z0-9][a-z0-9-]{1,62}$' THEN
        RAISE EXCEPTION 'the slug uses lowercase letters, digits and hyphens, and has 2 to 63 characters' USING ERRCODE = '22023';
    END IF;
    -- An administrator who has not signed in yet has no user row; the references then stay empty, the audit entry keeps the id.
    SELECT user_id INTO v_actor FROM robotelos_users WHERE user_id = p_admin;
    SELECT user_id INTO v_owner FROM robotelos_users WHERE lower(email) = lower(btrim(p_owner_email));
    IF v_owner IS NULL THEN
        RAISE EXCEPTION 'no user has that email' USING ERRCODE = 'P0002';
    END IF;
    INSERT INTO accounts (id, primary_owner_user_id, name, slug, is_personal_account, created_by, updated_by)
    VALUES (v_id, v_owner, btrim(p_name), p_slug, false, v_actor, v_actor);
    INSERT INTO accounts_memberships (user_id, account_id, account_role, created_by, updated_by)
    VALUES (v_owner, v_id, 'owner', v_actor, v_actor);
    INSERT INTO audit_events (account_id, actor_user_id, action, resource_type, resource_id, detail)
    VALUES (v_id, p_admin, 'platform.account.create', 'account', v_id::text,
            jsonb_build_object('name', btrim(p_name), 'slug', p_slug, 'ownerUserId', v_owner));
    RETURN v_id;
END
$$;

CREATE OR REPLACE FUNCTION robotelos_platform_invite(p_admin uuid, p_account uuid, p_email text, p_role text, p_token_hash bytea)
    RETURNS TABLE (id uuid, email text, account_id uuid, role text, expires_at timestamptz)
    LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT
AS $$
#variable_conflict use_column
DECLARE
    v_personal boolean;
    v_actor uuid;
    v_email text := lower(btrim(p_email));
BEGIN
    SELECT u.user_id INTO v_actor FROM robotelos_users u WHERE u.user_id = p_admin;
    SELECT a.is_personal_account INTO v_personal FROM accounts a WHERE a.id = p_account;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'account not found' USING ERRCODE = 'P0002';
    END IF;
    IF v_personal THEN
        RAISE EXCEPTION 'a personal account has no invitations' USING ERRCODE = '22023';
    END IF;
    IF v_email = '' OR char_length(v_email) > 255 OR v_email !~ '^[^@\s]+@[^@\s]+$' THEN
        RAISE EXCEPTION 'the email is not valid' USING ERRCODE = '22023';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM roles r WHERE r.name = p_role) THEN
        RAISE EXCEPTION 'the role does not exist' USING ERRCODE = '22023';
    END IF;
    UPDATE invitations i SET status = 'expired', updated_at = now()
    WHERE i.account_id = p_account AND lower(i.email) = v_email AND i.status = 'pending' AND i.expires_at <= now();
    RETURN QUERY
    INSERT INTO invitations AS i (id, email, account_id, invited_by, role, invite_token_hash, expires_at)
    VALUES (gen_random_uuid(), v_email, p_account, v_actor, p_role, p_token_hash, now() + interval '7 days')
    ON CONFLICT (lower(email), account_id) WHERE status = 'pending'
    DO UPDATE SET id = EXCLUDED.id, invited_by = EXCLUDED.invited_by, role = EXCLUDED.role,
                  invite_token_hash = EXCLUDED.invite_token_hash, created_at = now(), updated_at = now(),
                  expires_at = EXCLUDED.expires_at, accepted_at = NULL, accepted_by_user_id = NULL, revoked_at = NULL
    RETURNING i.id, i.email::text, i.account_id, i.role::text, i.expires_at;
    INSERT INTO audit_events (account_id, actor_user_id, action, resource_type, resource_id, detail)
    VALUES (p_account, p_admin, 'platform.account.invite', 'account', p_account::text, jsonb_build_object('email', v_email, 'role', p_role));
END
$$;

REVOKE ALL ON FUNCTION robotelos_platform_create_team_account(uuid, text, text, text), robotelos_platform_invite(uuid, uuid, text, text, bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION robotelos_platform_create_team_account(uuid, text, text, text), robotelos_platform_invite(uuid, uuid, text, text, bytea) TO robotelos_control;
