-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A platform administrator deletes a team account that owns nothing. Versions are immutable and many keys restrict a
-- delete, so an account that owns resources is not removed by a cascade: the function refuses it and names what it still
-- owns, which is deleted first through the normal screens. What an empty account holds is structural and goes with it: its
-- memberships, invitations, environments, workspace channels and outbox events; a member whose active account it was has
-- none afterwards. Also refused: a personal account (it belongs to a user, and identity is the identity provider's) and a
-- call that does not type the account's slug. The audit trail of the account goes with it, so the deletion is kept in the
-- platform trail, which no account owns (account_id NULL), with the name, the slug and the number of members. Only the
-- control login may run it; the API refuses a caller who is not a platform administrator before it does.

CREATE OR REPLACE FUNCTION robotelos_platform_delete_account(p_admin uuid, p_account uuid, p_confirm_slug text)
    RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT
AS $$
DECLARE
    -- The tables every account has: what is seeded for a new account, and what the account's own activity leaves.
    v_structural text[] := ARRAY['accounts_memberships', 'invitations', 'environments', 'workspace_channels', 'audit_events', 'outbox_events'];
    v_personal boolean;
    v_name text;
    v_slug text;
    v_owner uuid;
    v_members bigint;
    v_table text;
    v_has boolean;
    v_owned text[] := '{}';
BEGIN
    SELECT a.is_personal_account, a.name, a.slug, a.primary_owner_user_id
    INTO v_personal, v_name, v_slug, v_owner
    FROM accounts a WHERE a.id = p_account FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'account not found' USING ERRCODE = 'P0002';
    END IF;
    IF v_personal THEN
        RAISE EXCEPTION 'a personal account is not deleted here' USING ERRCODE = '22023';
    END IF;
    IF p_confirm_slug IS DISTINCT FROM v_slug THEN
        RAISE EXCEPTION 'type the slug of the account to delete it' USING ERRCODE = '22023';
    END IF;
    -- Every other table that names an account counts as something the account owns, so a table added later is covered.
    FOR v_table IN
        SELECT c.table_name::text
        FROM information_schema.columns c
        JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name AND t.table_type = 'BASE TABLE'
        WHERE c.table_schema = current_schema() AND c.column_name = 'account_id' AND c.table_name <> ALL (v_structural)
        ORDER BY c.table_name
    LOOP
        EXECUTE format('SELECT EXISTS (SELECT 1 FROM %I WHERE account_id::text = $1::text)', v_table) INTO v_has USING p_account;
        IF v_has THEN
            v_owned := array_append(v_owned, v_table);
        END IF;
    END LOOP;
    IF cardinality(v_owned) > 0 THEN
        RAISE EXCEPTION 'the account still owns: %. Delete what it owns first.', array_to_string(v_owned, ', ') USING ERRCODE = '55000';
    END IF;
    SELECT count(*) INTO v_members FROM accounts_memberships m WHERE m.account_id = p_account;
    INSERT INTO audit_events (account_id, actor_user_id, action, resource_type, resource_id, detail)
    VALUES (NULL, p_admin, 'platform.account.delete', 'account', p_account::text,
            jsonb_build_object('name', v_name, 'slug', v_slug, 'members', v_members, 'primaryOwnerUserId', v_owner));
    DELETE FROM accounts WHERE id = p_account;
END
$$;

REVOKE ALL ON FUNCTION robotelos_platform_delete_account(uuid, uuid, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION robotelos_platform_delete_account(uuid, uuid, text) TO robotelos_control;
