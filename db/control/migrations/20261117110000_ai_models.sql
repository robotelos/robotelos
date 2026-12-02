-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- AI models and their immutable versions. A version holds the non-secret
-- configuration in auth_config and the secret only as ciphertext: the API never
-- returns it, and only a component that holds the sealing key can open it.

INSERT INTO role_permissions (role, permission) VALUES
    ('owner', 'models.manage'),
    ('maintainer', 'models.manage')
ON CONFLICT (role, permission) DO NOTHING;

CREATE TABLE IF NOT EXISTS ai_models (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    name VARCHAR(64) NOT NULL CHECK (length(name) > 0),
    model_type TEXT NOT NULL DEFAULT 'chat' CHECK (model_type IN ('chat', 'embedding', 'image')),
    labels JSONB NOT NULL DEFAULT '{}'::jsonb,
    is_active BOOLEAN NOT NULL DEFAULT true,
    current_version_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    updated_by UUID REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    UNIQUE (account_id, name)
);
CREATE INDEX IF NOT EXISTS ix_ai_models_account_id ON ai_models (account_id);

CREATE TABLE IF NOT EXISTS ai_model_versions (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    ai_model_id UUID NOT NULL REFERENCES ai_models(id) ON DELETE CASCADE,
    version INT NOT NULL CHECK (version > 0),
    provider TEXT NOT NULL CHECK (provider IN ('openai', 'azure', 'anthropic', 'google', 'aws', 'huggingface', 'cohere')),
    provider_model_id TEXT NOT NULL CHECK (length(provider_model_id) > 0),
    auth_strategy TEXT NOT NULL CHECK (auth_strategy IN ('api_key', 'iam', 'service_account', 'oauth')),
    auth_config JSONB NOT NULL DEFAULT '{}'::jsonb,
    credential_ciphertext BYTEA,
    credential_key_id TEXT,
    context_window INT CHECK (context_window IS NULL OR context_window > 0),
    max_output_tokens INT CHECK (max_output_tokens IS NULL OR max_output_tokens > 0),
    capabilities TEXT[] NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    UNIQUE (ai_model_id, version),
    CHECK ((credential_ciphertext IS NULL) = (credential_key_id IS NULL))
);
CREATE INDEX IF NOT EXISTS ix_ai_model_versions_model ON ai_model_versions (ai_model_id);
CREATE INDEX IF NOT EXISTS ix_ai_model_versions_account_id ON ai_model_versions (account_id);

DO $$
BEGIN
    ALTER TABLE ai_models
        ADD CONSTRAINT ai_models_current_version_fk
        FOREIGN KEY (current_version_id) REFERENCES ai_model_versions(id) ON DELETE SET NULL;
EXCEPTION
    WHEN duplicate_object THEN NULL;
END
$$;

-- Runs with the caller's rights, so the membership policies apply to it. A user may manage models when their role in the selected account holds models.manage.
CREATE OR REPLACE FUNCTION robotelos_can_manage_models(p_account UUID) RETURNS BOOLEAN
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1
        FROM accounts_memberships m
        JOIN role_permissions rp ON rp.role = m.account_role AND rp.permission = 'models.manage'
        WHERE m.account_id = p_account
          AND m.user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid
    )
$$;

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['ai_models', 'ai_model_versions'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('DROP POLICY IF EXISTS account_read ON %I', t);
        EXECUTE format(
            'CREATE POLICY account_read ON %I FOR SELECT TO robotelos_app '
            'USING (account_id = NULLIF(current_setting(''robotelos.account_id'', true), '''')::uuid)', t);
        EXECUTE format('DROP POLICY IF EXISTS account_write ON %I', t);
        EXECUTE format(
            'CREATE POLICY account_write ON %I FOR ALL TO robotelos_app '
            'USING (account_id = NULLIF(current_setting(''robotelos.account_id'', true), '''')::uuid AND robotelos_can_manage_models(account_id)) '
            'WITH CHECK (account_id = NULLIF(current_setting(''robotelos.account_id'', true), '''')::uuid AND robotelos_can_manage_models(account_id))', t);
    END LOOP;
END
$$;

GRANT SELECT, INSERT, UPDATE, DELETE ON ai_models, ai_model_versions TO robotelos_app;
