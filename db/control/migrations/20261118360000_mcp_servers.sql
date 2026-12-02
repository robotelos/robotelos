-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- MCP servers and their tools for the web UI, the CLI and the MCP server (docs/architecture/web-slices-on-control-plane.md,
-- step 5).
--
-- The tables of the control chain stay the truth; what the UI's data model needs on top is added to them:
--
--   mcp_servers              new: name, title, description, archived_at, and the current version
--   mcp_server_versions      new: the CONTRACT of a server (transport, kind of authentication, forwarding); no address
--                            and no credential. A version also fixes the catalog of tools the server offered
--   mcp_server_version_tools the catalog of a server version: which tool version each tool had in it, so a tool of a
--                            server version is addressed by (server version, tool name)
--   mcp_server_bindings      new: how a server is reached in one environment (a binding per server and environment)
--   mcp_server_binding_versions  new: the address and the reference of the credential of a binding; every change is a
--                            new, immutable version, and a deployment pins one
--   mcp_tools                server_id, current_version_id, removed_at: a tool belongs to a server
--   mcp_tool_versions        the typed definition (title, description, schemas, annotations, approval, hash); the
--                            `definition` document stays what the compiler reads
--   mcp_server_health_checks one row per check
--   mcp_tool_call_attempts   a test call, stored before it runs and finished once
--   skill_version_tools      the tools a skill version may use; RESTRICT keeps a used tool from being deleted
--
-- A credential is a reference, never a value (ADR 0005 and 0016, decisions 11 to 13): the binding version holds the
-- logical name `secret_ref` (secret://mcp-bindings/<binding id>, the same for every version of the binding), the value
-- lives in the secret store behind the credential intake. There is no table of sealed secrets and no column for a value.
--
-- Why a binding: the address and the credential of a server differ per environment, and a change of them must roll out
-- like a change of an agent (dev, then stg, then prod) and not reach every environment at once. The server version holds
-- what the server is; the binding version holds where it is reached in one environment; a deployment pins both.
--
-- Permissions live in the database, as for models, prompts and skills: the catch-all policy `account_isolation` of the
-- tool tables is replaced, because permissive policies are OR-ed and a second policy next to it would restrict nothing.
-- Reading servers and tools is open to the account's members (an agent author reads tool versions); inserting, updating
-- and deleting need `mcp.manage`. The arguments and results of test calls are for the roles that manage.

-- Who may read and manage MCP servers -------------------------------------------------------------------------------

INSERT INTO role_permissions (role, permission) VALUES
    ('owner', 'mcp.manage'), ('maintainer', 'mcp.manage'), ('developer', 'mcp.manage'),
    ('owner', 'mcp.read'), ('maintainer', 'mcp.read'), ('developer', 'mcp.read'),
    ('reporter', 'mcp.read'), ('operator', 'mcp.read')
ON CONFLICT (role, permission) DO NOTHING;

-- Servers -------------------------------------------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS mcp_servers (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    name text NOT NULL,
    title text,
    description text,
    -- The number of the current version: the one number a client names as expected_version. Only a change of what a
    -- version holds (the contract or the catalog of tools) is a new version, so it moves with those changes and not
    -- with a rename.
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    current_version_id uuid,
    archived_at timestamptz,
    last_synced_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    updated_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT mcp_servers_name_unique UNIQUE (account_id, name),
    CONSTRAINT mcp_servers_id_account_key UNIQUE (id, account_id),
    CONSTRAINT mcp_servers_name_length CHECK (char_length(name) BETWEEN 1 AND 64),
    CONSTRAINT mcp_servers_name_format CHECK (name ~ '^[A-Za-z0-9]([A-Za-z0-9_.-]*[A-Za-z0-9])?$')
);

CREATE TABLE IF NOT EXISTS mcp_server_versions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    server_id uuid NOT NULL,
    version integer NOT NULL CHECK (version > 0),
    transport_type text NOT NULL DEFAULT 'sse',
    auth_type text NOT NULL DEFAULT 'none',
    -- The part of the authentication that is not secret: the header of an api key, the user name of basic auth.
    auth_config jsonb NOT NULL DEFAULT '{}'::jsonb,
    forward_user_token boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT mcp_server_versions_unique UNIQUE (server_id, version),
    CONSTRAINT mcp_server_versions_id_account_key UNIQUE (id, account_id),
    CONSTRAINT mcp_server_versions_server_fk FOREIGN KEY (server_id, account_id)
        REFERENCES mcp_servers (id, account_id) ON DELETE RESTRICT,
    CONSTRAINT mcp_server_versions_transport_valid CHECK (transport_type IN ('streamable_http', 'sse')),
    CONSTRAINT mcp_server_versions_auth_type_valid CHECK (auth_type IN ('none', 'api_key', 'basic_auth')),
    CONSTRAINT mcp_server_versions_auth_config_object CHECK (jsonb_typeof(auth_config) = 'object')
);
CREATE INDEX IF NOT EXISTS ix_mcp_server_versions_account_id ON mcp_server_versions (account_id);

DO $$
BEGIN
    -- Composite, like every key of the dependency tables, so a server cannot point at another account's version.
    -- Deleting a version (only while its server is deleted) clears the pointer and keeps the account.
    ALTER TABLE mcp_servers ADD CONSTRAINT mcp_servers_current_version_fk
        FOREIGN KEY (current_version_id, account_id) REFERENCES mcp_server_versions (id, account_id)
        ON DELETE SET NULL (current_version_id);
EXCEPTION WHEN duplicate_object THEN NULL;
END
$$;

-- A new version becomes the current one, and the server's `version` is the number of that version. The database keeps
-- both, so every writer (the service, a fixture) agrees.
CREATE OR REPLACE FUNCTION robotelos_mcp_server_version_inserted() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE mcp_servers
       SET current_version_id = NEW.id, version = NEW.version
     WHERE id = NEW.server_id AND account_id = NEW.account_id
       AND (current_version_id IS NULL OR version < NEW.version);
    RETURN NULL;
END
$$;
DROP TRIGGER IF EXISTS mcp_server_versions_current ON mcp_server_versions;
CREATE TRIGGER mcp_server_versions_current AFTER INSERT ON mcp_server_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_mcp_server_version_inserted();

-- A version is immutable, with one exception: deleting a server deletes its versions. The service names the server in
-- `robotelos.deleting_mcp_server` for the transaction.
CREATE OR REPLACE FUNCTION robotelos_mcp_server_version_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'DELETE' AND OLD.server_id::text = current_setting('robotelos.deleting_mcp_server', true) THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION '% rows are immutable', TG_TABLE_NAME USING ERRCODE = '55000';
END
$$;
DROP TRIGGER IF EXISTS mcp_server_versions_immutable ON mcp_server_versions;
CREATE TRIGGER mcp_server_versions_immutable BEFORE UPDATE OR DELETE ON mcp_server_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_mcp_server_version_guard();

-- Bindings ------------------------------------------------------------------------------------------------------------

-- How a server is reached in one environment, or, with no environment, by default in every environment that has no binding of
-- its own. The row holds the lock number and the pointer to the current version; the address and the credential reference are
-- in the versions. A default binding has ONE credential, shared by all the environments it applies to.
CREATE TABLE IF NOT EXISTS mcp_server_bindings (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    server_id uuid NOT NULL,
    -- NULL is the default binding of the server: it applies to every environment that has no binding of its own.
    environment_id uuid,
    -- The number of the current version: the number a change names as expected_version.
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    current_version_id uuid,
    -- What the last health checks of this binding say.
    status text NOT NULL DEFAULT 'unknown',
    health_percentage integer,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    updated_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT mcp_server_bindings_unique UNIQUE (server_id, environment_id),
    CONSTRAINT mcp_server_bindings_id_account_key UNIQUE (id, account_id),
    CONSTRAINT mcp_server_bindings_server_fk FOREIGN KEY (server_id, account_id)
        REFERENCES mcp_servers (id, account_id) ON DELETE RESTRICT,
    CONSTRAINT mcp_server_bindings_environment_fk FOREIGN KEY (environment_id, account_id)
        REFERENCES environments (id, account_id) ON DELETE RESTRICT,
    CONSTRAINT mcp_server_bindings_status_valid CHECK (status IN ('unknown', 'healthy', 'degraded', 'unhealthy')),
    CONSTRAINT mcp_server_bindings_health_percentage_range CHECK (health_percentage IS NULL OR health_percentage BETWEEN 0 AND 100)
);
CREATE INDEX IF NOT EXISTS ix_mcp_server_bindings_account_id ON mcp_server_bindings (account_id);
-- UNIQUE (server_id, environment_id) does not hold for NULLs, so the default binding has an index of its own: one per server.
CREATE UNIQUE INDEX IF NOT EXISTS mcp_server_bindings_one_default ON mcp_server_bindings (server_id) WHERE environment_id IS NULL;

-- Which binding applies to an environment: the binding of that environment, otherwise the default binding of the server,
-- otherwise none. The one rule: the service uses it for calls, health checks and test calls, and a deployment will use it
-- to pin a binding version. It runs with the rights of the caller, so row level security applies.
CREATE OR REPLACE FUNCTION robotelos_mcp_resolve_binding(p_server_id uuid, p_account_id uuid, p_environment text) RETURNS uuid
    LANGUAGE sql STABLE
AS $$
    SELECT b.id
      FROM mcp_server_bindings b
      LEFT JOIN environments e ON e.id = b.environment_id AND e.account_id = b.account_id
     WHERE b.server_id = p_server_id AND b.account_id = p_account_id
       AND (b.environment_id IS NULL OR e.environment_name = p_environment)
     ORDER BY (b.environment_id IS NULL)
     LIMIT 1
$$;

CREATE TABLE IF NOT EXISTS mcp_server_binding_versions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    binding_id uuid NOT NULL,
    version integer NOT NULL CHECK (version > 0),
    url text NOT NULL,
    -- The logical name of the credential in the secret store (secret://mcp-bindings/<binding id>), the same for every
    -- version of the binding, so a rotation changes the value behind it and no version. A server that does not
    -- authenticate ignores it.
    secret_ref text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT mcp_server_binding_versions_unique UNIQUE (binding_id, version),
    CONSTRAINT mcp_server_binding_versions_id_account_key UNIQUE (id, account_id),
    CONSTRAINT mcp_server_binding_versions_binding_fk FOREIGN KEY (binding_id, account_id)
        REFERENCES mcp_server_bindings (id, account_id) ON DELETE RESTRICT,
    CONSTRAINT mcp_server_binding_versions_url_length CHECK (char_length(url) BETWEEN 1 AND 2048),
    -- A reference is a logical name. A value (a key, a password) is refused here, whatever the caller meant it to be.
    CONSTRAINT mcp_server_binding_versions_secret_ref_is_a_reference
        CHECK (secret_ref ~ '^secret://[a-z0-9][a-z0-9._/-]{0,200}$')
);
CREATE INDEX IF NOT EXISTS ix_mcp_server_binding_versions_account_id ON mcp_server_binding_versions (account_id);

DO $$
BEGIN
    ALTER TABLE mcp_server_bindings ADD CONSTRAINT mcp_server_bindings_current_version_fk
        FOREIGN KEY (current_version_id, account_id) REFERENCES mcp_server_binding_versions (id, account_id)
        ON DELETE SET NULL (current_version_id);
EXCEPTION WHEN duplicate_object THEN NULL;
END
$$;

CREATE OR REPLACE FUNCTION robotelos_mcp_binding_version_inserted() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE mcp_server_bindings
       SET current_version_id = NEW.id, version = NEW.version, updated_at = now()
     WHERE id = NEW.binding_id AND account_id = NEW.account_id
       AND (current_version_id IS NULL OR version < NEW.version);
    RETURN NULL;
END
$$;
DROP TRIGGER IF EXISTS mcp_server_binding_versions_current ON mcp_server_binding_versions;
CREATE TRIGGER mcp_server_binding_versions_current AFTER INSERT ON mcp_server_binding_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_mcp_binding_version_inserted();

-- A binding version is immutable, with two exceptions: deleting its binding deletes its versions, and so does deleting
-- its server. The service names the binding in `robotelos.deleting_mcp_binding`, or the server in
-- `robotelos.deleting_mcp_server`, for the transaction. What a deployment pins fails on its own RESTRICT key.
CREATE OR REPLACE FUNCTION robotelos_mcp_binding_version_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'DELETE' AND (
        OLD.binding_id::text = current_setting('robotelos.deleting_mcp_binding', true)
        OR EXISTS (SELECT 1 FROM mcp_server_bindings b
                    WHERE b.id = OLD.binding_id AND b.account_id = OLD.account_id
                      AND b.server_id::text = current_setting('robotelos.deleting_mcp_server', true))) THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION '% rows are immutable', TG_TABLE_NAME USING ERRCODE = '55000';
END
$$;
DROP TRIGGER IF EXISTS mcp_server_binding_versions_immutable ON mcp_server_binding_versions;
CREATE TRIGGER mcp_server_binding_versions_immutable BEFORE UPDATE OR DELETE ON mcp_server_binding_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_mcp_binding_version_guard();

-- Tools ---------------------------------------------------------------------------------------------------------------

ALTER TABLE mcp_tools
    ADD COLUMN IF NOT EXISTS server_id uuid,
    ADD COLUMN IF NOT EXISTS current_version_id uuid,
    ADD COLUMN IF NOT EXISTS removed_at timestamptz;

ALTER TABLE mcp_tool_versions
    ADD COLUMN IF NOT EXISTS title text,
    ADD COLUMN IF NOT EXISTS description text,
    ADD COLUMN IF NOT EXISTS input_schema jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS output_schema jsonb,
    ADD COLUMN IF NOT EXISTS annotations jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS needs_approval boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS needs_auth boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS definition_hash text;

-- Rules the service also applies; the database repeats them as constraints. They are added NOT VALID so that a row
-- written before this migration does not stop it; every new or changed row is checked.
DO $$
DECLARE
    c record;
BEGIN
    FOR c IN SELECT * FROM (VALUES
        ('mcp_tools', 'mcp_tools_server_present', 'CHECK (server_id IS NOT NULL)'),
        ('mcp_tools', 'mcp_tools_name_length', 'CHECK (char_length(name) BETWEEN 1 AND 128)'),
        ('mcp_tool_versions', 'mcp_tool_versions_definition_hash_present', 'CHECK (definition_hash IS NOT NULL AND length(definition_hash) > 0)'),
        ('mcp_tool_versions', 'mcp_tool_versions_input_schema_object', 'CHECK (jsonb_typeof(input_schema) = ''object'')'),
        ('mcp_tool_versions', 'mcp_tool_versions_annotations_object', 'CHECK (jsonb_typeof(annotations) = ''object'')')
    ) AS v(tbl, name, definition) LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = c.name AND conrelid = to_regclass(c.tbl)) THEN
            EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I %s NOT VALID', c.tbl, c.name, c.definition);
        END IF;
    END LOOP;
END
$$;

-- Tools stored before this migration have versions and no pointer.
UPDATE mcp_tools t
   SET current_version_id = v.id, version = v.version
  FROM (SELECT DISTINCT ON (mcp_tool_id) id, mcp_tool_id, version FROM mcp_tool_versions ORDER BY mcp_tool_id, version DESC) v
 WHERE v.mcp_tool_id = t.id AND t.current_version_id IS NULL;

-- A tool belongs to a server, and its name is unique there. The older key (account, server_name, name) could not tell
-- two servers of the same name apart once a server can be renamed; it stays only for tools that have no server.
ALTER TABLE mcp_tools DROP CONSTRAINT IF EXISTS mcp_tools_account_name_unique;
CREATE UNIQUE INDEX IF NOT EXISTS mcp_tools_without_server_name_idx ON mcp_tools (account_id, server_name, name) WHERE server_id IS NULL;

DO $$
BEGIN
    ALTER TABLE mcp_tools ADD CONSTRAINT mcp_tools_server_fk
        FOREIGN KEY (server_id, account_id) REFERENCES mcp_servers (id, account_id) ON DELETE RESTRICT;
EXCEPTION WHEN duplicate_object THEN NULL;
END
$$;
DO $$
BEGIN
    ALTER TABLE mcp_tools ADD CONSTRAINT mcp_tools_server_name_key UNIQUE (server_id, name);
EXCEPTION WHEN duplicate_object OR duplicate_table THEN NULL;
END
$$;
DO $$
BEGIN
    ALTER TABLE mcp_tools ADD CONSTRAINT mcp_tools_current_version_fk
        FOREIGN KEY (current_version_id, account_id) REFERENCES mcp_tool_versions (id, account_id)
        ON DELETE SET NULL (current_version_id);
EXCEPTION WHEN duplicate_object THEN NULL;
END
$$;
CREATE INDEX IF NOT EXISTS ix_mcp_tools_server ON mcp_tools (server_id);

-- The name of the server is also kept in the tool's `server_name`, which the older code reads: set when a tool is
-- stored, and carried along when the server is renamed.
CREATE OR REPLACE FUNCTION robotelos_mcp_tool_server_name() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.server_id IS NOT NULL THEN
        -- A server of another account is not found, and the foreign key then refuses the row.
        SELECT s.name INTO NEW.server_name FROM mcp_servers s WHERE s.id = NEW.server_id AND s.account_id = NEW.account_id;
        IF NOT FOUND THEN
            NEW.server_name := COALESCE(NEW.server_name, '');
        END IF;
    END IF;
    RETURN NEW;
END
$$;
DROP TRIGGER IF EXISTS mcp_tools_server_name ON mcp_tools;
CREATE TRIGGER mcp_tools_server_name BEFORE INSERT ON mcp_tools
    FOR EACH ROW EXECUTE FUNCTION robotelos_mcp_tool_server_name();

CREATE OR REPLACE FUNCTION robotelos_mcp_server_renamed() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE mcp_tools SET server_name = NEW.name WHERE server_id = NEW.id AND account_id = NEW.account_id;
    RETURN NULL;
END
$$;
DROP TRIGGER IF EXISTS mcp_servers_renamed ON mcp_servers;
CREATE TRIGGER mcp_servers_renamed AFTER UPDATE OF name ON mcp_servers
    FOR EACH ROW WHEN (OLD.name IS DISTINCT FROM NEW.name) EXECUTE FUNCTION robotelos_mcp_server_renamed();

-- A new tool version becomes the current one, and the tool's `version` is its number.
CREATE OR REPLACE FUNCTION robotelos_mcp_tool_version_inserted() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE mcp_tools
       SET current_version_id = NEW.id, version = NEW.version, updated_at = now()
     WHERE id = NEW.mcp_tool_id AND account_id = NEW.account_id
       AND (current_version_id IS NULL OR version < NEW.version);
    RETURN NULL;
END
$$;
DROP TRIGGER IF EXISTS mcp_tool_versions_current ON mcp_tool_versions;
CREATE TRIGGER mcp_tool_versions_current AFTER INSERT ON mcp_tool_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_mcp_tool_version_inserted();

-- A tool version is immutable, with one exception: deleting a server deletes the versions of its tools. What an agent
-- version pins fails on its RESTRICT key, whatever the setting says.
CREATE OR REPLACE FUNCTION robotelos_mcp_tool_version_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'DELETE' AND EXISTS (
        SELECT 1 FROM mcp_tools t
         WHERE t.id = OLD.mcp_tool_id AND t.account_id = OLD.account_id
           AND t.server_id::text = current_setting('robotelos.deleting_mcp_server', true)) THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION '% rows are immutable', TG_TABLE_NAME USING ERRCODE = '55000';
END
$$;
DROP TRIGGER IF EXISTS mcp_tool_versions_immutable ON mcp_tool_versions;
CREATE TRIGGER mcp_tool_versions_immutable BEFORE UPDATE OR DELETE ON mcp_tool_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_mcp_tool_version_guard();

-- The catalog of a server version ---------------------------------------------------------------------------------------

-- Which tool, in which version, a server version offered. A tool of a server version is addressed by (server version,
-- tool name) through the tool's name; what an agent version selects is a list of such names. Deleting a server version
-- (only with its server) deletes its rows. A tool version that a catalog holds is not deleted on its own.
CREATE TABLE IF NOT EXISTS mcp_server_version_tools (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    server_version_id uuid NOT NULL,
    tool_id uuid NOT NULL,
    tool_version_id uuid NOT NULL,
    PRIMARY KEY (server_version_id, tool_id),
    FOREIGN KEY (server_version_id, account_id) REFERENCES mcp_server_versions (id, account_id) ON DELETE CASCADE,
    FOREIGN KEY (tool_id, account_id) REFERENCES mcp_tools (id, account_id) ON DELETE RESTRICT,
    FOREIGN KEY (tool_version_id, account_id) REFERENCES mcp_tool_versions (id, account_id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS ix_mcp_server_version_tools_tool ON mcp_server_version_tools (tool_id);
CREATE INDEX IF NOT EXISTS ix_mcp_server_version_tools_tool_version ON mcp_server_version_tools (tool_version_id);
CREATE INDEX IF NOT EXISTS ix_mcp_server_version_tools_account_id ON mcp_server_version_tools (account_id);

-- A catalog is part of its version: it is written when the version is, and never changed.
CREATE OR REPLACE FUNCTION robotelos_mcp_catalog_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION '% rows are immutable', TG_TABLE_NAME USING ERRCODE = '55000';
END
$$;
DROP TRIGGER IF EXISTS mcp_server_version_tools_immutable ON mcp_server_version_tools;
CREATE TRIGGER mcp_server_version_tools_immutable BEFORE UPDATE ON mcp_server_version_tools
    FOR EACH ROW EXECUTE FUNCTION robotelos_mcp_catalog_guard();

-- Health checks and test calls ----------------------------------------------------------------------------------------

-- A health check is a check of a binding: it asks the address of the binding's current version, with the contract of
-- the server's current version, and records both.
CREATE TABLE IF NOT EXISTS mcp_server_health_checks (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    binding_id uuid NOT NULL,
    binding_version_id uuid,
    server_version_id uuid,
    status text NOT NULL CHECK (status IN ('healthy', 'unhealthy')),
    latency_ms integer CHECK (latency_ms IS NULL OR latency_ms >= 0),
    error text,
    checked_at timestamptz NOT NULL DEFAULT now(),
    checked_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    FOREIGN KEY (binding_id, account_id) REFERENCES mcp_server_bindings (id, account_id) ON DELETE CASCADE,
    FOREIGN KEY (binding_version_id, account_id) REFERENCES mcp_server_binding_versions (id, account_id) ON DELETE SET NULL (binding_version_id),
    FOREIGN KEY (server_version_id, account_id) REFERENCES mcp_server_versions (id, account_id) ON DELETE SET NULL (server_version_id)
);
CREATE INDEX IF NOT EXISTS ix_mcp_health_checks_binding ON mcp_server_health_checks (binding_id, checked_at DESC);
CREATE INDEX IF NOT EXISTS ix_mcp_health_checks_account_id ON mcp_server_health_checks (account_id);

-- A test call is stored as PENDING before the server is called and finished once, as SUCCEEDED or FAILED when the
-- outcome is known and UNKNOWN when it is not (a timeout or a broken connection: the effect may have happened). A
-- finished attempt is never rewritten, so an unknown outcome cannot turn into a success afterwards. It records the
-- server version and the binding version it was made against, and the name of the environment.
CREATE TABLE IF NOT EXISTS mcp_tool_call_attempts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    tool_id uuid NOT NULL,
    tool_version_id uuid,
    server_version_id uuid,
    binding_version_id uuid,
    environment text NOT NULL,
    requested_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    status text NOT NULL CHECK (status IN ('PENDING', 'SUCCEEDED', 'FAILED', 'UNKNOWN')),
    arguments jsonb NOT NULL DEFAULT '{}'::jsonb,
    result jsonb,
    error text,
    approved boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    CONSTRAINT mcp_tool_call_attempts_finished_when_done CHECK ((status = 'PENDING') = (finished_at IS NULL)),
    FOREIGN KEY (tool_id, account_id) REFERENCES mcp_tools (id, account_id) ON DELETE CASCADE,
    FOREIGN KEY (tool_version_id, account_id) REFERENCES mcp_tool_versions (id, account_id) ON DELETE SET NULL (tool_version_id),
    FOREIGN KEY (server_version_id, account_id) REFERENCES mcp_server_versions (id, account_id) ON DELETE SET NULL (server_version_id),
    FOREIGN KEY (binding_version_id, account_id) REFERENCES mcp_server_binding_versions (id, account_id) ON DELETE SET NULL (binding_version_id)
);
CREATE INDEX IF NOT EXISTS ix_mcp_call_attempts_tool ON mcp_tool_call_attempts (tool_id, created_at DESC);
CREATE INDEX IF NOT EXISTS ix_mcp_call_attempts_account_id ON mcp_tool_call_attempts (account_id);

CREATE OR REPLACE FUNCTION robotelos_mcp_attempt_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    -- Deleting a version (only with its server or binding) clears the pointer of the attempts that name it: that
    -- rewrites nothing the attempt says.
    IF (NEW.status, NEW.arguments, NEW.result, NEW.error, NEW.approved, NEW.finished_at, NEW.requested_by, NEW.tool_id, NEW.environment)
       IS NOT DISTINCT FROM (OLD.status, OLD.arguments, OLD.result, OLD.error, OLD.approved, OLD.finished_at, OLD.requested_by, OLD.tool_id, OLD.environment) THEN
        RETURN NEW;
    END IF;
    IF OLD.status <> 'PENDING' OR NEW.status = 'PENDING' THEN
        RAISE EXCEPTION 'a test call is finished once, and a finished one is never rewritten' USING ERRCODE = '55000';
    END IF;
    RETURN NEW;
END
$$;
DROP TRIGGER IF EXISTS mcp_tool_call_attempts_finish_once ON mcp_tool_call_attempts;
CREATE TRIGGER mcp_tool_call_attempts_finish_once BEFORE UPDATE ON mcp_tool_call_attempts
    FOR EACH ROW EXECUTE FUNCTION robotelos_mcp_attempt_guard();

-- The tools a skill version may use ---------------------------------------------------------------------------------------

-- The key to the tool is RESTRICT: deleting a used tool is refused. The skill part floats: a link names the tool, not
-- one of its versions, as the older line documented.
CREATE TABLE IF NOT EXISTS skill_version_tools (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    skill_version_id uuid NOT NULL,
    tool_id uuid NOT NULL,
    PRIMARY KEY (skill_version_id, tool_id),
    FOREIGN KEY (skill_version_id, account_id) REFERENCES skill_versions (id, account_id) ON DELETE CASCADE,
    FOREIGN KEY (tool_id, account_id) REFERENCES mcp_tools (id, account_id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS ix_skill_version_tools_tool ON skill_version_tools (tool_id);
CREATE INDEX IF NOT EXISTS ix_skill_version_tools_account_id ON skill_version_tools (account_id);

-- Row level security: the account, and for a change the permission ----------------------------------------------------------

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['mcp_servers', 'mcp_server_versions', 'mcp_server_bindings', 'mcp_server_binding_versions', 'mcp_server_version_tools',
                         'mcp_server_health_checks', 'mcp_tool_call_attempts', 'skill_version_tools']
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    END LOOP;
END
$$;

DROP POLICY IF EXISTS account_isolation ON mcp_tools;
DROP POLICY IF EXISTS account_isolation ON mcp_tool_versions;

-- The generic shape of one table: every member of the account reads, `mcp.manage` changes. The reading of test calls is
-- for the roles that manage, because the arguments and results of a call can hold what the caller must not spread.
DO $$
DECLARE
    spec record;
    cmd text;
BEGIN
    FOR spec IN SELECT * FROM (VALUES
        ('mcp_servers',             ARRAY['insert', 'update', 'delete'], false),
        ('mcp_server_versions',     ARRAY['insert', 'delete'],           false),
        ('mcp_server_bindings',     ARRAY['insert', 'update', 'delete'], false),
        ('mcp_server_binding_versions', ARRAY['insert', 'delete'],       false),
        ('mcp_server_version_tools', ARRAY['insert'],                    false),
        ('mcp_tools',               ARRAY['insert', 'update', 'delete'], false),
        ('mcp_tool_versions',       ARRAY['insert', 'delete'],           false),
        ('mcp_server_health_checks', ARRAY['insert'],                    false),
        ('mcp_tool_call_attempts',  ARRAY['insert', 'update'],           true)
    ) AS v(tbl, cmds, read_needs_manage) LOOP
        EXECUTE format('DROP POLICY IF EXISTS %I ON %I', spec.tbl || '_select', spec.tbl);
        IF spec.read_needs_manage THEN
            EXECUTE format('CREATE POLICY %I ON %I FOR SELECT TO robotelos_app USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, ''mcp.manage''))',
                           spec.tbl || '_select', spec.tbl);
        ELSE
            EXECUTE format('CREATE POLICY %I ON %I FOR SELECT TO robotelos_app USING (account_id = (SELECT robotelos_account_id()))',
                           spec.tbl || '_select', spec.tbl);
        END IF;
        FOREACH cmd IN ARRAY spec.cmds LOOP
            EXECUTE format('DROP POLICY IF EXISTS %I ON %I', spec.tbl || '_' || cmd, spec.tbl);
            IF cmd = 'insert' THEN
                EXECUTE format('CREATE POLICY %I ON %I FOR INSERT TO robotelos_app WITH CHECK (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, ''mcp.manage''))',
                               spec.tbl || '_insert', spec.tbl);
            ELSIF cmd = 'update' THEN
                EXECUTE format('CREATE POLICY %I ON %I FOR UPDATE TO robotelos_app USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, ''mcp.manage'')) WITH CHECK (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, ''mcp.manage''))',
                               spec.tbl || '_update', spec.tbl);
            ELSE
                EXECUTE format('CREATE POLICY %I ON %I FOR DELETE TO robotelos_app USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, ''mcp.manage''))',
                               spec.tbl || '_delete', spec.tbl);
            END IF;
        END LOOP;
    END LOOP;
END
$$;

-- The tools a skill version allows are part of the skill: they are as visible as the skill version, so the links of a
-- personal skill are seen by its owner only, and they are written by whoever may manage skills.
DROP POLICY IF EXISTS skill_version_tools_select ON skill_version_tools;
CREATE POLICY skill_version_tools_select ON skill_version_tools FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id())
        AND EXISTS (SELECT 1 FROM skill_versions v WHERE v.id = skill_version_tools.skill_version_id AND v.account_id = skill_version_tools.account_id));
DROP POLICY IF EXISTS skill_version_tools_insert ON skill_version_tools;
CREATE POLICY skill_version_tools_insert ON skill_version_tools FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'skills.manage')
        AND EXISTS (SELECT 1 FROM skill_versions v WHERE v.id = skill_version_tools.skill_version_id AND v.account_id = skill_version_tools.account_id));

GRANT SELECT, INSERT, UPDATE, DELETE ON mcp_servers TO robotelos_app;
GRANT SELECT, INSERT, DELETE ON mcp_server_versions, mcp_server_binding_versions TO robotelos_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON mcp_server_bindings TO robotelos_app;
GRANT SELECT, INSERT ON mcp_server_version_tools TO robotelos_app;
GRANT DELETE ON mcp_tools, mcp_tool_versions TO robotelos_app;
GRANT SELECT, INSERT ON mcp_server_health_checks, skill_version_tools TO robotelos_app;
GRANT SELECT, INSERT, UPDATE ON mcp_tool_call_attempts TO robotelos_app;
