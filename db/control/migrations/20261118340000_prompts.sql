-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Prompts for the web UI, the CLI and the MCP server (docs/architecture/web-slices-on-control-plane.md, step 3).
--
-- The tables of the control chain stay the truth; what the UI's data model needs on top is added to them:
--
--   prompts          prompt_type, features, scope (team or personal) with its owner, current_version_id, updated_by
--   prompt_versions  args, messages and the output contract (mode, schema, enum values, examples, strictness)
--
-- A personal prompt belongs to its owner: no other member of the account sees it, and neither do its versions. That
-- is decided here, in row level security, and not only in the service, so no other writer of these tables (a
-- fixture, a script, a later service) can bypass it.
--
-- Permissions live in the database, as for models: the catch-all policy `account_isolation` is replaced, because
-- permissive policies are OR-ed and a second policy next to it would restrict nothing. Reading is open to the
-- account's members (an agent author reads prompt versions); inserting, updating and deleting need
-- `prompts.manage` in the account.

-- Who may read and manage prompts --------------------------------------------------------------------------------

INSERT INTO role_permissions (role, permission) VALUES
    ('owner', 'prompts.manage'), ('maintainer', 'prompts.manage'), ('developer', 'prompts.manage'),
    ('owner', 'prompts.read'), ('maintainer', 'prompts.read'), ('developer', 'prompts.read'),
    ('reporter', 'prompts.read'), ('operator', 'prompts.read')
ON CONFLICT (role, permission) DO NOTHING;

-- The user of this transaction (robotelos.user_id), or NULL when none is set.
CREATE OR REPLACE FUNCTION robotelos_user_id() RETURNS uuid
    LANGUAGE sql STABLE
AS $$ SELECT NULLIF(current_setting('robotelos.user_id', true), '')::uuid $$;

-- Columns ----------------------------------------------------------------------------------------------------------

ALTER TABLE prompts
    ADD COLUMN IF NOT EXISTS prompt_type text NOT NULL DEFAULT 'completion',
    ADD COLUMN IF NOT EXISTS features jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS scope text NOT NULL DEFAULT 'team',
    -- A member who owns personal prompts cannot be deleted before they are handed over or deleted.
    ADD COLUMN IF NOT EXISTS owner_user_id uuid REFERENCES robotelos_users(user_id) ON DELETE RESTRICT,
    ADD COLUMN IF NOT EXISTS current_version_id uuid,
    ADD COLUMN IF NOT EXISTS updated_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL;

ALTER TABLE prompt_versions
    ADD COLUMN IF NOT EXISTS args jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS messages jsonb,
    ADD COLUMN IF NOT EXISTS output_mode text NOT NULL DEFAULT 'text',
    ADD COLUMN IF NOT EXISTS output_schema jsonb,
    ADD COLUMN IF NOT EXISTS output_enum_values text[],
    ADD COLUMN IF NOT EXISTS output_examples jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS output_strict boolean NOT NULL DEFAULT true;

-- Rules the service also applies (and the .proto declares); the database repeats them as constraints. They are added
-- NOT VALID so that a row written before this migration does not stop it; every new or changed row is checked.
DO $$
DECLARE
    c record;
BEGIN
    FOR c IN SELECT * FROM (VALUES
        ('prompts', 'prompts_name_length', 'CHECK (char_length(name) BETWEEN 1 AND 64)'),
        ('prompts', 'prompts_name_format', 'CHECK (name ~ ''^[a-z0-9]([a-z0-9-]*[a-z0-9])?$'')'),
        ('prompts', 'prompts_name_no_consecutive_hyphens', 'CHECK (name !~ ''--'')'),
        ('prompts', 'prompts_type_valid', 'CHECK (prompt_type IN (''chat'', ''completion'', ''personality''))'),
        ('prompts', 'prompts_features_object', 'CHECK (jsonb_typeof(features) = ''object'')'),
        ('prompts', 'prompts_scope_owner',
            'CHECK ((scope = ''team'' AND owner_user_id IS NULL) OR (scope = ''personal'' AND owner_user_id IS NOT NULL))'),
        ('prompt_versions', 'prompt_versions_content_present', 'CHECK (length(content) > 0)'),
        ('prompt_versions', 'prompt_versions_args_list', 'CHECK (jsonb_typeof(args) = ''array'')'),
        ('prompt_versions', 'prompt_versions_messages_list', 'CHECK (messages IS NULL OR jsonb_typeof(messages) = ''array'')'),
        ('prompt_versions', 'prompt_versions_output_mode_valid', 'CHECK (output_mode IN (''text'', ''object'', ''array'', ''enum''))'),
        ('prompt_versions', 'prompt_versions_output_examples_list', 'CHECK (jsonb_typeof(output_examples) = ''array'')')
    ) AS v(tbl, name, definition) LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = c.name AND conrelid = to_regclass(c.tbl)) THEN
            EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I %s NOT VALID', c.tbl, c.name, c.definition);
        END IF;
    END LOOP;
END
$$;

-- Names: unique among the team prompts of an account and among the personal prompts of one owner ----------------

ALTER TABLE prompts DROP CONSTRAINT IF EXISTS prompts_account_name_unique;
CREATE UNIQUE INDEX IF NOT EXISTS prompts_team_name_idx ON prompts (account_id, name) WHERE scope = 'team';
CREATE UNIQUE INDEX IF NOT EXISTS prompts_personal_name_idx ON prompts (account_id, owner_user_id, name) WHERE scope = 'personal';

-- The current version ---------------------------------------------------------------------------------------------

DO $$
BEGIN
    -- Composite, like every key of the dependency tables, so a prompt cannot point at another account's version.
    -- Deleting a version (only while its prompt is deleted) clears the pointer and keeps the account.
    ALTER TABLE prompts ADD CONSTRAINT prompts_current_version_fk
        FOREIGN KEY (current_version_id, account_id) REFERENCES prompt_versions (id, account_id)
        ON DELETE SET NULL (current_version_id);
EXCEPTION WHEN duplicate_object THEN NULL;
END
$$;

-- A new version becomes the current one, and the prompt's `version` is the number of that version: one number that a
-- client names as expected_version. Every change of a prompt is a new version, so the number moves with every change.
CREATE OR REPLACE FUNCTION robotelos_prompt_version_inserted() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE prompts
       SET current_version_id = NEW.id, version = NEW.version
     WHERE id = NEW.prompt_id AND account_id = NEW.account_id
       AND (current_version_id IS NULL OR version < NEW.version);
    RETURN NULL;
END
$$;
DROP TRIGGER IF EXISTS prompt_versions_current ON prompt_versions;
CREATE TRIGGER prompt_versions_current AFTER INSERT ON prompt_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_prompt_version_inserted();

-- Prompts created before this migration have versions and no pointer.
UPDATE prompts p
   SET current_version_id = v.id, version = v.version
  FROM (SELECT DISTINCT ON (prompt_id) id, prompt_id, version FROM prompt_versions ORDER BY prompt_id, version DESC) v
 WHERE v.prompt_id = p.id AND p.current_version_id IS NULL;

-- A version is immutable, with one exception: deleting a prompt deletes its versions. The service names the prompt in
-- `robotelos.deleting_prompt` for the transaction; the delete of a version that an agent version still pins fails on the
-- RESTRICT key of agent_versions, so a pinned (and with it a released) version cannot go.
CREATE OR REPLACE FUNCTION robotelos_prompt_version_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'DELETE' AND OLD.prompt_id::text = current_setting('robotelos.deleting_prompt', true) THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION '% rows are immutable', TG_TABLE_NAME USING ERRCODE = '55000';
END
$$;
DROP TRIGGER IF EXISTS prompt_versions_immutable ON prompt_versions;
CREATE TRIGGER prompt_versions_immutable BEFORE UPDATE OR DELETE ON prompt_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_prompt_version_guard();

-- Row level security: the account, the scope, and for a change the permission ---------------------------------------

DROP POLICY IF EXISTS account_isolation ON prompts;
DROP POLICY IF EXISTS account_isolation ON prompt_versions;

-- What a user may see of a prompt row: the team's prompts, and their own personal ones. The version policies ask the
-- prompts table, so a version is exactly as visible as its prompt.
DROP POLICY IF EXISTS prompts_select ON prompts;
CREATE POLICY prompts_select ON prompts FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())));
DROP POLICY IF EXISTS prompts_insert ON prompts;
CREATE POLICY prompts_insert ON prompts FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'prompts.manage')
        AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())));
DROP POLICY IF EXISTS prompts_update ON prompts;
CREATE POLICY prompts_update ON prompts FOR UPDATE TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'prompts.manage')
        AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())))
    WITH CHECK (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'prompts.manage')
        AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())));
DROP POLICY IF EXISTS prompts_delete ON prompts;
CREATE POLICY prompts_delete ON prompts FOR DELETE TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'prompts.manage')
        AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())));

DROP POLICY IF EXISTS prompt_versions_select ON prompt_versions;
CREATE POLICY prompt_versions_select ON prompt_versions FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id())
        AND EXISTS (SELECT 1 FROM prompts p WHERE p.id = prompt_versions.prompt_id AND p.account_id = prompt_versions.account_id));
DROP POLICY IF EXISTS prompt_versions_insert ON prompt_versions;
CREATE POLICY prompt_versions_insert ON prompt_versions FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'prompts.manage')
        AND EXISTS (SELECT 1 FROM prompts p WHERE p.id = prompt_versions.prompt_id AND p.account_id = prompt_versions.account_id));
DROP POLICY IF EXISTS prompt_versions_delete ON prompt_versions;
CREATE POLICY prompt_versions_delete ON prompt_versions FOR DELETE TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'prompts.manage')
        AND EXISTS (SELECT 1 FROM prompts p WHERE p.id = prompt_versions.prompt_id AND p.account_id = prompt_versions.account_id));

GRANT DELETE ON prompts, prompt_versions TO robotelos_app;
