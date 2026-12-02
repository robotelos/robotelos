-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The control plane resource model (docs/architecture/hybrid-control-plane-prd.md).
--
-- Table and column names follow the predecessor (agents, agent_versions, environments,
-- active_agent_versions, deployments) so that data and code can be migrated area by area.
-- What changes, deliberately:
--   * a working draft and a published version are both rows of agent_versions (ADR-0067);
--     a published version is immutable, enforced here and not only in the application;
--   * an agent_release is the compiled, content-addressed form of one version (ADR 0013);
--   * environments are the fixed catalog dev / stg / prod, stg disabled until enabled
--     (ADR-0060 of the predecessor); draft is an authoring state and not a target;
--   * active_agent_versions carries a generation, the desired-state counter that fleets observe;
--   * fleets, runtime pools, promotions, the outbox and the audit trail are new.
-- Tenant isolation is row level security on robotelos.account_id, as in the conversation tables.
-- Fleets see only the accounts they were granted (robotelos.fleet_id). Nothing here references
-- the conversation or engine tables: the data plane pins a release by value (ADR 0013).

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_control') THEN
        BEGIN
            CREATE ROLE robotelos_control NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_fleet') THEN
        BEGIN
            CREATE ROLE robotelos_fleet NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
END
$$;

DO $$
BEGIN
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO robotelos_control, robotelos_fleet', current_schema());
END
$$;

CREATE OR REPLACE FUNCTION robotelos_account_id() RETURNS uuid
    LANGUAGE sql STABLE
    AS $$ SELECT NULLIF(current_setting('robotelos.account_id', true), '')::uuid $$;

CREATE OR REPLACE FUNCTION robotelos_fleet_id() RETURNS uuid
    LANGUAGE sql STABLE
    AS $$ SELECT NULLIF(current_setting('robotelos.fleet_id', true), '')::uuid $$;

-- Environments: the fixed catalog -------------------------------------------------

CREATE TABLE IF NOT EXISTS environments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    environment_name text NOT NULL,
    type text NOT NULL,
    label text NOT NULL,
    description text,
    enabled boolean NOT NULL DEFAULT true,
    sort_order integer NOT NULL DEFAULT 0,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT environments_account_name_unique UNIQUE (account_id, environment_name),
    CONSTRAINT environments_id_account_key UNIQUE (id, account_id),
    CONSTRAINT environments_name_valid CHECK (environment_name IN ('dev', 'stg', 'prod')),
    CONSTRAINT environments_type_valid CHECK (type IN ('sandbox', 'integration', 'live')),
    CONSTRAINT environments_name_type_consistent CHECK ((environment_name, type) IN
        (('dev', 'sandbox'), ('stg', 'integration'), ('prod', 'live'))),
    CONSTRAINT environments_prod_enabled CHECK (environment_name <> 'prod' OR enabled)
);

CREATE OR REPLACE FUNCTION robotelos_create_default_environments(p_account_id uuid) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT
AS $$
BEGIN
    PERFORM set_config('robotelos.seed_environments', 'on', true);
    INSERT INTO environments (account_id, environment_name, type, label, enabled, sort_order) VALUES
        (p_account_id, 'dev', 'sandbox', 'Development', true, 10),
        (p_account_id, 'stg', 'integration', 'Staging', false, 20),
        (p_account_id, 'prod', 'live', 'Production', true, 30)
    ON CONFLICT (account_id, environment_name) DO NOTHING;
    PERFORM set_config('robotelos.seed_environments', 'off', true);
END
$$;
REVOKE ALL ON FUNCTION robotelos_create_default_environments(uuid) FROM PUBLIC;

CREATE OR REPLACE FUNCTION robotelos_seed_environments_trigger() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT
AS $$
BEGIN
    PERFORM robotelos_create_default_environments(NEW.id);
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION robotelos_seed_environments_trigger() FROM PUBLIC;

DROP TRIGGER IF EXISTS accounts_seed_environments ON accounts;
CREATE TRIGGER accounts_seed_environments AFTER INSERT ON accounts
    FOR EACH ROW EXECUTE FUNCTION robotelos_seed_environments_trigger();

-- A target that has an active version cannot be disabled: drain or move it first.
CREATE OR REPLACE FUNCTION robotelos_environments_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF OLD.enabled AND NOT NEW.enabled AND EXISTS (
        SELECT 1 FROM active_agent_versions a WHERE a.environment_id = OLD.id AND a.state = 'ACTIVE') THEN
        RAISE EXCEPTION 'environment % has active versions; move them before disabling it', OLD.environment_name
            USING ERRCODE = '55000';
    END IF;
    RETURN NEW;
END
$$;

-- Dependencies: models, prompts, skills and tools, each with immutable versions ----

-- AI models and their versions are created by 20261117110000_ai_models.sql (the Models API); a later migration
-- adds what agents need from them and the foreign key of agent_versions.

CREATE TABLE IF NOT EXISTS prompts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    name text NOT NULL,
    description text,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT prompts_account_name_unique UNIQUE (account_id, name),
    CONSTRAINT prompts_id_account_key UNIQUE (id, account_id)
);
CREATE TABLE IF NOT EXISTS prompt_versions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    prompt_id uuid NOT NULL,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    version integer NOT NULL CHECK (version > 0),
    content text NOT NULL,
    status text NOT NULL DEFAULT 'published',
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT prompt_versions_unique UNIQUE (prompt_id, version),
    CONSTRAINT prompt_versions_id_account_key UNIQUE (id, account_id),
    CONSTRAINT prompt_versions_prompt_fk FOREIGN KEY (prompt_id, account_id)
        REFERENCES prompts(id, account_id) ON DELETE RESTRICT
);

CREATE TABLE IF NOT EXISTS skills (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    name text NOT NULL,
    description text,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT skills_account_name_unique UNIQUE (account_id, name),
    CONSTRAINT skills_id_account_key UNIQUE (id, account_id)
);
CREATE TABLE IF NOT EXISTS skill_versions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    skill_id uuid NOT NULL,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    version integer NOT NULL CHECK (version > 0),
    content text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    status text NOT NULL DEFAULT 'published',
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT skill_versions_unique UNIQUE (skill_id, version),
    CONSTRAINT skill_versions_id_account_key UNIQUE (id, account_id),
    CONSTRAINT skill_versions_skill_fk FOREIGN KEY (skill_id, account_id)
        REFERENCES skills(id, account_id) ON DELETE RESTRICT
);

CREATE TABLE IF NOT EXISTS mcp_tools (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    name text NOT NULL,
    server_name text NOT NULL DEFAULT '',
    description text,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT mcp_tools_account_name_unique UNIQUE (account_id, server_name, name),
    CONSTRAINT mcp_tools_id_account_key UNIQUE (id, account_id)
);
CREATE TABLE IF NOT EXISTS mcp_tool_versions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    mcp_tool_id uuid NOT NULL,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    version integer NOT NULL CHECK (version > 0),
    definition jsonb NOT NULL,
    status text NOT NULL DEFAULT 'published',
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT mcp_tool_versions_unique UNIQUE (mcp_tool_id, version),
    CONSTRAINT mcp_tool_versions_id_account_key UNIQUE (id, account_id),
    CONSTRAINT mcp_tool_versions_tool_fk FOREIGN KEY (mcp_tool_id, account_id)
        REFERENCES mcp_tools(id, account_id) ON DELETE RESTRICT,
    CONSTRAINT mcp_tool_versions_definition_object CHECK (jsonb_typeof(definition) = 'object')
);

-- A dependency version is immutable once written.
CREATE OR REPLACE FUNCTION robotelos_dependency_version_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION '% rows are immutable', TG_TABLE_NAME USING ERRCODE = '55000';
END
$$;

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['prompt_versions', 'skill_versions', 'mcp_tool_versions']
    LOOP
        EXECUTE format('DROP TRIGGER IF EXISTS %I ON %I', t || '_immutable', t);
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION robotelos_dependency_version_guard()', t || '_immutable', t);
    END LOOP;
END
$$;

-- Agents, working drafts and immutable versions -----------------------------------

CREATE TABLE IF NOT EXISTS agents (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    name text NOT NULL,
    description text,
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    visibility text NOT NULL DEFAULT 'internal',
    category text,
    -- The latest created version (never the draft); NULL until the first version exists.
    current_version_id uuid,
    -- Optimistic concurrency of the agent record. It is not the release number.
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    updated_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT agents_name_length CHECK (char_length(name) BETWEEN 1 AND 64),
    CONSTRAINT agents_name_format CHECK (name ~ '^[a-z0-9]([a-z0-9-]*[a-z0-9])?$'),
    CONSTRAINT agents_name_no_consecutive_hyphens CHECK (name !~ '--'),
    CONSTRAINT agents_visibility_valid CHECK (visibility IN ('public', 'internal')),
    CONSTRAINT agents_metadata_object CHECK (jsonb_typeof(metadata) = 'object'),
    CONSTRAINT agents_account_name_unique UNIQUE (account_id, name),
    CONSTRAINT agents_id_account_key UNIQUE (id, account_id)
);

CREATE TABLE IF NOT EXISTS agent_versions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id uuid NOT NULL,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    ai_model_version_id uuid NOT NULL,
    prompt_version_id uuid,
    personality_prompt_version_id uuid,
    temperature numeric(3, 2) DEFAULT 0.7,
    max_steps integer DEFAULT 20,
    max_output_tokens integer,
    interrupt_on jsonb NOT NULL DEFAULT '{}'::jsonb,
    guardrails_config jsonb NOT NULL DEFAULT '{"input":[],"output":[]}'::jsonb,
    execution_type text NOT NULL DEFAULT 'standard',
    runtime_behavior jsonb NOT NULL DEFAULT '{}'::jsonb,
    voice_settings jsonb,
    -- 0 for the working draft, 1, 2, ... for versions.
    version integer NOT NULL DEFAULT 0,
    is_working_draft boolean NOT NULL DEFAULT false,
    -- Counts the writes to a working draft and to the rows linked to it (trigger).
    draft_revision bigint NOT NULL DEFAULT 0,
    -- The draft_revision the latest Create version took.
    released_revision bigint NOT NULL DEFAULT 0,
    visibility text NOT NULL DEFAULT 'private',
    status text NOT NULL DEFAULT 'draft',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    updated_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT agent_versions_state_valid CHECK (
        (is_working_draft AND version = 0 AND status = 'draft')
        OR (NOT is_working_draft AND version > 0 AND status IN ('published', 'retired'))),
    CONSTRAINT agent_versions_execution_type_valid CHECK (execution_type IN ('standard', 'state_machine')),
    CONSTRAINT agent_versions_guardrails_shape CHECK (
        jsonb_typeof(guardrails_config) = 'object'
        AND jsonb_typeof(guardrails_config -> 'input') = 'array'
        AND jsonb_typeof(guardrails_config -> 'output') = 'array'),
    CONSTRAINT agent_versions_runtime_behavior_object CHECK (jsonb_typeof(runtime_behavior) = 'object'),
    CONSTRAINT agent_versions_interrupt_on_object CHECK (jsonb_typeof(interrupt_on) = 'object'),
    CONSTRAINT agent_versions_id_account_key UNIQUE (id, account_id),
    CONSTRAINT agent_versions_id_agent_account_key UNIQUE (id, agent_id, account_id),
    CONSTRAINT agent_versions_agent_fk FOREIGN KEY (agent_id, account_id)
        REFERENCES agents(id, account_id) ON DELETE RESTRICT,
    CONSTRAINT agent_versions_prompt_fk FOREIGN KEY (prompt_version_id, account_id)
        REFERENCES prompt_versions(id, account_id) ON DELETE RESTRICT,
    CONSTRAINT agent_versions_personality_fk FOREIGN KEY (personality_prompt_version_id, account_id)
        REFERENCES prompt_versions(id, account_id) ON DELETE RESTRICT
);
CREATE UNIQUE INDEX IF NOT EXISTS agent_versions_agent_version_unique ON agent_versions (agent_id, version);
CREATE UNIQUE INDEX IF NOT EXISTS agent_versions_one_working_draft_per_agent
    ON agent_versions (agent_id) WHERE is_working_draft;
CREATE INDEX IF NOT EXISTS idx_agent_versions_account ON agent_versions (account_id, agent_id);

DO $$
BEGIN
    ALTER TABLE agents ADD CONSTRAINT agents_current_version_fk
        FOREIGN KEY (current_version_id, id, account_id) REFERENCES agent_versions (id, agent_id, account_id);
EXCEPTION WHEN duplicate_object THEN NULL;
END
$$;

-- A published version holds still: only its status may change, between published and retired.
CREATE OR REPLACE FUNCTION robotelos_agent_versions_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF OLD.is_working_draft THEN
            RETURN OLD;
        END IF;
        RAISE EXCEPTION 'a published agent version cannot be deleted' USING ERRCODE = '55000';
    END IF;
    IF OLD.is_working_draft THEN
        IF NOT NEW.is_working_draft THEN
            RAISE EXCEPTION 'a working draft cannot become a version; create a version from it' USING ERRCODE = '55000';
        END IF;
        RETURN NEW;
    END IF;
    IF (to_jsonb(NEW) - 'status' - 'updated_at' - 'updated_by')
       IS DISTINCT FROM (to_jsonb(OLD) - 'status' - 'updated_at' - 'updated_by') THEN
        RAISE EXCEPTION 'a published agent version is immutable; only its status may change' USING ERRCODE = '55000';
    END IF;
    RETURN NEW;
END
$$;
DROP TRIGGER IF EXISTS agent_versions_guard ON agent_versions;
CREATE TRIGGER agent_versions_guard BEFORE UPDATE OR DELETE ON agent_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_agent_versions_guard();

-- The working draft's change counter: every writer is counted, not only the application.
CREATE OR REPLACE FUNCTION robotelos_bump_draft_revision() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.is_working_draft
       AND (to_jsonb(NEW) - 'draft_revision' - 'released_revision' - 'updated_at' - 'updated_by')
           IS DISTINCT FROM
           (to_jsonb(OLD) - 'draft_revision' - 'released_revision' - 'updated_at' - 'updated_by') THEN
        NEW.draft_revision := OLD.draft_revision + 1;
    END IF;
    RETURN NEW;
END
$$;
DROP TRIGGER IF EXISTS agent_versions_bump_draft_revision ON agent_versions;
CREATE TRIGGER agent_versions_bump_draft_revision BEFORE UPDATE ON agent_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_bump_draft_revision();

-- Links from a version to its dependencies. Only a working draft can change them.
CREATE TABLE IF NOT EXISTS agent_version_prompts (
    agent_version_id uuid NOT NULL,
    prompt_version_id uuid NOT NULL,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    added_at timestamptz NOT NULL DEFAULT now(),
    added_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    PRIMARY KEY (agent_version_id, prompt_version_id),
    FOREIGN KEY (agent_version_id, account_id) REFERENCES agent_versions(id, account_id) ON DELETE CASCADE,
    FOREIGN KEY (prompt_version_id, account_id) REFERENCES prompt_versions(id, account_id) ON DELETE RESTRICT
);
CREATE TABLE IF NOT EXISTS agent_version_skills (
    agent_version_id uuid NOT NULL,
    skill_version_id uuid NOT NULL,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    added_at timestamptz NOT NULL DEFAULT now(),
    added_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    PRIMARY KEY (agent_version_id, skill_version_id),
    FOREIGN KEY (agent_version_id, account_id) REFERENCES agent_versions(id, account_id) ON DELETE CASCADE,
    FOREIGN KEY (skill_version_id, account_id) REFERENCES skill_versions(id, account_id) ON DELETE RESTRICT
);
CREATE TABLE IF NOT EXISTS agent_version_tools (
    agent_version_id uuid NOT NULL,
    mcp_tool_version_id uuid NOT NULL,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    added_at timestamptz NOT NULL DEFAULT now(),
    added_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    PRIMARY KEY (agent_version_id, mcp_tool_version_id),
    FOREIGN KEY (agent_version_id, account_id) REFERENCES agent_versions(id, account_id) ON DELETE CASCADE,
    FOREIGN KEY (mcp_tool_version_id, account_id) REFERENCES mcp_tool_versions(id, account_id) ON DELETE RESTRICT
);
-- Sub-agents: a version links to published versions of other agents, pinned.
CREATE TABLE IF NOT EXISTS agent_version_agents (
    parent_agent_version_id uuid NOT NULL,
    child_agent_version_id uuid NOT NULL,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    added_at timestamptz NOT NULL DEFAULT now(),
    added_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    PRIMARY KEY (parent_agent_version_id, child_agent_version_id),
    FOREIGN KEY (parent_agent_version_id, account_id) REFERENCES agent_versions(id, account_id) ON DELETE CASCADE,
    FOREIGN KEY (child_agent_version_id, account_id) REFERENCES agent_versions(id, account_id) ON DELETE RESTRICT,
    CONSTRAINT agent_version_agents_no_self_link CHECK (parent_agent_version_id <> child_agent_version_id)
);

CREATE OR REPLACE FUNCTION robotelos_agent_version_link_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
DECLARE
    parent_col text := TG_ARGV[0];
    parent_id uuid;
    is_draft boolean;
    sealed boolean;
    child_draft boolean;
BEGIN
    IF TG_OP = 'DELETE' THEN
        parent_id := (to_jsonb(OLD) ->> parent_col)::uuid;
    ELSE
        parent_id := (to_jsonb(NEW) ->> parent_col)::uuid;
    END IF;
    SELECT v.is_working_draft, EXISTS (SELECT 1 FROM agent_releases r WHERE r.agent_version_id = v.id)
      INTO is_draft, sealed FROM agent_versions v WHERE v.id = parent_id;
    -- A parent that no longer exists is being deleted with its links (cascade). A version is
    -- open for its links only inside the transaction that creates it, until its release exists.
    IF is_draft IS NOT NULL AND NOT is_draft AND sealed THEN
        RAISE EXCEPTION 'the dependencies of a published agent version cannot change' USING ERRCODE = '55000';
    END IF;
    IF TG_TABLE_NAME = 'agent_version_agents' AND TG_OP <> 'DELETE' THEN
        SELECT is_working_draft INTO child_draft FROM agent_versions WHERE id = NEW.child_agent_version_id;
        IF child_draft THEN
            RAISE EXCEPTION 'a sub-agent link must pin a created version, not a working draft' USING ERRCODE = '55000';
        END IF;
        IF EXISTS (
            WITH RECURSIVE reachable(id) AS (
                SELECT NEW.child_agent_version_id
                UNION
                SELECT l.child_agent_version_id FROM agent_version_agents l JOIN reachable r ON l.parent_agent_version_id = r.id
            ) SELECT 1 FROM reachable WHERE id = NEW.parent_agent_version_id) THEN
            RAISE EXCEPTION 'sub-agent links must not form a cycle' USING ERRCODE = '23514';
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END
$$;

CREATE OR REPLACE FUNCTION robotelos_bump_draft_revision_for_link() RETURNS trigger
    LANGUAGE plpgsql
AS $$
DECLARE
    old_id uuid;
    new_id uuid;
BEGIN
    IF TG_OP IN ('UPDATE', 'DELETE') THEN
        old_id := (to_jsonb(OLD) ->> TG_ARGV[0])::uuid;
    END IF;
    IF TG_OP IN ('INSERT', 'UPDATE') THEN
        new_id := (to_jsonb(NEW) ->> TG_ARGV[0])::uuid;
    END IF;
    UPDATE agent_versions SET draft_revision = draft_revision + 1
     WHERE is_working_draft AND id IN (old_id, new_id);
    RETURN NULL;
END
$$;

DO $$
DECLARE
    link record;
BEGIN
    FOR link IN SELECT * FROM (VALUES
        ('agent_version_prompts', 'agent_version_id'),
        ('agent_version_skills', 'agent_version_id'),
        ('agent_version_tools', 'agent_version_id'),
        ('agent_version_agents', 'parent_agent_version_id')) AS t(table_name, parent_column)
    LOOP
        EXECUTE format('DROP TRIGGER IF EXISTS %I ON %I', link.table_name || '_guard', link.table_name);
        EXECUTE format('CREATE TRIGGER %I BEFORE INSERT OR UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION robotelos_agent_version_link_guard(%L)',
            link.table_name || '_guard', link.table_name, link.parent_column);
        EXECUTE format('DROP TRIGGER IF EXISTS %I ON %I', link.table_name || '_bump_draft_revision', link.table_name);
        EXECUTE format('CREATE TRIGGER %I AFTER INSERT OR UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION robotelos_bump_draft_revision_for_link(%L)',
            link.table_name || '_bump_draft_revision', link.table_name, link.parent_column);
    END LOOP;
END
$$;

-- Releases: the compiled, content-addressed form of one version ---------------------

CREATE TABLE IF NOT EXISTS agent_releases (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    agent_id uuid NOT NULL,
    agent_version_id uuid NOT NULL,
    version integer NOT NULL CHECK (version > 0),
    digest text NOT NULL,
    schema_version integer NOT NULL CHECK (schema_version > 0),
    -- The flat, self-contained document the data plane reads (ADR 0013), as the exact canonical
    -- text the digest covers: jsonb would reorder keys and change the bytes. Secret references only.
    artifact text NOT NULL,
    published_at timestamptz NOT NULL DEFAULT now(),
    published_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT agent_releases_digest_format CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT agent_releases_artifact_is_json CHECK (artifact IS JSON OBJECT),
    CONSTRAINT agent_releases_one_per_version UNIQUE (agent_version_id),
    CONSTRAINT agent_releases_agent_version_unique UNIQUE (agent_id, version),
    CONSTRAINT agent_releases_id_account_key UNIQUE (id, account_id),
    CONSTRAINT agent_releases_id_version_key UNIQUE (id, agent_version_id),
    CONSTRAINT agent_releases_id_agent_account_key UNIQUE (id, agent_id, account_id),
    FOREIGN KEY (agent_version_id, agent_id, account_id)
        REFERENCES agent_versions(id, agent_id, account_id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS idx_agent_releases_digest ON agent_releases (account_id, agent_id, digest);

CREATE OR REPLACE FUNCTION robotelos_agent_releases_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
DECLARE
    is_draft boolean;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        RAISE EXCEPTION 'an agent release is immutable' USING ERRCODE = '55000';
    END IF;
    SELECT is_working_draft INTO is_draft FROM agent_versions WHERE id = NEW.agent_version_id;
    IF is_draft THEN
        RAISE EXCEPTION 'a working draft cannot be released; create a version first' USING ERRCODE = '55000';
    END IF;
    RETURN NEW;
END
$$;
DROP TRIGGER IF EXISTS agent_releases_guard ON agent_releases;
CREATE TRIGGER agent_releases_guard BEFORE INSERT OR UPDATE OR DELETE ON agent_releases
    FOR EACH ROW EXECUTE FUNCTION robotelos_agent_releases_guard();

-- Every published version has its release: a version row cannot be committed alone.
CREATE OR REPLACE FUNCTION robotelos_agent_versions_require_release() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF NOT NEW.is_working_draft AND NOT EXISTS (SELECT 1 FROM agent_releases r WHERE r.agent_version_id = NEW.id) THEN
        RAISE EXCEPTION 'agent version % has no release', NEW.id USING ERRCODE = '55000';
    END IF;
    RETURN NULL;
END
$$;
DROP TRIGGER IF EXISTS agent_versions_requires_release ON agent_versions;
CREATE CONSTRAINT TRIGGER agent_versions_requires_release AFTER INSERT ON agent_versions
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION robotelos_agent_versions_require_release();

-- Active versions: the thin selector the data plane reads ---------------------------

CREATE TABLE IF NOT EXISTS active_agent_versions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    agent_id uuid NOT NULL,
    agent_version_id uuid NOT NULL,
    release_id uuid NOT NULL,
    environment_id uuid NOT NULL,
    environment_name text NOT NULL,
    -- The desired-state counter for this agent in this environment. Every change advances it.
    generation bigint NOT NULL DEFAULT 1,
    state text NOT NULL DEFAULT 'ACTIVE',
    published_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    updated_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT active_agent_versions_unique UNIQUE (account_id, agent_id, environment_id),
    CONSTRAINT active_agent_versions_state_valid CHECK (state IN ('ACTIVE', 'REVOKED')),
    CONSTRAINT active_agent_versions_environment_name_valid CHECK (environment_name IN ('dev', 'stg', 'prod')),
    FOREIGN KEY (agent_version_id, agent_id, account_id)
        REFERENCES agent_versions(id, agent_id, account_id) ON DELETE RESTRICT,
    FOREIGN KEY (release_id, agent_version_id) REFERENCES agent_releases(id, agent_version_id) ON DELETE RESTRICT,
    FOREIGN KEY (environment_id, account_id) REFERENCES environments(id, account_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_active_agent_versions_env ON active_agent_versions (environment_id);

CREATE OR REPLACE FUNCTION robotelos_active_agent_versions_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
DECLARE
    is_draft boolean;
    env_enabled boolean;
BEGIN
    IF TG_OP = 'INSERT' OR NEW.agent_version_id IS DISTINCT FROM OLD.agent_version_id THEN
        SELECT is_working_draft INTO is_draft FROM agent_versions WHERE id = NEW.agent_version_id;
        IF is_draft THEN
            RAISE EXCEPTION 'a working draft can never be active' USING ERRCODE = '55000';
        END IF;
    END IF;
    IF NEW.state = 'ACTIVE' AND (TG_OP = 'INSERT' OR OLD.state IS DISTINCT FROM 'ACTIVE'
                                 OR NEW.environment_id IS DISTINCT FROM OLD.environment_id) THEN
        SELECT enabled INTO env_enabled FROM environments WHERE id = NEW.environment_id;
        IF env_enabled IS NOT NULL AND NOT env_enabled THEN
            RAISE EXCEPTION 'environment is disabled; enable it first' USING ERRCODE = '55000';
        END IF;
    END IF;
    IF TG_OP = 'UPDATE' THEN
        IF NEW.agent_version_id IS DISTINCT FROM OLD.agent_version_id
           OR NEW.release_id IS DISTINCT FROM OLD.release_id
           OR NEW.state IS DISTINCT FROM OLD.state THEN
            NEW.generation := OLD.generation + 1;
            NEW.updated_at := now();
        ELSE
            NEW.generation := OLD.generation;
        END IF;
    END IF;
    RETURN NEW;
END
$$;
DROP TRIGGER IF EXISTS active_agent_versions_guard ON active_agent_versions;
CREATE TRIGGER active_agent_versions_guard BEFORE INSERT OR UPDATE ON active_agent_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_active_agent_versions_guard();

DROP TRIGGER IF EXISTS environments_guard ON environments;
CREATE TRIGGER environments_guard BEFORE UPDATE ON environments
    FOR EACH ROW EXECUTE FUNCTION robotelos_environments_guard();

-- Deployments are history; promotions are the controlled path ---------------------------

CREATE TABLE IF NOT EXISTS deployments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    agent_id uuid NOT NULL,
    agent_version_id uuid NOT NULL,
    release_id uuid NOT NULL,
    environment_id uuid NOT NULL,
    environment_name text NOT NULL,
    kind text NOT NULL DEFAULT 'deploy',
    -- The active_agent_versions.generation this deployment produced.
    generation bigint NOT NULL,
    previous_agent_version_id uuid,
    promotion_id uuid,
    status text NOT NULL DEFAULT 'pending',
    error_message text,
    initiated_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    started_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT deployments_kind_valid CHECK (kind IN ('deploy', 'promotion', 'rollback', 'revoke')),
    CONSTRAINT deployments_status_valid CHECK (status IN ('pending', 'applying', 'completed', 'failed', 'rolled_back', 'cancelled')),
    FOREIGN KEY (agent_version_id, agent_id, account_id)
        REFERENCES agent_versions(id, agent_id, account_id) ON DELETE RESTRICT,
    FOREIGN KEY (release_id, agent_version_id) REFERENCES agent_releases(id, agent_version_id) ON DELETE RESTRICT,
    FOREIGN KEY (environment_id, account_id) REFERENCES environments(id, account_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_deployments_agent_env ON deployments (account_id, agent_id, environment_id, started_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS deployments_generation_unique
    ON deployments (account_id, agent_id, environment_id, generation);

CREATE TABLE IF NOT EXISTS promotion_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    agent_id uuid NOT NULL,
    release_id uuid NOT NULL,
    source_environment_id uuid NOT NULL,
    target_environment_id uuid NOT NULL,
    -- The target's active generation the requester saw (0 = nothing active). A stale value is refused.
    expected_target_generation bigint NOT NULL CHECK (expected_target_generation >= 0),
    state text NOT NULL DEFAULT 'requested',
    requires_approval boolean NOT NULL DEFAULT false,
    requested_by uuid NOT NULL REFERENCES robotelos_users(user_id) ON DELETE RESTRICT,
    failure_reason text,
    deployment_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT promotion_requests_state_valid CHECK (state IN
        ('requested', 'validating', 'awaiting_approval', 'approved', 'applying', 'succeeded', 'failed', 'rejected', 'cancelled')),
    CONSTRAINT promotion_requests_distinct_environments CHECK (source_environment_id <> target_environment_id),
    CONSTRAINT promotion_requests_id_account_key UNIQUE (id, account_id),
    FOREIGN KEY (release_id, agent_id, account_id) REFERENCES agent_releases(id, agent_id, account_id) ON DELETE RESTRICT,
    FOREIGN KEY (source_environment_id, account_id) REFERENCES environments(id, account_id) ON DELETE CASCADE,
    FOREIGN KEY (target_environment_id, account_id) REFERENCES environments(id, account_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_promotion_requests_agent ON promotion_requests (account_id, agent_id, created_at DESC);

CREATE TABLE IF NOT EXISTS promotion_approvals (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    promotion_id uuid NOT NULL,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    approver_id uuid NOT NULL REFERENCES robotelos_users(user_id) ON DELETE RESTRICT,
    decision text NOT NULL,
    -- The exact digest the approver saw. An approval for another digest is worthless.
    release_digest text NOT NULL,
    comment text,
    decided_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT promotion_approvals_decision_valid CHECK (decision IN ('approved', 'rejected')),
    CONSTRAINT promotion_approvals_one_per_approver UNIQUE (promotion_id, approver_id),
    CONSTRAINT promotion_approvals_digest_format CHECK (release_digest ~ '^sha256:[0-9a-f]{64}$'),
    FOREIGN KEY (promotion_id, account_id) REFERENCES promotion_requests(id, account_id) ON DELETE CASCADE
);

CREATE OR REPLACE FUNCTION robotelos_promotion_approvals_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM promotion_requests p WHERE p.id = NEW.promotion_id AND p.requested_by = NEW.approver_id) THEN
        RAISE EXCEPTION 'the requester cannot decide their own promotion' USING ERRCODE = '55000';
    END IF;
    RETURN NEW;
END
$$;
DROP TRIGGER IF EXISTS promotion_approvals_guard ON promotion_approvals;
CREATE TRIGGER promotion_approvals_guard BEFORE INSERT ON promotion_approvals
    FOR EACH ROW EXECUTE FUNCTION robotelos_promotion_approvals_guard();

-- Gate evidence (the first adapter is a deterministic fake) for a release in an environment.
CREATE TABLE IF NOT EXISTS evaluation_results (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    release_id uuid NOT NULL,
    environment_id uuid,
    name text NOT NULL,
    passed boolean NOT NULL,
    release_digest text NOT NULL,
    evidence jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    FOREIGN KEY (release_id, account_id) REFERENCES agent_releases(id, account_id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS idx_evaluation_results_release ON evaluation_results (account_id, release_id);

-- Fleets, grants, registrations, runtime pools ------------------------------------------

CREATE TABLE IF NOT EXISTS fleets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL UNIQUE,
    fleet_class text NOT NULL,
    status text NOT NULL DEFAULT 'active',
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT fleets_class_valid CHECK (fleet_class IN ('nonprod', 'prod')),
    CONSTRAINT fleets_status_valid CHECK (status IN ('active', 'disabled'))
);
CREATE TABLE IF NOT EXISTS fleet_registrations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    fleet_id uuid NOT NULL REFERENCES fleets(id) ON DELETE CASCADE,
    -- Only the SHA-256 of the enrollment credential is stored; the credential is shown once.
    credential_hash text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    revoked_at timestamptz
);
CREATE TABLE IF NOT EXISTS fleet_account_grants (
    fleet_id uuid NOT NULL REFERENCES fleets(id) ON DELETE CASCADE,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    granted_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (fleet_id, account_id)
);
-- The per-fleet desired-state revision: advanced by the reconciler when anything a fleet
-- must know about changes. A fleet compares revisions; a snapshot also carries a content digest.
CREATE TABLE IF NOT EXISTS fleet_revisions (
    fleet_id uuid PRIMARY KEY REFERENCES fleets(id) ON DELETE CASCADE,
    revision bigint NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS agent_deployment_status (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    agent_id uuid NOT NULL,
    environment_id uuid NOT NULL,
    fleet_id uuid NOT NULL REFERENCES fleets(id) ON DELETE CASCADE,
    observed_generation bigint NOT NULL,
    observed_release_digest text,
    phase text NOT NULL,
    message text NOT NULL DEFAULT '',
    conditions jsonb NOT NULL DEFAULT '[]'::jsonb,
    reported_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, agent_id, environment_id, fleet_id),
    CONSTRAINT agent_deployment_status_phase_valid CHECK (phase IN ('Distributed', 'Applied', 'Ready', 'Degraded', 'Blocked'))
);

CREATE TABLE IF NOT EXISTS runtime_pool_intents (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    fleet_id uuid NOT NULL REFERENCES fleets(id) ON DELETE RESTRICT,
    name text NOT NULL,
    profile jsonb NOT NULL,
    replicas_min integer NOT NULL DEFAULT 1 CHECK (replicas_min >= 0),
    replicas_max integer NOT NULL DEFAULT 1,
    placement jsonb NOT NULL DEFAULT '{}'::jsonb,
    generation bigint NOT NULL DEFAULT 1,
    digest text NOT NULL,
    state text NOT NULL DEFAULT 'ACTIVE',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT runtime_pool_intents_replicas CHECK (replicas_max >= replicas_min),
    CONSTRAINT runtime_pool_intents_state_valid CHECK (state IN ('ACTIVE', 'DELETING')),
    CONSTRAINT runtime_pool_intents_unique UNIQUE (fleet_id, name)
);
CREATE TABLE IF NOT EXISTS runtime_pool_status (
    pool_id uuid PRIMARY KEY REFERENCES runtime_pool_intents(id) ON DELETE CASCADE,
    fleet_id uuid NOT NULL REFERENCES fleets(id) ON DELETE CASCADE,
    observed_generation bigint NOT NULL,
    source_digest text NOT NULL DEFAULT '',
    ready_replicas integer NOT NULL DEFAULT 0,
    conditions jsonb NOT NULL DEFAULT '[]'::jsonb,
    reported_at timestamptz NOT NULL DEFAULT now()
);

-- Outbox and audit -----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS outbox_events (
    id bigserial PRIMARY KEY,
    account_id uuid REFERENCES accounts(id) ON DELETE CASCADE,
    event_type text NOT NULL,
    payload jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    processed_at timestamptz,
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_error text
);
CREATE INDEX IF NOT EXISTS idx_outbox_events_pending ON outbox_events (next_attempt_at, id) WHERE processed_at IS NULL;

CREATE TABLE IF NOT EXISTS audit_events (
    id bigserial PRIMARY KEY,
    account_id uuid REFERENCES accounts(id) ON DELETE CASCADE,
    actor_user_id uuid,
    action text NOT NULL,
    resource_type text NOT NULL,
    resource_id text NOT NULL,
    detail jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_audit_events_account ON audit_events (account_id, id DESC);

-- Row level security ------------------------------------------------------------------------

DO $$
DECLARE
    t text;
BEGIN
    -- Account-scoped tables: the application sees and writes only its own account.
    FOREACH t IN ARRAY ARRAY[
        'environments', 'prompts', 'prompt_versions',
        'skills', 'skill_versions', 'mcp_tools', 'mcp_tool_versions',
        'agents', 'agent_versions', 'agent_version_prompts', 'agent_version_skills',
        'agent_version_tools', 'agent_version_agents', 'agent_releases',
        'active_agent_versions', 'deployments', 'promotion_requests', 'promotion_approvals',
        'evaluation_results', 'fleet_account_grants', 'agent_deployment_status',
        'outbox_events', 'audit_events']
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY[
        'prompts', 'prompt_versions',
        'skills', 'skill_versions', 'mcp_tools', 'mcp_tool_versions',
        'agents', 'agent_versions', 'agent_version_prompts', 'agent_version_skills',
        'agent_version_tools', 'agent_version_agents', 'agent_releases',
        'active_agent_versions', 'deployments', 'promotion_requests', 'promotion_approvals',
        'evaluation_results', 'agent_deployment_status', 'outbox_events', 'audit_events', 'environments']
    LOOP
        EXECUTE format('DROP POLICY IF EXISTS account_isolation ON %I', t);
        EXECUTE format('CREATE POLICY account_isolation ON %I FOR ALL TO robotelos_app USING (account_id = (SELECT robotelos_account_id())) WITH CHECK (account_id = (SELECT robotelos_account_id()))', t);
    END LOOP;
    -- The control worker role works across accounts; its grants limit what it may do.
    FOREACH t IN ARRAY ARRAY[
        'environments', 'prompts', 'prompt_versions',
        'skills', 'skill_versions', 'mcp_tools', 'mcp_tool_versions',
        'agents', 'agent_versions', 'agent_version_prompts', 'agent_version_skills',
        'agent_version_tools', 'agent_version_agents', 'agent_releases',
        'active_agent_versions', 'deployments', 'promotion_requests', 'promotion_approvals',
        'evaluation_results', 'fleet_account_grants', 'agent_deployment_status',
        'outbox_events', 'audit_events', 'fleets', 'fleet_registrations', 'fleet_revisions',
        'runtime_pool_intents', 'runtime_pool_status']
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('DROP POLICY IF EXISTS control_all ON %I', t);
        EXECUTE format('CREATE POLICY control_all ON %I FOR ALL TO robotelos_control USING (true) WITH CHECK (true)', t);
    END LOOP;
END
$$;

-- Environments are seeded by trigger, which the application role cannot do directly.
DROP POLICY IF EXISTS environments_seed ON environments;
CREATE POLICY environments_seed ON environments FOR INSERT
    WITH CHECK (current_setting('robotelos.seed_environments', true) = 'on');

-- A fleet sees the accounts it was granted, and nothing else. It can read desired state and
-- write only observed state.
DROP POLICY IF EXISTS fleet_self ON fleet_account_grants;
CREATE POLICY fleet_self ON fleet_account_grants FOR SELECT TO robotelos_fleet
    USING (fleet_id = (SELECT robotelos_fleet_id()));
DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['active_agent_versions', 'agent_releases', 'environments']
    LOOP
        EXECUTE format('DROP POLICY IF EXISTS fleet_granted ON %I', t);
        EXECUTE format($f$CREATE POLICY fleet_granted ON %I FOR SELECT TO robotelos_fleet USING (EXISTS (
            SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = (SELECT robotelos_fleet_id()) AND g.account_id = %I.account_id))$f$, t, t);
    END LOOP;
END
$$;
DROP POLICY IF EXISTS fleet_status ON agent_deployment_status;
CREATE POLICY fleet_status ON agent_deployment_status FOR ALL TO robotelos_fleet
    USING (fleet_id = (SELECT robotelos_fleet_id()) AND EXISTS (
        SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = (SELECT robotelos_fleet_id()) AND g.account_id = agent_deployment_status.account_id))
    WITH CHECK (fleet_id = (SELECT robotelos_fleet_id()) AND EXISTS (
        SELECT 1 FROM fleet_account_grants g WHERE g.fleet_id = (SELECT robotelos_fleet_id()) AND g.account_id = agent_deployment_status.account_id));
DROP POLICY IF EXISTS fleet_self ON fleets;
CREATE POLICY fleet_self ON fleets FOR SELECT TO robotelos_fleet USING (id = (SELECT robotelos_fleet_id()));
DROP POLICY IF EXISTS fleet_self ON fleet_revisions;
CREATE POLICY fleet_self ON fleet_revisions FOR SELECT TO robotelos_fleet USING (fleet_id = (SELECT robotelos_fleet_id()));
DROP POLICY IF EXISTS fleet_self ON runtime_pool_intents;
CREATE POLICY fleet_self ON runtime_pool_intents FOR SELECT TO robotelos_fleet USING (fleet_id = (SELECT robotelos_fleet_id()));
DROP POLICY IF EXISTS fleet_self ON runtime_pool_status;
CREATE POLICY fleet_self ON runtime_pool_status FOR ALL TO robotelos_fleet
    USING (fleet_id = (SELECT robotelos_fleet_id())) WITH CHECK (fleet_id = (SELECT robotelos_fleet_id()));

-- What each role may do -------------------------------------------------------------------------

GRANT SELECT ON environments TO robotelos_app;
-- Staging is the account's to switch on or off; names and types are the platform's.
GRANT UPDATE (enabled, updated_at, version) ON environments TO robotelos_app;
GRANT SELECT, INSERT, UPDATE ON prompts, skills, mcp_tools, agents TO robotelos_app;
GRANT SELECT, INSERT ON prompt_versions, skill_versions, mcp_tool_versions TO robotelos_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON agent_versions, agent_version_prompts, agent_version_skills,
    agent_version_tools, agent_version_agents TO robotelos_app;
GRANT SELECT, INSERT ON agent_releases, deployments, promotion_approvals, evaluation_results, audit_events TO robotelos_app;
GRANT SELECT, INSERT, UPDATE ON active_agent_versions, promotion_requests TO robotelos_app;
GRANT SELECT ON agent_deployment_status TO robotelos_app;
GRANT INSERT ON outbox_events TO robotelos_app;
GRANT USAGE ON SEQUENCE outbox_events_id_seq, audit_events_id_seq TO robotelos_app, robotelos_control;

GRANT SELECT ON environments, prompts, prompt_versions, skills, skill_versions,
    mcp_tools, mcp_tool_versions, agents, agent_versions, agent_version_prompts, agent_version_skills,
    agent_version_tools, agent_version_agents, agent_releases, active_agent_versions, deployments,
    promotion_requests, promotion_approvals, evaluation_results, agent_deployment_status, audit_events,
    fleets, fleet_registrations, fleet_account_grants, fleet_revisions, runtime_pool_intents, runtime_pool_status
    TO robotelos_control;
GRANT SELECT, UPDATE ON outbox_events TO robotelos_control;
GRANT SELECT, INSERT ON outbox_events TO robotelos_control;
GRANT UPDATE ON promotion_requests, deployments TO robotelos_control;
GRANT INSERT ON audit_events TO robotelos_control;
GRANT INSERT, UPDATE ON fleets, fleet_registrations, fleet_revisions, runtime_pool_intents TO robotelos_control;
GRANT INSERT, DELETE ON fleet_account_grants TO robotelos_control;
GRANT UPDATE ON active_agent_versions TO robotelos_control;

GRANT SELECT ON active_agent_versions, agent_releases, environments, fleet_account_grants, fleets, fleet_revisions,
    runtime_pool_intents TO robotelos_fleet;
GRANT SELECT, INSERT, UPDATE ON agent_deployment_status, runtime_pool_status TO robotelos_fleet;

-- Existing accounts get the fixed catalog too.
SELECT robotelos_create_default_environments(id) FROM accounts;
