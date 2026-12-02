-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the connections a deployment pins (migration 20261118380000).
--
--   * the table holds what a generation pins for each MCP server: the address and the reference of the credential, never
--     a value; an edit of a written connection is refused (checked against a real row in the deployment tests),
--   * row level security is forced, with one policy per command for the application and the fleet's read for granted
--     accounts only.

BEGIN;

SELECT plan(23);

SELECT has_table('agent_rollout_connections', 'the connections of a generation are a table');
SELECT has_column('agent_rollout_connections', c)
  FROM unnest(ARRAY['account_id', 'agent_id', 'environment_id', 'generation', 'slot', 'server_id', 'server_name',
                    'server_version_id', 'binding_version_id', 'transport_type', 'auth_type', 'url', 'secret_ref']) AS c;
SELECT hasnt_column('agent_rollout_connections', c) FROM unnest(ARRAY['secret', 'api_key', 'password', 'ciphertext']) AS c;
SELECT is(
  (SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE relname = 'agent_rollout_connections'),
  true,
  'row level security is enabled and forced'
);
SELECT policies_are('agent_rollout_connections',
  ARRAY['agent_rollout_connections_select', 'agent_rollout_connections_insert', 'control_all', 'fleet_granted'],
  'the application reads and appends; the control role has its catch-all; the fleet reads granted accounts');
SELECT has_trigger('agent_rollout_connections', 'agent_rollout_connections_immutable', 'a written connection cannot be edited');
SELECT is(
  (SELECT count(*)::int FROM pg_constraint WHERE conrelid = 'agent_rollout_connections'::regclass AND contype = 'f'),
  4,
  'the account, the environment, the binding version and the server version are foreign keys'
);
SELECT ok(
  has_table_privilege('robotelos_fleet', 'agent_rollout_connections', 'SELECT')
  AND NOT has_table_privilege('robotelos_fleet', 'agent_rollout_connections', 'INSERT'),
  'the fleet reads the connections and writes nothing'
);

SELECT * FROM finish();
ROLLBACK;
