-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Workspace channels: the modality and connector keys of an account (app, web, phone, ivr, ...) that
-- skills and conversations name. Copied from the SaaS `workspace_channels` table. The list is a catalog
-- only: skill and prompt versions keep their free-text `channels` and are not checked against it.

INSERT INTO role_permissions (role, permission) VALUES
    ('owner', 'channels.read'), ('maintainer', 'channels.read'), ('developer', 'channels.read'), ('reporter', 'channels.read'), ('operator', 'channels.read'),
    ('owner', 'channels.manage'), ('maintainer', 'channels.manage')
ON CONFLICT (role, permission) DO NOTHING;

CREATE TABLE IF NOT EXISTS workspace_channels (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    channel_key text NOT NULL,
    display_name text NOT NULL,
    description text,
    sort_order integer NOT NULL DEFAULT 0,
    enabled boolean NOT NULL DEFAULT true,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    updated_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT workspace_channels_key_format CHECK (channel_key ~ '^[a-z][a-z0-9_]{0,62}$'),
    CONSTRAINT workspace_channels_display_name_valid CHECK (length(btrim(display_name)) > 0 AND char_length(display_name) <= 128),
    CONSTRAINT workspace_channels_description_valid CHECK (description IS NULL OR char_length(description) <= 2000),
    CONSTRAINT workspace_channels_sort_order_valid CHECK (sort_order BETWEEN 0 AND 999999),
    CONSTRAINT workspace_channels_version_positive CHECK (version > 0),
    CONSTRAINT workspace_channels_unique_key_per_account UNIQUE (account_id, channel_key),
    CONSTRAINT workspace_channels_id_account_key UNIQUE (id, account_id)
);
CREATE INDEX IF NOT EXISTS workspace_channels_account_sort_idx ON workspace_channels (account_id, sort_order, channel_key);

ALTER TABLE workspace_channels ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_channels FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS workspace_channels_select ON workspace_channels;
CREATE POLICY workspace_channels_select ON workspace_channels FOR SELECT TO robotelos_app
    USING (account_id = robotelos_account_id());
DROP POLICY IF EXISTS workspace_channels_insert ON workspace_channels;
CREATE POLICY workspace_channels_insert ON workspace_channels FOR INSERT TO robotelos_app
    WITH CHECK (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'channels.manage'));
DROP POLICY IF EXISTS workspace_channels_update ON workspace_channels;
CREATE POLICY workspace_channels_update ON workspace_channels FOR UPDATE TO robotelos_app
    USING (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'channels.manage'))
    WITH CHECK (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'channels.manage'));
DROP POLICY IF EXISTS workspace_channels_delete ON workspace_channels;
CREATE POLICY workspace_channels_delete ON workspace_channels FOR DELETE TO robotelos_app
    USING (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'channels.manage'));
-- The defaults are inserted by the trigger below, which the application role cannot do directly.
DROP POLICY IF EXISTS workspace_channels_seed ON workspace_channels;
CREATE POLICY workspace_channels_seed ON workspace_channels FOR INSERT
    WITH CHECK (current_setting('robotelos.seed_channels', true) = 'on');

GRANT SELECT, INSERT, UPDATE, DELETE ON workspace_channels TO robotelos_app;

CREATE OR REPLACE FUNCTION robotelos_create_default_channels(p_account_id uuid) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT
AS $$
BEGIN
    PERFORM set_config('robotelos.seed_channels', 'on', true);
    INSERT INTO workspace_channels (account_id, channel_key, display_name, sort_order, enabled) VALUES
        (p_account_id, 'app', 'App', 10, true),
        (p_account_id, 'web', 'Web', 20, true),
        (p_account_id, 'phone', 'Phone', 25, true),
        (p_account_id, 'ivr', 'IVR', 30, true)
    ON CONFLICT ON CONSTRAINT workspace_channels_unique_key_per_account DO NOTHING;
    PERFORM set_config('robotelos.seed_channels', 'off', true);
END
$$;
REVOKE ALL ON FUNCTION robotelos_create_default_channels(uuid) FROM PUBLIC;

CREATE OR REPLACE FUNCTION robotelos_seed_channels_trigger() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT
AS $$
BEGIN
    PERFORM robotelos_create_default_channels(NEW.id);
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION robotelos_seed_channels_trigger() FROM PUBLIC;

DROP TRIGGER IF EXISTS accounts_seed_channels ON accounts;
CREATE TRIGGER accounts_seed_channels AFTER INSERT ON accounts
    FOR EACH ROW EXECUTE FUNCTION robotelos_seed_channels_trigger();

-- Accounts that exist already get the defaults too.
SELECT robotelos_create_default_channels(id) FROM accounts;
