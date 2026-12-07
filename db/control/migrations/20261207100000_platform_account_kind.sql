-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A platform administrator chooses the kind of the team account (members or customers, ADR 0038 point 8) when creating it.
-- The new function takes the kind; the earlier one with four arguments stays and creates a members account.

CREATE OR REPLACE FUNCTION robotelos_platform_create_team_account(p_admin uuid, p_name text, p_slug text, p_owner_email text, p_kind text)
    RETURNS uuid
    LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT
AS $$
DECLARE
    v_owner uuid;
    v_id uuid := gen_random_uuid();
    v_actor uuid;
BEGIN
    IF p_kind IS NULL OR p_kind NOT IN ('members', 'customers') THEN
        RAISE EXCEPTION 'the kind is members or customers' USING ERRCODE = '22023';
    END IF;
    IF p_name IS NULL OR length(btrim(p_name)) = 0 OR char_length(p_name) > 255 THEN
        RAISE EXCEPTION 'the account name is required and has at most 255 characters' USING ERRCODE = '22023';
    END IF;
    IF p_slug IS NULL OR p_slug !~ '^[a-z0-9][a-z0-9-]{1,62}$' THEN
        RAISE EXCEPTION 'the slug uses lowercase letters, digits and hyphens, and has 2 to 63 characters' USING ERRCODE = '22023';
    END IF;
    SELECT user_id INTO v_actor FROM robotelos_users WHERE user_id = p_admin;
    SELECT user_id INTO v_owner FROM robotelos_users WHERE lower(email) = lower(btrim(p_owner_email));
    IF v_owner IS NULL THEN
        RAISE EXCEPTION 'no user has that email' USING ERRCODE = 'P0002';
    END IF;
    INSERT INTO accounts (id, primary_owner_user_id, name, slug, is_personal_account, kind, created_by, updated_by)
    VALUES (v_id, v_owner, btrim(p_name), p_slug, false, p_kind, v_actor, v_actor);
    INSERT INTO accounts_memberships (user_id, account_id, account_role, created_by, updated_by)
    VALUES (v_owner, v_id, 'owner', v_actor, v_actor);
    INSERT INTO audit_events (account_id, actor_user_id, action, resource_type, resource_id, detail)
    VALUES (v_id, p_admin, 'platform.account.create', 'account', v_id::text,
            jsonb_build_object('name', btrim(p_name), 'slug', p_slug, 'ownerUserId', v_owner, 'kind', p_kind));
    RETURN v_id;
END
$$;

REVOKE ALL ON FUNCTION robotelos_platform_create_team_account(uuid, text, text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION robotelos_platform_create_team_account(uuid, text, text, text, text) TO robotelos_control;
