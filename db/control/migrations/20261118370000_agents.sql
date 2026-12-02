-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Agents for the web UI, the CLI and the MCP server (docs/architecture/web-slices-on-control-plane.md, step 6a).
--
-- There is one agents API, the one of the control plane. What the UI's data model needs on top of its tables is added:
--
--   agents                 scope (team or personal) with its owner; category and description get their limits
--   agent_version_servers  new: the ONE version of each MCP server an agent version pins (the contract and the
--                          catalog of tools of that server version); no address and no credential
--   agent_version_tools    replaced: not a pinned tool version any more, but the tools an agent version uses, by their
--                          place in the catalog of its pinned server version (server version, tool)
--
-- Why the pin is a server version: a server version is the immutable contract and tool catalog of an MCP server. An agent
-- version pins one of them per server and selects tools from its catalog, so what a tool is (its schema, its
-- description) cannot move under a released agent. The address and the credential are a binding of the server per
-- environment, pinned by the deployment, not by the agent.
--
-- A personal agent belongs to its owner: no other member of the account sees it, nor its draft, versions, links or
-- releases. That is decided here, in row level security, and not only in the service. A team agent may pin only team
-- prompts, personalities and skills; a personal agent may pin team items and its owner's own personal ones.
--
-- Permissions live in the database, as for models, prompts, skills and MCP servers: the catch-all policy
-- `account_isolation` of the agent tables is replaced, because permissive policies are OR-ed and a second policy next to
-- it would restrict nothing. Reading is open to the account's members; creating, editing, versioning and deleting need
-- the permissions agents.create, agents.update, versions.publish and agents.delete of the account (see below).

-- Who may delete an agent -----------------------------------------------------------------------------------------

-- Deleting removes an agent with its draft, its versions and its releases: that is not an edit. It is for owners and
-- maintainers, not for developers, who create, edit and publish.
INSERT INTO role_permissions (role, permission) VALUES
    ('owner', 'agents.delete'), ('maintainer', 'agents.delete')
ON CONFLICT (role, permission) DO NOTHING;

-- True when the user of this transaction holds at least one of the permissions in the account.
CREATE OR REPLACE FUNCTION robotelos_has_any_permission(p_account uuid, VARIADIC p_permissions text[]) RETURNS boolean
    LANGUAGE sql STABLE
AS $$
    SELECT EXISTS (
        SELECT 1
        FROM accounts_memberships m
        JOIN role_permissions rp ON rp.role = m.account_role AND rp.permission = ANY (p_permissions)
        WHERE m.account_id = p_account
          AND m.user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid)
$$;

-- Agents: scope and owner --------------------------------------------------------------------------------------------

ALTER TABLE agents
    ADD COLUMN IF NOT EXISTS scope text NOT NULL DEFAULT 'team',
    -- A member who owns personal agents cannot be deleted before they are handed over or deleted.
    ADD COLUMN IF NOT EXISTS owner_user_id uuid REFERENCES robotelos_users(user_id) ON DELETE RESTRICT;

-- Rules the API also states; the database repeats them. NOT VALID, so that a row written before this migration does not
-- stop it; every new or changed row is checked.
DO $$
DECLARE
    c record;
BEGIN
    FOR c IN SELECT * FROM (VALUES
        ('agents', 'agents_scope_owner',
            'CHECK ((scope = ''team'' AND owner_user_id IS NULL) OR (scope = ''personal'' AND owner_user_id IS NOT NULL))'),
        ('agents', 'agents_description_length', 'CHECK (description IS NULL OR char_length(description) <= 2000)'),
        ('agents', 'agents_category_length', 'CHECK (category IS NULL OR char_length(category) <= 64)')
    ) AS v(tbl, name, definition) LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = c.name AND conrelid = to_regclass(c.tbl)) THEN
            EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I %s NOT VALID', c.tbl, c.name, c.definition);
        END IF;
    END LOOP;
END
$$;

-- The name stays unique over the whole account (agents_account_name_unique): team and personal agents share one space of
-- names, because an agent's name is how a release, a deployment and a route refer to it.

-- The scope of an agent never changes: a personal agent that was shared would carry what only its owner could see into
-- the team's releases, and a team agent that became personal would disappear from the deployments that serve it. A copy
-- in the other scope is the way (the service's Duplicate).
CREATE OR REPLACE FUNCTION robotelos_agent_scope_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.scope IS DISTINCT FROM OLD.scope OR NEW.owner_user_id IS DISTINCT FROM OLD.owner_user_id THEN
        RAISE EXCEPTION 'the scope and the owner of an agent cannot change' USING ERRCODE = '55000';
    END IF;
    RETURN NEW;
END
$$;
DROP TRIGGER IF EXISTS agents_scope_guard ON agents;
CREATE TRIGGER agents_scope_guard BEFORE UPDATE ON agents
    FOR EACH ROW EXECUTE FUNCTION robotelos_agent_scope_guard();

-- What a team agent may pin ------------------------------------------------------------------------------------------

-- A team agent pins team prompts, personalities and skills only; a personal agent pins team ones and its owner's own
-- personal ones. SECURITY DEFINER because the question is about rows the writer may not see (another member's personal
-- prompt exists, and is refused all the same).
CREATE OR REPLACE FUNCTION robotelos_agent_pin_scope_guard() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT
AS $$
DECLARE
    agent_scope text;
    agent_owner uuid;
    pinned_scope text;
    pinned_owner uuid;
    pin uuid;
    pins uuid[];
BEGIN
    IF TG_TABLE_NAME = 'agent_versions' THEN
        SELECT a.scope, a.owner_user_id INTO agent_scope, agent_owner FROM agents a WHERE a.id = NEW.agent_id AND a.account_id = NEW.account_id;
    ELSE
        SELECT a.scope, a.owner_user_id INTO agent_scope, agent_owner
          FROM agent_versions v JOIN agents a ON a.id = v.agent_id AND a.account_id = v.account_id
         WHERE v.id = NEW.agent_version_id;
    END IF;
    IF agent_scope IS NULL THEN
        RETURN NEW;
    END IF;
    IF TG_TABLE_NAME = 'agent_versions' THEN
        pins := ARRAY[NEW.prompt_version_id, NEW.personality_prompt_version_id];
    ELSIF TG_TABLE_NAME = 'agent_version_prompts' THEN
        pins := ARRAY[NEW.prompt_version_id];
    ELSE
        pins := ARRAY[]::uuid[];
    END IF;
    FOREACH pin IN ARRAY pins LOOP
        IF pin IS NULL THEN
            CONTINUE;
        END IF;
        SELECT p.scope, p.owner_user_id INTO pinned_scope, pinned_owner
          FROM prompt_versions pv JOIN prompts p ON p.id = pv.prompt_id AND p.account_id = pv.account_id WHERE pv.id = pin;
        IF pinned_scope = 'personal' AND (agent_scope = 'team' OR pinned_owner IS DISTINCT FROM agent_owner) THEN
            RAISE EXCEPTION 'a team agent pins team prompts only, and a personal agent only its owner''s own personal ones' USING ERRCODE = '23514';
        END IF;
    END LOOP;
    IF TG_TABLE_NAME = 'agent_version_skills' THEN
        SELECT s.scope, s.owner_user_id INTO pinned_scope, pinned_owner
          FROM skill_versions sv JOIN skills s ON s.id = sv.skill_id AND s.account_id = sv.account_id WHERE sv.id = NEW.skill_version_id;
        IF pinned_scope = 'personal' AND (agent_scope = 'team' OR pinned_owner IS DISTINCT FROM agent_owner) THEN
            RAISE EXCEPTION 'a team agent pins team skills only, and a personal agent only its owner''s own personal ones' USING ERRCODE = '23514';
        END IF;
    END IF;
    RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION robotelos_agent_pin_scope_guard() FROM PUBLIC;

DROP TRIGGER IF EXISTS agent_versions_pin_scope ON agent_versions;
CREATE TRIGGER agent_versions_pin_scope BEFORE INSERT OR UPDATE ON agent_versions
    FOR EACH ROW EXECUTE FUNCTION robotelos_agent_pin_scope_guard();
DROP TRIGGER IF EXISTS agent_version_skills_pin_scope ON agent_version_skills;
CREATE TRIGGER agent_version_skills_pin_scope BEFORE INSERT ON agent_version_skills
    FOR EACH ROW EXECUTE FUNCTION robotelos_agent_pin_scope_guard();
DROP TRIGGER IF EXISTS agent_version_prompts_pin_scope ON agent_version_prompts;
CREATE TRIGGER agent_version_prompts_pin_scope BEFORE INSERT ON agent_version_prompts
    FOR EACH ROW EXECUTE FUNCTION robotelos_agent_pin_scope_guard();

-- The pins on MCP servers: one server version per server, and the tools used from its catalog ------------------------

-- A pin names a server version of its own server and account; the keys below let a foreign key say so.
DO $$
BEGIN
    ALTER TABLE mcp_server_versions ADD CONSTRAINT mcp_server_versions_id_server_account_key UNIQUE (id, server_id, account_id);
EXCEPTION WHEN duplicate_object OR duplicate_table THEN NULL;
END
$$;
DO $$
BEGIN
    ALTER TABLE mcp_server_version_tools ADD CONSTRAINT mcp_server_version_tools_key_account_key UNIQUE (server_version_id, tool_id, account_id);
EXCEPTION WHEN duplicate_object OR duplicate_table THEN NULL;
END
$$;

CREATE TABLE IF NOT EXISTS agent_version_servers (
    agent_version_id uuid NOT NULL,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    server_id uuid NOT NULL,
    -- RESTRICT: a server version that an agent version pins cannot be deleted, with its server or without.
    server_version_id uuid NOT NULL,
    added_at timestamptz NOT NULL DEFAULT now(),
    added_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    CONSTRAINT agent_version_servers_pkey PRIMARY KEY (agent_version_id, server_id),
    CONSTRAINT agent_version_servers_pin_key UNIQUE (agent_version_id, server_version_id),
    CONSTRAINT agent_version_servers_agent_version_fk FOREIGN KEY (agent_version_id, account_id)
        REFERENCES agent_versions(id, account_id) ON DELETE CASCADE,
    CONSTRAINT agent_version_servers_server_version_fk FOREIGN KEY (server_version_id, server_id, account_id)
        REFERENCES mcp_server_versions(id, server_id, account_id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS ix_agent_version_servers_server_version ON agent_version_servers (server_version_id);
CREATE INDEX IF NOT EXISTS ix_agent_version_servers_account_id ON agent_version_servers (account_id);

-- agent_version_tools changes its shape: it pinned a tool version, it now names a tool of the catalog of a pinned server
-- version. The old rows are carried over where the tool is in the catalog of the current version of its server, and the
-- server version is pinned with them; a row for a tool that has no server (the old line allowed that) or is in no catalog
-- cannot be expressed in the new shape and is not carried over.
DO $$
DECLARE
    dropped bigint;
BEGIN
    IF EXISTS (SELECT 1 FROM information_schema.columns
                WHERE table_schema = current_schema() AND table_name = 'agent_version_tools' AND column_name = 'mcp_tool_version_id') THEN
        CREATE TABLE agent_version_tools_new (
            agent_version_id uuid NOT NULL,
            account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
            server_version_id uuid NOT NULL,
            tool_id uuid NOT NULL,
            added_at timestamptz NOT NULL DEFAULT now(),
            added_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
            CONSTRAINT agent_version_tools_new_pkey PRIMARY KEY (agent_version_id, tool_id),
            CONSTRAINT agent_version_tools_new_agent_version_fk FOREIGN KEY (agent_version_id, account_id)
                REFERENCES agent_versions(id, account_id) ON DELETE CASCADE,
            -- The server version the tool is taken from is one the agent version pins.
            CONSTRAINT agent_version_tools_new_pin_fk FOREIGN KEY (agent_version_id, server_version_id)
                REFERENCES agent_version_servers(agent_version_id, server_version_id) ON DELETE CASCADE,
            -- The tool is in the catalog of that server version.
            CONSTRAINT agent_version_tools_new_catalog_fk FOREIGN KEY (server_version_id, tool_id, account_id)
                REFERENCES mcp_server_version_tools(server_version_id, tool_id, account_id) ON DELETE RESTRICT
        );
        INSERT INTO agent_version_servers (agent_version_id, account_id, server_id, server_version_id, added_at, added_by)
        SELECT DISTINCT ON (l.agent_version_id, t.server_id) l.agent_version_id, l.account_id, t.server_id, s.current_version_id, l.added_at, l.added_by
          FROM agent_version_tools l
          JOIN mcp_tool_versions tv ON tv.id = l.mcp_tool_version_id AND tv.account_id = l.account_id
          JOIN mcp_tools t ON t.id = tv.mcp_tool_id AND t.account_id = tv.account_id
          JOIN mcp_servers s ON s.id = t.server_id AND s.account_id = t.account_id
          JOIN mcp_server_version_tools c ON c.server_version_id = s.current_version_id AND c.tool_id = t.id AND c.account_id = t.account_id
         ORDER BY l.agent_version_id, t.server_id
        ON CONFLICT DO NOTHING;
        INSERT INTO agent_version_tools_new (agent_version_id, account_id, server_version_id, tool_id, added_at, added_by)
        SELECT l.agent_version_id, l.account_id, s.current_version_id, t.id, l.added_at, l.added_by
          FROM agent_version_tools l
          JOIN mcp_tool_versions tv ON tv.id = l.mcp_tool_version_id AND tv.account_id = l.account_id
          JOIN mcp_tools t ON t.id = tv.mcp_tool_id AND t.account_id = tv.account_id
          JOIN mcp_servers s ON s.id = t.server_id AND s.account_id = t.account_id
          JOIN mcp_server_version_tools c ON c.server_version_id = s.current_version_id AND c.tool_id = t.id AND c.account_id = t.account_id
         WHERE EXISTS (SELECT 1 FROM agent_version_servers p WHERE p.agent_version_id = l.agent_version_id AND p.server_version_id = s.current_version_id)
        ON CONFLICT DO NOTHING;
        SELECT (SELECT count(*) FROM agent_version_tools) - (SELECT count(*) FROM agent_version_tools_new) INTO dropped;
        IF dropped > 0 THEN
            RAISE NOTICE 'agent_version_tools: % rows had no place in a server catalog and were not carried over', dropped;
        END IF;
        DROP TABLE agent_version_tools;
        ALTER TABLE agent_version_tools_new RENAME TO agent_version_tools;
        ALTER TABLE agent_version_tools RENAME CONSTRAINT agent_version_tools_new_pkey TO agent_version_tools_pkey;
        ALTER TABLE agent_version_tools RENAME CONSTRAINT agent_version_tools_new_agent_version_fk TO agent_version_tools_agent_version_fk;
        ALTER TABLE agent_version_tools RENAME CONSTRAINT agent_version_tools_new_pin_fk TO agent_version_tools_pin_fk;
        ALTER TABLE agent_version_tools RENAME CONSTRAINT agent_version_tools_new_catalog_fk TO agent_version_tools_catalog_fk;
    END IF;
END
$$;
CREATE INDEX IF NOT EXISTS ix_agent_version_tools_tool ON agent_version_tools (tool_id);
CREATE INDEX IF NOT EXISTS ix_agent_version_tools_account_id ON agent_version_tools (account_id);

-- Only a draft's links change, and every write to them counts as a change of the draft (the triggers of the other links).
DO $$
DECLARE
    link record;
BEGIN
    FOR link IN SELECT * FROM (VALUES
        ('agent_version_servers', 'agent_version_id'),
        ('agent_version_tools', 'agent_version_id')) AS t(table_name, parent_column)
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

-- An archived MCP server is not pinned any more: it stays in what already pins it, and nothing new is added.
CREATE OR REPLACE FUNCTION robotelos_agent_pin_server_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM mcp_servers s WHERE s.id = NEW.server_id AND s.account_id = NEW.account_id AND s.archived_at IS NOT NULL) THEN
        RAISE EXCEPTION 'an archived MCP server cannot be pinned' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
DROP TRIGGER IF EXISTS agent_version_servers_pin_server ON agent_version_servers;
CREATE TRIGGER agent_version_servers_pin_server BEFORE INSERT ON agent_version_servers
    FOR EACH ROW EXECUTE FUNCTION robotelos_agent_pin_server_guard();

-- Deleting an agent ----------------------------------------------------------------------------------------------------

-- A published version and its release hold still, with one exception: deleting an agent deletes them. The service names
-- the agent in `robotelos.deleting_agent` for the transaction. What a deployment, a rollout, a promotion or another agent's
-- sub-agent link still pins fails on its own RESTRICT key, whatever the setting says.
CREATE OR REPLACE FUNCTION robotelos_agent_versions_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF OLD.is_working_draft OR OLD.agent_id::text = current_setting('robotelos.deleting_agent', true) THEN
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

CREATE OR REPLACE FUNCTION robotelos_agent_releases_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
DECLARE
    is_draft boolean;
BEGIN
    IF TG_OP = 'DELETE' AND OLD.agent_id::text = current_setting('robotelos.deleting_agent', true) THEN
        RETURN OLD;
    END IF;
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

-- Row level security: the account, the scope, and for a change the permission ---------------------------------------------

DROP POLICY IF EXISTS account_isolation ON agents;
DROP POLICY IF EXISTS account_isolation ON agent_versions;
DROP POLICY IF EXISTS account_isolation ON agent_version_prompts;
DROP POLICY IF EXISTS account_isolation ON agent_version_skills;
DROP POLICY IF EXISTS account_isolation ON agent_version_tools;
DROP POLICY IF EXISTS account_isolation ON agent_version_agents;
DROP POLICY IF EXISTS account_isolation ON agent_releases;

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['agent_version_servers', 'agent_version_tools'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('DROP POLICY IF EXISTS control_all ON %I', t);
        EXECUTE format('CREATE POLICY control_all ON %I FOR ALL TO robotelos_control USING (true) WITH CHECK (true)', t);
    END LOOP;
END
$$;

-- What a user sees of an agent row: the team's agents, and their own personal ones. The policies of everything that hangs
-- on an agent ask the agents table (through agent_versions), so a draft, a version, a link and a release are exactly as
-- visible as their agent.
DROP POLICY IF EXISTS agents_select ON agents;
CREATE POLICY agents_select ON agents FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())));
DROP POLICY IF EXISTS agents_insert ON agents;
CREATE POLICY agents_insert ON agents FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'agents.create')
        AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())));
-- An update of the record is an edit of its metadata (agents.update), or the bookkeeping of a new version (versions.publish).
DROP POLICY IF EXISTS agents_update ON agents;
CREATE POLICY agents_update ON agents FOR UPDATE TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_any_permission(account_id, 'agents.update', 'versions.publish')
        AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())))
    WITH CHECK (account_id = (SELECT robotelos_account_id()) AND robotelos_has_any_permission(account_id, 'agents.update', 'versions.publish')
        AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())));
DROP POLICY IF EXISTS agents_delete ON agents;
CREATE POLICY agents_delete ON agents FOR DELETE TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'agents.delete')
        AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())));

-- Everything below an agent: seen as the agent is seen; written by whoever creates, edits or publishes it; removed with it.
DO $$
DECLARE
    spec record;
BEGIN
    FOR spec IN SELECT * FROM (VALUES
        ('agent_versions',        'agent_id',                ARRAY['insert', 'update', 'delete']),
        ('agent_version_prompts', 'agent_version_id',        ARRAY['insert', 'delete']),
        ('agent_version_skills',  'agent_version_id',        ARRAY['insert', 'delete']),
        ('agent_version_servers', 'agent_version_id',        ARRAY['insert', 'delete']),
        ('agent_version_tools',   'agent_version_id',        ARRAY['insert', 'delete']),
        ('agent_version_agents',  'parent_agent_version_id', ARRAY['insert', 'delete']),
        ('agent_releases',        'agent_id',                ARRAY['insert', 'delete'])
    ) AS v(tbl, parent_column, cmds) LOOP
        -- The visibility of the row: its agent is visible (agent_versions asks agents; the others ask their version).
        DECLARE
            visible text;
            writer constant text := 'robotelos_has_any_permission(account_id, ''agents.create'', ''agents.update'', ''versions.publish'')';
            cmd text;
        BEGIN
            IF spec.tbl IN ('agent_versions', 'agent_releases') THEN
                visible := format('EXISTS (SELECT 1 FROM agents a WHERE a.id = %I.agent_id AND a.account_id = %I.account_id)', spec.tbl, spec.tbl);
            ELSE
                visible := format('EXISTS (SELECT 1 FROM agent_versions v WHERE v.id = %I.%I AND v.account_id = %I.account_id)', spec.tbl, spec.parent_column, spec.tbl);
            END IF;
            EXECUTE format('DROP POLICY IF EXISTS %I ON %I', spec.tbl || '_select', spec.tbl);
            EXECUTE format('CREATE POLICY %I ON %I FOR SELECT TO robotelos_app USING (account_id = (SELECT robotelos_account_id()) AND %s)',
                           spec.tbl || '_select', spec.tbl, visible);
            FOREACH cmd IN ARRAY spec.cmds LOOP
                EXECUTE format('DROP POLICY IF EXISTS %I ON %I', spec.tbl || '_' || cmd, spec.tbl);
                IF cmd = 'insert' THEN
                    EXECUTE format('CREATE POLICY %I ON %I FOR INSERT TO robotelos_app WITH CHECK (account_id = (SELECT robotelos_account_id()) AND %s AND %s)',
                                   spec.tbl || '_insert', spec.tbl, writer, visible);
                ELSIF cmd = 'update' THEN
                    EXECUTE format('CREATE POLICY %I ON %I FOR UPDATE TO robotelos_app USING (account_id = (SELECT robotelos_account_id()) AND %s AND %s) WITH CHECK (account_id = (SELECT robotelos_account_id()) AND %s AND %s)',
                                   spec.tbl || '_update', spec.tbl, writer, visible, writer, visible);
                ELSE
                    -- A link is replaced by whoever edits the draft; a version and a release go only with their agent (agents.delete).
                    EXECUTE format('CREATE POLICY %I ON %I FOR DELETE TO robotelos_app USING (account_id = (SELECT robotelos_account_id()) AND %s AND %s)',
                                   spec.tbl || '_delete', spec.tbl,
                                   CASE WHEN spec.tbl IN ('agent_versions', 'agent_releases') THEN 'robotelos_has_permission(account_id, ''agents.delete'')'
                                        ELSE 'robotelos_has_any_permission(account_id, ''agents.create'', ''agents.update'', ''versions.publish'', ''agents.delete'')' END,
                                   visible);
                END IF;
            END LOOP;
        END;
    END LOOP;
END
$$;

GRANT DELETE ON agents, agent_releases TO robotelos_app;
GRANT SELECT, INSERT, DELETE ON agent_version_servers, agent_version_tools TO robotelos_app;
GRANT SELECT ON agent_version_servers, agent_version_tools TO robotelos_control;
