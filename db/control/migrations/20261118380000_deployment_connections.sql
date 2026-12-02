-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Deployments pin the connections of the MCP servers they call (step 6b of the web migration).
--
-- A connection is a binding version of a server in the environment a deployment reaches: the address and the reference of
-- the credential, as they were when the generation was made. The generation of agent_rollouts is the unit that the fleet
-- receives, so a change of an address reaches an environment only with a new generation, that is, with a rollout.
--
-- A value is never here: secret_ref is a reference into the secret store, and the table refuses anything else.

CREATE TABLE IF NOT EXISTS agent_rollout_connections (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    agent_id uuid NOT NULL,
    environment_id uuid NOT NULL,
    generation bigint NOT NULL CHECK (generation > 0),
    -- stable is the release that serves all conversations; candidate is the one a canary or a blue/green runs next to it.
    slot text NOT NULL CHECK (slot IN ('stable', 'candidate')),
    server_id uuid NOT NULL,
    server_name text NOT NULL CHECK (char_length(server_name) BETWEEN 1 AND 128),
    server_version_id uuid NOT NULL,
    binding_id uuid NOT NULL,
    binding_version_id uuid NOT NULL,
    transport_type text NOT NULL CHECK (transport_type IN ('streamable_http', 'sse')),
    auth_type text NOT NULL CHECK (auth_type IN ('none', 'api_key', 'basic_auth')),
    url text NOT NULL CHECK (char_length(url) BETWEEN 1 AND 2048),
    secret_ref text NOT NULL CHECK (secret_ref ~ '^secret://[a-z0-9][a-z0-9._/-]{0,200}$'),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT agent_rollout_connections_pkey PRIMARY KEY (account_id, agent_id, environment_id, generation, slot, server_id),
    CONSTRAINT agent_rollout_connections_environment_fk FOREIGN KEY (environment_id, account_id)
        REFERENCES environments (id, account_id) ON DELETE CASCADE,
    CONSTRAINT agent_rollout_connections_binding_version_fk FOREIGN KEY (binding_version_id, account_id)
        REFERENCES mcp_server_binding_versions (id, account_id) ON DELETE RESTRICT,
    CONSTRAINT agent_rollout_connections_server_version_fk FOREIGN KEY (server_version_id, account_id)
        REFERENCES mcp_server_versions (id, account_id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS ix_agent_rollout_connections_binding_version
    ON agent_rollout_connections (binding_version_id);

-- Immutable: a generation's connections are what it was made with. Only an account's deletion removes them.
CREATE OR REPLACE FUNCTION robotelos_agent_rollout_connections_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        RAISE EXCEPTION 'connections of a rollout generation cannot be changed' USING ERRCODE = '55000';
    END IF;
    RETURN OLD;
END;
$$;

DROP TRIGGER IF EXISTS agent_rollout_connections_immutable ON agent_rollout_connections;
CREATE TRIGGER agent_rollout_connections_immutable BEFORE UPDATE ON agent_rollout_connections
    FOR EACH ROW EXECUTE FUNCTION robotelos_agent_rollout_connections_guard();

ALTER TABLE agent_rollout_connections ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_rollout_connections FORCE ROW LEVEL SECURITY;

-- The account reads a deployment's connections with the right to read deployments, and writes them only where a
-- deployment is made: the deploy service checks the permission first, the policy checks the account again.
DROP POLICY IF EXISTS agent_rollout_connections_select ON agent_rollout_connections;
CREATE POLICY agent_rollout_connections_select ON agent_rollout_connections FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'deployments.read'));

DROP POLICY IF EXISTS agent_rollout_connections_insert ON agent_rollout_connections;
CREATE POLICY agent_rollout_connections_insert ON agent_rollout_connections FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT robotelos_account_id())
        AND (robotelos_has_permission(account_id, 'agents.deploy') OR robotelos_has_permission(account_id, 'deployments.manage')));

-- The fleet reads the connections of the accounts it is granted, like the releases and the environments.
DROP POLICY IF EXISTS fleet_granted ON agent_rollout_connections;
CREATE POLICY fleet_granted ON agent_rollout_connections FOR SELECT TO robotelos_fleet USING (EXISTS (
    SELECT 1 FROM fleet_account_grants g
    WHERE g.fleet_id = (SELECT robotelos_fleet_id()) AND g.account_id = agent_rollout_connections.account_id));

GRANT SELECT, INSERT ON agent_rollout_connections TO robotelos_app;
GRANT SELECT ON agent_rollout_connections TO robotelos_fleet;

-- The control role advances rollouts in the background; it writes the connections of the generations it makes, as it
-- writes the generations themselves (the same policy as the other control tables).
GRANT SELECT, INSERT ON agent_rollout_connections TO robotelos_control;
DROP POLICY IF EXISTS control_all ON agent_rollout_connections;
CREATE POLICY control_all ON agent_rollout_connections FOR ALL TO robotelos_control USING (true) WITH CHECK (true);

-- Pinning a connection reads the server, its version, the binding and the binding version the background advance
-- resolves. The control role reads those tables (and writes nothing in them).
GRANT SELECT ON mcp_servers, mcp_server_versions, mcp_server_bindings, mcp_server_binding_versions, agent_version_servers TO robotelos_control;
DROP POLICY IF EXISTS control_read ON mcp_servers;
CREATE POLICY control_read ON mcp_servers FOR SELECT TO robotelos_control USING (true);
DROP POLICY IF EXISTS control_read ON mcp_server_versions;
CREATE POLICY control_read ON mcp_server_versions FOR SELECT TO robotelos_control USING (true);
DROP POLICY IF EXISTS control_read ON mcp_server_bindings;
CREATE POLICY control_read ON mcp_server_bindings FOR SELECT TO robotelos_control USING (true);
DROP POLICY IF EXISTS control_read ON mcp_server_binding_versions;
CREATE POLICY control_read ON mcp_server_binding_versions FOR SELECT TO robotelos_control USING (true);
DROP POLICY IF EXISTS control_read ON agent_version_servers;
CREATE POLICY control_read ON agent_version_servers FOR SELECT TO robotelos_control USING (true);
