-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Personas and mock users are account-owned test fixtures. This reuses the
-- SaaS fields while using Robotelos principal IDs and the control chain's RLS.

INSERT INTO role_permissions (role, permission) VALUES
    ('owner', 'personas.read'), ('maintainer', 'personas.read'), ('developer', 'personas.read'), ('reporter', 'personas.read'), ('operator', 'personas.read'),
    ('owner', 'personas.manage'), ('maintainer', 'personas.manage'), ('developer', 'personas.manage'),
    ('owner', 'tests.read'), ('maintainer', 'tests.read'), ('developer', 'tests.read'), ('reporter', 'tests.read'), ('operator', 'tests.read'),
    ('owner', 'tests.manage'), ('maintainer', 'tests.manage'), ('developer', 'tests.manage')
ON CONFLICT (role, permission) DO NOTHING;

CREATE TABLE IF NOT EXISTS personas (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    scope text NOT NULL DEFAULT 'team',
    owner_user_id uuid REFERENCES robotelos_users(user_id) ON DELETE RESTRICT,
    name text NOT NULL,
    description text,
    language text NOT NULL DEFAULT 'English',
    tone text NOT NULL,
    knowledge_level text NOT NULL,
    emotional_state text NOT NULL,
    behavior_modifiers text[] NOT NULL DEFAULT '{}',
    tts_voice text,
    spoken_language text,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    updated_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT personas_scope_valid CHECK (scope IN ('team', 'personal')),
    CONSTRAINT personas_scope_owner_check CHECK ((scope = 'team' AND owner_user_id IS NULL) OR (scope = 'personal' AND owner_user_id IS NOT NULL)),
    CONSTRAINT personas_name_valid CHECK (length(btrim(name)) > 0 AND char_length(name) <= 120),
    CONSTRAINT personas_description_valid CHECK (description IS NULL OR char_length(description) <= 2000),
    CONSTRAINT personas_language_valid CHECK (language IN ('English')),
    CONSTRAINT personas_tone_valid CHECK (tone IN ('Aggressive', 'Professional', 'Polite', 'Direct')),
    CONSTRAINT personas_knowledge_level_valid CHECK (knowledge_level IN ('Beginner', 'Intermediate', 'Expert')),
    CONSTRAINT personas_emotional_state_valid CHECK (emotional_state IN ('Frustrated', 'Neutral', 'Confused', 'Impatient')),
    CONSTRAINT personas_version_positive CHECK (version > 0),
    CONSTRAINT personas_id_account_key UNIQUE (id, account_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS personas_team_name_idx ON personas (account_id, name) WHERE scope = 'team';
CREATE UNIQUE INDEX IF NOT EXISTS personas_personal_name_idx ON personas (account_id, owner_user_id, name) WHERE scope = 'personal';
CREATE INDEX IF NOT EXISTS personas_account_updated_idx ON personas (account_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS mock_users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    scope text NOT NULL DEFAULT 'team',
    owner_user_id uuid REFERENCES robotelos_users(user_id) ON DELETE RESTRICT,
    name text NOT NULL,
    description text,
    user_id text NOT NULL,
    actor_kind text NOT NULL DEFAULT 'account_member',
    linked_auth_user_id uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    updated_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT mock_users_scope_valid CHECK (scope IN ('team', 'personal')),
    CONSTRAINT mock_users_scope_owner_check CHECK ((scope = 'team' AND owner_user_id IS NULL) OR (scope = 'personal' AND owner_user_id IS NOT NULL)),
    CONSTRAINT mock_users_actor_kind_valid CHECK (actor_kind IN ('account_member', 'customer')),
    CONSTRAINT mock_users_name_valid CHECK (length(btrim(name)) > 0 AND char_length(name) <= 120),
    CONSTRAINT mock_users_description_valid CHECK (description IS NULL OR char_length(description) <= 2000),
    CONSTRAINT mock_users_user_id_valid CHECK (length(btrim(user_id)) > 0 AND char_length(user_id) <= 256),
    CONSTRAINT mock_users_version_positive CHECK (version > 0),
    CONSTRAINT mock_users_id_account_key UNIQUE (id, account_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS mock_users_team_user_id_idx ON mock_users (account_id, user_id) WHERE scope = 'team';
CREATE UNIQUE INDEX IF NOT EXISTS mock_users_personal_user_id_idx ON mock_users (account_id, owner_user_id, user_id) WHERE scope = 'personal';
CREATE UNIQUE INDEX IF NOT EXISTS mock_users_team_linked_auth_idx ON mock_users (account_id, linked_auth_user_id) WHERE scope = 'team' AND linked_auth_user_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS mock_users_personal_linked_auth_idx ON mock_users (account_id, owner_user_id, linked_auth_user_id) WHERE scope = 'personal' AND linked_auth_user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS mock_users_account_updated_idx ON mock_users (account_id, updated_at DESC);

ALTER TABLE personas ENABLE ROW LEVEL SECURITY;
ALTER TABLE personas FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS personas_select ON personas;
CREATE POLICY personas_select ON personas FOR SELECT TO robotelos_app
    USING (account_id = robotelos_account_id() AND (scope = 'team' OR owner_user_id = robotelos_user_id()));
DROP POLICY IF EXISTS personas_insert ON personas;
CREATE POLICY personas_insert ON personas FOR INSERT TO robotelos_app
    WITH CHECK (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'personas.manage')
        AND (scope = 'team' OR owner_user_id = robotelos_user_id()));
DROP POLICY IF EXISTS personas_update ON personas;
CREATE POLICY personas_update ON personas FOR UPDATE TO robotelos_app
    USING (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'personas.manage')
        AND (scope = 'team' OR owner_user_id = robotelos_user_id()))
    WITH CHECK (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'personas.manage')
        AND (scope = 'team' OR owner_user_id = robotelos_user_id()));
DROP POLICY IF EXISTS personas_delete ON personas;
CREATE POLICY personas_delete ON personas FOR DELETE TO robotelos_app
    USING (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'personas.manage')
        AND (scope = 'team' OR owner_user_id = robotelos_user_id()));

ALTER TABLE mock_users ENABLE ROW LEVEL SECURITY;
ALTER TABLE mock_users FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS mock_users_select ON mock_users;
CREATE POLICY mock_users_select ON mock_users FOR SELECT TO robotelos_app
    USING (account_id = robotelos_account_id() AND (scope = 'team' OR owner_user_id = robotelos_user_id()));
DROP POLICY IF EXISTS mock_users_insert ON mock_users;
CREATE POLICY mock_users_insert ON mock_users FOR INSERT TO robotelos_app
    WITH CHECK (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.manage')
        AND (scope = 'team' OR owner_user_id = robotelos_user_id()));
DROP POLICY IF EXISTS mock_users_update ON mock_users;
CREATE POLICY mock_users_update ON mock_users FOR UPDATE TO robotelos_app
    USING (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.manage')
        AND (scope = 'team' OR owner_user_id = robotelos_user_id()))
    WITH CHECK (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.manage')
        AND (scope = 'team' OR owner_user_id = robotelos_user_id()));
DROP POLICY IF EXISTS mock_users_delete ON mock_users;
CREATE POLICY mock_users_delete ON mock_users FOR DELETE TO robotelos_app
    USING (account_id = robotelos_account_id() AND robotelos_has_permission(account_id, 'tests.manage')
        AND (scope = 'team' OR owner_user_id = robotelos_user_id()));

GRANT SELECT, INSERT, UPDATE, DELETE ON personas, mock_users TO robotelos_app;

-- Personal fixture history stays visible only to its owner, including after deletion or a scope change.
CREATE OR REPLACE FUNCTION robotelos_hidden_personal_entry(p_account uuid, p_resource_id text, p_detail jsonb)
    RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT
AS $$
    SELECT
        EXISTS (
            SELECT 1 FROM agents a
            WHERE a.account_id = p_account
              AND a.scope = 'personal'
              AND a.owner_user_id IS DISTINCT FROM (SELECT robotelos_user_id())
              AND (a.id::text = p_resource_id OR a.id::text = p_detail ->> 'agentId')
        )
        OR EXISTS (
            SELECT 1 FROM personas p
            WHERE p.account_id = p_account
              AND p.scope = 'personal'
              AND p.owner_user_id IS DISTINCT FROM (SELECT robotelos_user_id())
              AND p.id::text = p_resource_id
        )
        OR EXISTS (
            SELECT 1 FROM mock_users u
            WHERE u.account_id = p_account
              AND u.scope = 'personal'
              AND u.owner_user_id IS DISTINCT FROM (SELECT robotelos_user_id())
              AND u.id::text = p_resource_id
        )
        OR EXISTS (
            SELECT 1
            FROM jsonb_array_elements_text(COALESCE(p_detail -> 'privateOwnerUserIds', '[]'::jsonb)) AS private_owner(user_id)
            WHERE private_owner.user_id IS DISTINCT FROM (SELECT robotelos_user_id())::text
        )
$$;
