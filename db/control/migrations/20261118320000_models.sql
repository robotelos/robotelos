-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- AI models for the web UI, the CLI and the MCP server (docs/architecture/web-slices-on-control-plane.md, step 2).
--
-- The tables are created by 20261117110000_ai_models.sql (the Models API of the first line, moved into this chain by the
-- control plane) and extended by 20261117120000_agent_model_versions.sql (parameters, secret_ref, the key agents
-- point at). This migration brings them to the shape the UI, the CLI and MCP use on the control plane:
--
--   ai_models          version (the number a client names as expected_version), the composite key, the composite
--                      pointer to the current version
--   ai_model_versions  no sealed credential: the columns credential_ciphertext and credential_key_id are dropped
--
-- A credential is a reference, never a value (ADR 0005 and 0016, decisions 11 to 13): the version holds the logical
-- name `secret_ref`, the value lives in the secret store behind the credential intake. A sealed credential that an
-- earlier migration stored is not carried over; set it again through the intake (the migration says how many there were).
--
-- Permissions live in the database. The first line's policies `account_read` and `account_write` (and the catch-all
-- `account_isolation` of older chains) are replaced, because permissive policies are OR-ed and a second policy next
-- to them would restrict nothing. Reading stays open to the account (an agent author reads model versions);
-- inserting, updating and deleting need `models.manage` in the account.

-- Who may manage models ------------------------------------------------------------------------------------------

INSERT INTO role_permissions (role, permission) VALUES
    ('owner', 'models.manage'), ('maintainer', 'models.manage'),
    ('owner', 'models.read'), ('maintainer', 'models.read'), ('developer', 'models.read'),
    ('reporter', 'models.read'), ('operator', 'models.read')
ON CONFLICT (role, permission) DO NOTHING;

-- True when the user of this transaction (robotelos.user_id) is a member of the account and the member's role holds the
-- permission. It runs with the caller's rights, so the membership policies apply to what it reads.
CREATE OR REPLACE FUNCTION robotelos_has_permission(p_account uuid, p_permission text) RETURNS boolean
    LANGUAGE sql STABLE
AS $$
    SELECT EXISTS (
        SELECT 1
        FROM accounts_memberships m
        JOIN role_permissions rp ON rp.role = m.account_role AND rp.permission = p_permission
        WHERE m.account_id = p_account
          AND m.user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid)
$$;

-- Columns ----------------------------------------------------------------------------------------------------------

ALTER TABLE ai_models
    ADD COLUMN IF NOT EXISTS model_type text NOT NULL DEFAULT 'chat',
    ADD COLUMN IF NOT EXISTS labels jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS is_active boolean NOT NULL DEFAULT true,
    ADD COLUMN IF NOT EXISTS current_version_id uuid,
    ADD COLUMN IF NOT EXISTS updated_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS version integer NOT NULL DEFAULT 1;

DO $$
BEGIN
    -- A key of (id, account) so that a model's pointer to its current version can carry the account.
    ALTER TABLE ai_models ADD CONSTRAINT ai_models_id_account_key UNIQUE (id, account_id);
EXCEPTION WHEN duplicate_object OR duplicate_table THEN NULL;
END
$$;

-- The sealed credential of the first line: gone, a credential is a reference now.
DO $$
DECLARE
    sealed bigint;
BEGIN
    IF EXISTS (SELECT 1 FROM information_schema.columns
                WHERE table_name = 'ai_model_versions' AND column_name = 'credential_ciphertext'
                  AND table_schema = current_schema()) THEN
        EXECUTE 'SELECT count(*) FROM ai_model_versions WHERE credential_ciphertext IS NOT NULL' INTO sealed;
        IF sealed > 0 THEN
            RAISE NOTICE '% sealed model credential(s) are not carried over: set them again through the credential intake', sealed;
        END IF;
        ALTER TABLE ai_model_versions DROP COLUMN credential_ciphertext, DROP COLUMN credential_key_id;
    END IF;
END
$$;

ALTER TABLE ai_model_versions
    ADD COLUMN IF NOT EXISTS auth_strategy text NOT NULL DEFAULT 'api_key',
    ADD COLUMN IF NOT EXISTS auth_config jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS context_window integer,
    ADD COLUMN IF NOT EXISTS max_output_tokens integer,
    ADD COLUMN IF NOT EXISTS capabilities text[] NOT NULL DEFAULT '{}';

-- The first line's column has no default; the fixtures and writers of the control chain that do not name an
-- authentication strategy mean a key.
ALTER TABLE ai_model_versions ALTER COLUMN auth_strategy SET DEFAULT 'api_key';
-- Nor do the ids have one: a row written without an id (a fixture, a script) gets its own, as on the other tables.
ALTER TABLE ai_models ALTER COLUMN id SET DEFAULT gen_random_uuid();
ALTER TABLE ai_model_versions ALTER COLUMN id SET DEFAULT gen_random_uuid();

-- A name is limited by a check (the constraint below), not by the column type: the database says 'check violation' where
-- the first line's varchar(64) said 'value too long'.
ALTER TABLE ai_models ALTER COLUMN name TYPE text;

-- A version belongs to a model of its own account: the key carries the account, like every key of the dependency
-- tables. The first line's single-column key (with cascading delete) is replaced; the service deletes the versions
-- of a model first, under `robotelos.deleting_model`, and a version that an agent version pins cannot go at all.
ALTER TABLE ai_model_versions DROP CONSTRAINT IF EXISTS ai_model_versions_ai_model_id_fkey;
ALTER TABLE ai_model_versions DROP CONSTRAINT IF EXISTS ai_model_versions_model_fk;
ALTER TABLE ai_model_versions ADD CONSTRAINT ai_model_versions_model_fk
    FOREIGN KEY (ai_model_id, account_id) REFERENCES ai_models (id, account_id) ON DELETE RESTRICT;

-- Rules the service also applies (and the .proto declares); the database repeats them as constraints. They are added
-- NOT VALID so that a row written before this migration does not stop it; every new or changed row is checked.
DO $$
DECLARE
    c record;
BEGIN
    FOR c IN SELECT * FROM (VALUES
        ('ai_models', 'ai_models_name_length', 'CHECK (char_length(name) BETWEEN 1 AND 64)'),
        ('ai_models', 'ai_models_model_type_valid', 'CHECK (model_type IN (''chat'', ''embedding'', ''image''))'),
        ('ai_models', 'ai_models_labels_object', 'CHECK (jsonb_typeof(labels) = ''object'')'),
        ('ai_model_versions', 'ai_model_versions_provider_valid',
            'CHECK (provider IN (''openai'', ''azure'', ''anthropic'', ''google'', ''aws'', ''huggingface'', ''cohere''))'),
        ('ai_model_versions', 'ai_model_versions_model_length', 'CHECK (char_length(provider_model_id) BETWEEN 1 AND 256)'),
        ('ai_model_versions', 'ai_model_versions_auth_strategy_valid',
            'CHECK (auth_strategy IN (''api_key'', ''iam'', ''service_account'', ''oauth''))'),
        ('ai_model_versions', 'ai_model_versions_auth_config_object', 'CHECK (jsonb_typeof(auth_config) = ''object'')'),
        ('ai_model_versions', 'ai_model_versions_context_window_positive', 'CHECK (context_window IS NULL OR context_window > 0)'),
        ('ai_model_versions', 'ai_model_versions_max_output_positive', 'CHECK (max_output_tokens IS NULL OR max_output_tokens > 0)'),
        -- A reference is a logical name. A value (a key, a token) is refused here, whatever the caller meant it to be.
        ('ai_model_versions', 'ai_model_versions_secret_ref_is_a_reference',
            'CHECK (secret_ref IS NULL OR secret_ref ~ ''^secret://[a-z0-9][a-z0-9._/-]{0,200}$'')')
    ) AS v(tbl, name, definition) LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = c.name AND conrelid = to_regclass(c.tbl)) THEN
            EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I %s NOT VALID', c.tbl, c.name, c.definition);
        END IF;
    END LOOP;
END
$$;

-- The current version ---------------------------------------------------------------------------------------------

-- Composite, like every key of the dependency tables, so a model cannot point at another account's version. The first
-- line's single-column key of the same name is replaced. Deleting a version (only while its model is deleted) clears the
-- pointer and keeps the account.
ALTER TABLE ai_models DROP CONSTRAINT IF EXISTS ai_models_current_version_fk;
ALTER TABLE ai_models ADD CONSTRAINT ai_models_current_version_fk
    FOREIGN KEY (current_version_id, account_id) REFERENCES ai_model_versions (id, account_id)
    ON DELETE SET NULL (current_version_id);

-- A new version becomes the current one, and the model's `version` is the number of that version: one number that a
-- client names as expected_version. The database keeps both, so every writer (the service, a fixture) agrees.
CREATE OR REPLACE FUNCTION robotelos_ai_model_version_inserted() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE ai_models
       SET current_version_id = NEW.id, version = NEW.version
     WHERE id = NEW.ai_model_id AND account_id = NEW.account_id
       AND (current_version_id IS NULL OR version < NEW.version);
    RETURN NULL;
END
$$;
DROP TRIGGER IF EXISTS ai_model_versions_current ON ai_model_versions;
CREATE TRIGGER ai_model_versions_current AFTER INSERT ON ai_model_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_ai_model_version_inserted();

-- Models created before this migration have versions and no pointer.
UPDATE ai_models m
   SET current_version_id = v.id, version = v.version
  FROM (SELECT DISTINCT ON (ai_model_id) id, ai_model_id, version FROM ai_model_versions ORDER BY ai_model_id, version DESC) v
 WHERE v.ai_model_id = m.id AND m.current_version_id IS NULL;

-- A version is immutable, with one exception: deleting a model deletes its versions. The service names the model in
-- `robotelos.deleting_model` for the transaction; the delete of a version that an agent version still pins fails on the
-- RESTRICT key of agent_versions, so a pinned (and with it a released) version cannot go.
CREATE OR REPLACE FUNCTION robotelos_ai_model_version_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'DELETE' AND OLD.ai_model_id::text = current_setting('robotelos.deleting_model', true) THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION '% rows are immutable', TG_TABLE_NAME USING ERRCODE = '55000';
END
$$;
DROP TRIGGER IF EXISTS ai_model_versions_immutable ON ai_model_versions;
CREATE TRIGGER ai_model_versions_immutable BEFORE UPDATE OR DELETE ON ai_model_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_ai_model_version_guard();

-- Row level security: the account, and for a change the permission --------------------------------------------------

DROP POLICY IF EXISTS account_isolation ON ai_models;
DROP POLICY IF EXISTS account_isolation ON ai_model_versions;
DROP POLICY IF EXISTS account_read ON ai_models;
DROP POLICY IF EXISTS account_read ON ai_model_versions;
DROP POLICY IF EXISTS account_write ON ai_models;
DROP POLICY IF EXISTS account_write ON ai_model_versions;
DROP FUNCTION IF EXISTS robotelos_can_manage_models(uuid);

DROP POLICY IF EXISTS models_select ON ai_models;
CREATE POLICY models_select ON ai_models FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()));
DROP POLICY IF EXISTS models_insert ON ai_models;
CREATE POLICY models_insert ON ai_models FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'models.manage'));
DROP POLICY IF EXISTS models_update ON ai_models;
CREATE POLICY models_update ON ai_models FOR UPDATE TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'models.manage'))
    WITH CHECK (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'models.manage'));
DROP POLICY IF EXISTS models_delete ON ai_models;
CREATE POLICY models_delete ON ai_models FOR DELETE TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'models.manage'));

DROP POLICY IF EXISTS model_versions_select ON ai_model_versions;
CREATE POLICY model_versions_select ON ai_model_versions FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()));
DROP POLICY IF EXISTS model_versions_insert ON ai_model_versions;
CREATE POLICY model_versions_insert ON ai_model_versions FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'models.manage'));
DROP POLICY IF EXISTS model_versions_delete ON ai_model_versions;
CREATE POLICY model_versions_delete ON ai_model_versions FOR DELETE TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'models.manage'));

GRANT DELETE ON ai_models, ai_model_versions TO robotelos_app;
-- A version is immutable: the application has no right to update one (the first line granted it).
REVOKE UPDATE ON ai_model_versions FROM robotelos_app;
