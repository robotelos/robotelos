-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Skills for the web UI, the CLI and the MCP server (docs/architecture/web-slices-on-control-plane.md, step 4).
--
-- The tables of the control chain stay the truth; what the UI's data model needs on top is added to them:
--
--   skills          scope (team or personal) with its owner, current_version_id, updated_by
--   skill_versions  modality, channels, examples and features; the instructions are the existing `content` column
--
-- `metadata` stays what the compiler reads; the UI does not write it. The tools a version allows (skill_version_tools)
-- come with the MCP servers and tools slice (step 5): they point at the MCP server tables, which do not exist yet.
--
-- A personal skill belongs to its owner: no other member of the account sees it, and neither do its versions. That is
-- decided here, in row level security, and not only in the service, so no other writer of these tables can bypass it.
--
-- Permissions live in the database, as for models and prompts: the catch-all policy `account_isolation` is replaced,
-- because permissive policies are OR-ed and a second policy next to it would restrict nothing. Reading is open to the
-- account's members (an agent author reads skill versions); inserting, updating and deleting need `skills.manage` in
-- the account.

-- Who may read and manage skills ----------------------------------------------------------------------------------

INSERT INTO role_permissions (role, permission) VALUES
    ('owner', 'skills.manage'), ('maintainer', 'skills.manage'), ('developer', 'skills.manage'),
    ('owner', 'skills.read'), ('maintainer', 'skills.read'), ('developer', 'skills.read'),
    ('reporter', 'skills.read'), ('operator', 'skills.read')
ON CONFLICT (role, permission) DO NOTHING;

-- Columns ----------------------------------------------------------------------------------------------------------

ALTER TABLE skills
    ADD COLUMN IF NOT EXISTS scope text NOT NULL DEFAULT 'team',
    -- A member who owns personal skills cannot be deleted before they are handed over or deleted.
    ADD COLUMN IF NOT EXISTS owner_user_id uuid REFERENCES robotelos_users(user_id) ON DELETE RESTRICT,
    ADD COLUMN IF NOT EXISTS current_version_id uuid,
    ADD COLUMN IF NOT EXISTS updated_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL;

ALTER TABLE skill_versions
    ADD COLUMN IF NOT EXISTS modality text NOT NULL DEFAULT 'text',
    ADD COLUMN IF NOT EXISTS channels text[] NOT NULL DEFAULT '{web}',
    ADD COLUMN IF NOT EXISTS examples text[] NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS features jsonb NOT NULL DEFAULT '{}'::jsonb;

-- Rules the service also applies (and the .proto declares); the database repeats them as constraints. They are added
-- NOT VALID so that a row written before this migration does not stop it; every new or changed row is checked.
DO $$
DECLARE
    c record;
BEGIN
    FOR c IN SELECT * FROM (VALUES
        ('skills', 'skills_name_length', 'CHECK (char_length(name) BETWEEN 1 AND 64)'),
        ('skills', 'skills_name_format', 'CHECK (name ~ ''^[a-z0-9]([a-z0-9-]*[a-z0-9])?$'')'),
        ('skills', 'skills_name_no_consecutive_hyphens', 'CHECK (name !~ ''--'')'),
        ('skills', 'skills_scope_owner',
            'CHECK ((scope = ''team'' AND owner_user_id IS NULL) OR (scope = ''personal'' AND owner_user_id IS NOT NULL))'),
        ('skill_versions', 'skill_versions_content_present', 'CHECK (length(content) > 0)'),
        ('skill_versions', 'skill_versions_modality_valid', 'CHECK (modality IN (''text'', ''voice'', ''both''))'),
        ('skill_versions', 'skill_versions_channels_present', 'CHECK (cardinality(channels) > 0)'),
        ('skill_versions', 'skill_versions_features_object', 'CHECK (jsonb_typeof(features) = ''object'')')
    ) AS v(tbl, name, definition) LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = c.name AND conrelid = to_regclass(c.tbl)) THEN
            EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I %s NOT VALID', c.tbl, c.name, c.definition);
        END IF;
    END LOOP;
END
$$;

-- Names: unique among the team skills of an account and among the personal skills of one owner ---------------------

ALTER TABLE skills DROP CONSTRAINT IF EXISTS skills_account_name_unique;
CREATE UNIQUE INDEX IF NOT EXISTS skills_team_name_idx ON skills (account_id, name) WHERE scope = 'team';
CREATE UNIQUE INDEX IF NOT EXISTS skills_personal_name_idx ON skills (account_id, owner_user_id, name) WHERE scope = 'personal';

-- The current version ---------------------------------------------------------------------------------------------

DO $$
BEGIN
    -- Composite, like every key of the dependency tables, so a skill cannot point at another account's version.
    -- Deleting a version (only while its skill is deleted) clears the pointer and keeps the account.
    ALTER TABLE skills ADD CONSTRAINT skills_current_version_fk
        FOREIGN KEY (current_version_id, account_id) REFERENCES skill_versions (id, account_id)
        ON DELETE SET NULL (current_version_id);
EXCEPTION WHEN duplicate_object THEN NULL;
END
$$;

-- A new version becomes the current one, and the skill's `version` is the number of that version: one number that a
-- client names as expected_version. Only a change of what a version holds is a new version, so the number moves with
-- those changes and not with a rename.
CREATE OR REPLACE FUNCTION robotelos_skill_version_inserted() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE skills
       SET current_version_id = NEW.id, version = NEW.version
     WHERE id = NEW.skill_id AND account_id = NEW.account_id
       AND (current_version_id IS NULL OR version < NEW.version);
    RETURN NULL;
END
$$;
DROP TRIGGER IF EXISTS skill_versions_current ON skill_versions;
CREATE TRIGGER skill_versions_current AFTER INSERT ON skill_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_skill_version_inserted();

-- Skills created before this migration have versions and no pointer.
UPDATE skills s
   SET current_version_id = v.id, version = v.version
  FROM (SELECT DISTINCT ON (skill_id) id, skill_id, version FROM skill_versions ORDER BY skill_id, version DESC) v
 WHERE v.skill_id = s.id AND s.current_version_id IS NULL;

-- A version is immutable, with one exception: deleting a skill deletes its versions. The service names the skill in
-- `robotelos.deleting_skill` for the transaction; the delete of a version that an agent version still pins fails on the
-- RESTRICT key of agent_version_skills, so a pinned (and with it a released) version cannot go.
CREATE OR REPLACE FUNCTION robotelos_skill_version_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'DELETE' AND OLD.skill_id::text = current_setting('robotelos.deleting_skill', true) THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION '% rows are immutable', TG_TABLE_NAME USING ERRCODE = '55000';
END
$$;
DROP TRIGGER IF EXISTS skill_versions_immutable ON skill_versions;
CREATE TRIGGER skill_versions_immutable BEFORE UPDATE OR DELETE ON skill_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_skill_version_guard();

-- Row level security: the account, the scope, and for a change the permission ---------------------------------------

DROP POLICY IF EXISTS account_isolation ON skills;
DROP POLICY IF EXISTS account_isolation ON skill_versions;

-- What a user may see of a skill row: the team's skills, and their own personal ones. The version policies ask the
-- skills table, so a version is exactly as visible as its skill.
DROP POLICY IF EXISTS skills_select ON skills;
CREATE POLICY skills_select ON skills FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())));
DROP POLICY IF EXISTS skills_insert ON skills;
CREATE POLICY skills_insert ON skills FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'skills.manage')
        AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())));
DROP POLICY IF EXISTS skills_update ON skills;
CREATE POLICY skills_update ON skills FOR UPDATE TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'skills.manage')
        AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())))
    WITH CHECK (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'skills.manage')
        AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())));
DROP POLICY IF EXISTS skills_delete ON skills;
CREATE POLICY skills_delete ON skills FOR DELETE TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'skills.manage')
        AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())));

DROP POLICY IF EXISTS skill_versions_select ON skill_versions;
CREATE POLICY skill_versions_select ON skill_versions FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id())
        AND EXISTS (SELECT 1 FROM skills s WHERE s.id = skill_versions.skill_id AND s.account_id = skill_versions.account_id));
DROP POLICY IF EXISTS skill_versions_insert ON skill_versions;
CREATE POLICY skill_versions_insert ON skill_versions FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'skills.manage')
        AND EXISTS (SELECT 1 FROM skills s WHERE s.id = skill_versions.skill_id AND s.account_id = skill_versions.account_id));
DROP POLICY IF EXISTS skill_versions_delete ON skill_versions;
CREATE POLICY skill_versions_delete ON skill_versions FOR DELETE TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'skills.manage')
        AND EXISTS (SELECT 1 FROM skills s WHERE s.id = skill_versions.skill_id AND s.account_id = skill_versions.account_id));

GRANT DELETE ON skills, skill_versions TO robotelos_app;
