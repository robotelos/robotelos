-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: MCP servers, their tools and the records around them on the control chain (migration 20261118360000).
--
-- What these tests pin down, as the application role would experience it:
--   * what the UI's data model added to the tables (servers and their versions, the typed tool definition, the current
--     version of a server, of a binding and of a tool),
--   * the default binding of a server (no environment) applies to every environment without a binding of its own: the
--     binding of the environment wins, then the default, then none; one default per server,
--   * a server version is the contract and the catalog of its tools, with no address and no credential; the address and
--     the reference of the credential belong to a binding of the server in one environment, and every change of them is a
--     new binding version,
--   * every table carries forced row level security with one policy per command; the catch-all account_isolation of the
--     tool tables is gone, because permissive policies are OR-ed and would void the rest,
--   * a credential is a reference, never a value: there is no column for one, and the reference column refuses a value,
--   * only a role that holds mcp.manage writes, and only in its own account; every role reads servers and tools; the
--     arguments and results of test calls are for the roles that manage,
--   * a version cannot be edited, cannot be deleted while its server lives, and not at all while a skill version allows
--     its tool or an agent version pins it,
--   * a test call is stored before it runs and is finished once.

BEGIN;

SELECT plan(151);

-- The control role (robotelos_control) reads these tables to resolve the connections a background advance pins: that is
-- the one read policy beyond the application's, and it is the only one for that role.

-- Structure --------------------------------------------------------------------------------------

SELECT has_table(t) FROM unnest(ARRAY['mcp_servers', 'mcp_server_versions', 'mcp_server_version_tools', 'mcp_server_bindings',
                                      'mcp_server_binding_versions', 'mcp_server_health_checks', 'mcp_tool_call_attempts',
                                      'skill_version_tools']) AS t;
SELECT hasnt_column('mcp_server_versions', c) FROM unnest(ARRAY['url', 'secret_ref']) AS c;
SELECT hasnt_column('mcp_servers', c) FROM unnest(ARRAY['status', 'health_percentage']) AS c;
SELECT has_column('mcp_tools', c) FROM unnest(ARRAY['server_id', 'current_version_id', 'removed_at']) AS c;
SELECT has_column('mcp_tool_versions', c)
  FROM unnest(ARRAY['title', 'description', 'input_schema', 'output_schema', 'annotations', 'needs_approval', 'needs_auth', 'definition_hash']) AS c;
SELECT hasnt_table('mcp_server_secrets', 'there is no table of sealed secrets: a credential is a reference');
SELECT hasnt_column('mcp_server_binding_versions', c) FROM unnest(ARRAY['secret', 'ciphertext', 'api_key', 'password']) AS c;
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname IN ('mcp_servers', 'mcp_server_versions', 'mcp_server_version_tools', 'mcp_server_bindings',
                          'mcp_server_binding_versions', 'mcp_tools', 'mcp_tool_versions', 'mcp_server_health_checks',
                          'mcp_tool_call_attempts', 'skill_version_tools')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on every MCP table'
);
SELECT policies_are('mcp_servers', ARRAY['mcp_servers_select', 'mcp_servers_insert', 'mcp_servers_update', 'mcp_servers_delete', 'control_read'],
  'mcp_servers has one policy per command');
SELECT policies_are('mcp_server_versions', ARRAY['mcp_server_versions_select', 'mcp_server_versions_insert', 'mcp_server_versions_delete', 'control_read'],
  'mcp_server_versions has one policy per command that the application may use');
SELECT policies_are('mcp_server_bindings', ARRAY['mcp_server_bindings_select', 'mcp_server_bindings_insert', 'mcp_server_bindings_update', 'mcp_server_bindings_delete', 'control_read'],
  'mcp_server_bindings has one policy per command');
SELECT policies_are('mcp_server_binding_versions', ARRAY['mcp_server_binding_versions_select', 'mcp_server_binding_versions_insert', 'mcp_server_binding_versions_delete', 'control_read'],
  'mcp_server_binding_versions has one policy per command that the application may use');
SELECT policies_are('mcp_server_version_tools', ARRAY['mcp_server_version_tools_select', 'mcp_server_version_tools_insert'],
  'the catalog of a server version is read and appended');
SELECT policies_are('mcp_tools', ARRAY['control_all', 'mcp_tools_select', 'mcp_tools_insert', 'mcp_tools_update', 'mcp_tools_delete'],
  'mcp_tools has one policy per command and no catch-all for the application');
SELECT policies_are('mcp_tool_versions', ARRAY['control_all', 'mcp_tool_versions_select', 'mcp_tool_versions_insert', 'mcp_tool_versions_delete'],
  'mcp_tool_versions has one policy per command and no catch-all for the application');
SELECT policies_are('mcp_server_health_checks', ARRAY['mcp_server_health_checks_select', 'mcp_server_health_checks_insert'],
  'health checks are read and appended');
SELECT policies_are('mcp_tool_call_attempts', ARRAY['mcp_tool_call_attempts_select', 'mcp_tool_call_attempts_insert', 'mcp_tool_call_attempts_update'],
  'call attempts are read, appended and finished');
SELECT policies_are('skill_version_tools', ARRAY['skill_version_tools_select', 'skill_version_tools_insert'],
  'the tools a skill version allows are read and appended');

-- Permissions as data --------------------------------------------------------------------------------

SELECT is((SELECT array_agg(role ORDER BY role) FROM role_permissions WHERE permission = 'mcp.manage'),
  ARRAY['developer', 'maintainer', 'owner']::varchar[], 'owners, maintainers and developers manage MCP servers, nobody else');
SELECT is((SELECT count(*)::int FROM role_permissions WHERE permission = 'mcp.read'), 5, 'every role reads MCP servers');

-- Test data, written as the table owner ------------------------------------------------------------------

INSERT INTO robotelos_users (user_id, email) VALUES
  ('00000000-0000-0000-0000-0000000000a1', 'owner1@example.test'),
  ('00000000-0000-0000-0000-0000000000a2', 'owner2@example.test'),
  ('00000000-0000-0000-0000-0000000000a3', 'reporter1@example.test'),
  ('00000000-0000-0000-0000-0000000000a4', 'maintainer1@example.test'),
  ('00000000-0000-0000-0000-0000000000a5', 'developer1@example.test'),
  ('00000000-0000-0000-0000-0000000000a6', 'outsider@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'One', 'one'),
  ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000a2', 'Two', 'two');
INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES
  ('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000b1', 'owner'),
  ('00000000-0000-0000-0000-0000000000a3', '00000000-0000-0000-0000-0000000000b1', 'reporter'),
  ('00000000-0000-0000-0000-0000000000a4', '00000000-0000-0000-0000-0000000000b1', 'maintainer'),
  ('00000000-0000-0000-0000-0000000000a5', '00000000-0000-0000-0000-0000000000b1', 'developer'),
  ('00000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-0000000000b2', 'owner');
-- A server of each account; the fixtures know nothing of the pointer.
INSERT INTO mcp_servers (id, account_id, name) VALUES
  ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 'weather'),
  ('00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000b2', 'other');
INSERT INTO mcp_server_versions (id, server_id, account_id, version) VALUES
  ('00000000-0000-0000-0000-0000000000d1', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 1),
  ('00000000-0000-0000-0000-0000000000d2', '00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000b2', 1);
-- The environments of the accounts, and a binding of the first server in dev, with its first version.
SELECT robotelos_create_default_environments(id) FROM accounts WHERE id IN ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000b2');
INSERT INTO mcp_server_bindings (id, account_id, server_id, environment_id)
SELECT '00000000-0000-0000-0000-000000000091'::uuid, e.account_id, '00000000-0000-0000-0000-0000000000c1', e.id FROM environments e
 WHERE e.account_id = '00000000-0000-0000-0000-0000000000b1' AND e.environment_name = 'dev';
INSERT INTO mcp_server_binding_versions (id, account_id, binding_id, version, url, secret_ref) VALUES
  ('00000000-0000-0000-0000-000000000092', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000091', 1,
   'https://mcp.example.test/mcp', 'secret://mcp-bindings/00000000-0000-0000-0000-000000000091');
-- A tool of the first server, with a version that carries the typed definition, and a tool of the second.
INSERT INTO mcp_tools (id, account_id, server_id, name) VALUES
  ('00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000c1', 'forecast'),
  ('00000000-0000-0000-0000-0000000000e2', '00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000c2', 'secret-tool');
INSERT INTO mcp_tool_versions (id, mcp_tool_id, account_id, version, definition, title, description, input_schema, needs_approval, definition_hash) VALUES
  ('00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000b1', 1,
   '{"name": "forecast"}', 'Forecast', 'The weather', '{"type": "object"}', false, 'hash-1'),
  ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000e2', '00000000-0000-0000-0000-0000000000b2', 1,
   '{"name": "secret-tool"}', NULL, NULL, '{}', false, 'hash-2');

SELECT is((SELECT current_version_id FROM mcp_servers WHERE id = '00000000-0000-0000-0000-0000000000c1'),
  '00000000-0000-0000-0000-0000000000d1'::uuid, 'the first version of a server becomes its current version');
SELECT is((SELECT transport_type || '/' || auth_type || '/' || forward_user_token::text || '/' || auth_config::text
             FROM mcp_server_versions WHERE id = '00000000-0000-0000-0000-0000000000d1'),
  'sse/none/false/{}', 'a version defaults to SSE, no authentication, no forwarding and no settings');
SELECT is((SELECT version FROM mcp_servers WHERE id = '00000000-0000-0000-0000-0000000000c1'), 1, 'a new server is at version 1');
SELECT is((SELECT status || '/' || version || '/' || (current_version_id = '00000000-0000-0000-0000-000000000092')::text
             FROM mcp_server_bindings WHERE id = '00000000-0000-0000-0000-000000000091'),
  'unknown/1/true', 'a new binding has an unknown health, is at version 1 and points at its first version');
SELECT is((SELECT current_version_id FROM mcp_tools WHERE id = '00000000-0000-0000-0000-0000000000e1'),
  '00000000-0000-0000-0000-0000000000f1'::uuid, 'the first version of a tool becomes its current version');

INSERT INTO mcp_server_versions (id, server_id, account_id, version, transport_type, auth_type) VALUES
  ('00000000-0000-0000-0000-0000000000d3', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 2,
   'streamable_http', 'api_key');
SELECT is((SELECT current_version_id FROM mcp_servers WHERE id = '00000000-0000-0000-0000-0000000000c1'),
  '00000000-0000-0000-0000-0000000000d3'::uuid, 'a newer version moves the current version of a server');
SELECT is((SELECT version FROM mcp_servers WHERE id = '00000000-0000-0000-0000-0000000000c1'), 2,
  'the server''s version is the number of its current version: the number a client locks on');

-- A new binding version is the next address and credential reference of the binding, and moves its lock number.
INSERT INTO mcp_server_binding_versions (id, account_id, binding_id, version, url, secret_ref) VALUES
  ('00000000-0000-0000-0000-000000000093', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000091', 2,
   'https://mcp.example.test/v2', 'secret://mcp-bindings/00000000-0000-0000-0000-000000000091');
SELECT is((SELECT current_version_id::text || '/' || version FROM mcp_server_bindings WHERE id = '00000000-0000-0000-0000-000000000091'),
  '00000000-0000-0000-0000-000000000093/2', 'a newer binding version moves the current version of a binding and its number');
SELECT is((SELECT version FROM mcp_servers WHERE id = '00000000-0000-0000-0000-0000000000c1'), 2,
  'a binding version does not move the server''s number: the contract did not change');

-- Metadata is no version: a rename, a title and a description change what the server row holds, not the lock number.
UPDATE mcp_servers SET name = 'weather-renamed', title = 'Weather', description = 'now described' WHERE id = '00000000-0000-0000-0000-0000000000c1';
SELECT is((SELECT version FROM mcp_servers WHERE id = '00000000-0000-0000-0000-0000000000c1'), 2,
  'a rename, a title and a description do not move the lock number');
SELECT is((SELECT server_name FROM mcp_tools WHERE id = '00000000-0000-0000-0000-0000000000e1'), 'weather-renamed',
  'a rename of the server reaches the server_name of its tools');
UPDATE mcp_servers SET name = 'weather', title = NULL, description = NULL WHERE id = '00000000-0000-0000-0000-0000000000c1';

INSERT INTO mcp_tool_versions (id, mcp_tool_id, account_id, version, definition, definition_hash) VALUES
  ('00000000-0000-0000-0000-0000000000f3', '00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000b1', 2,
   '{"name": "forecast", "v": 2}', 'hash-3');
SELECT is((SELECT current_version_id::text || '/' || version FROM mcp_tools WHERE id = '00000000-0000-0000-0000-0000000000e1'),
  '00000000-0000-0000-0000-0000000000f3/2', 'a newer version moves the current version of a tool and its number');
UPDATE mcp_tools SET removed_at = now() WHERE id = '00000000-0000-0000-0000-0000000000e1';
SELECT isnt((SELECT removed_at FROM mcp_tools WHERE id = '00000000-0000-0000-0000-0000000000e1'), NULL,
  'a tool the server stopped offering is marked, not deleted');
UPDATE mcp_tools SET removed_at = NULL WHERE id = '00000000-0000-0000-0000-0000000000e1';

-- The catalog of the second server version holds the tool in its newest version; the first server version offered nothing.
INSERT INTO mcp_server_version_tools (account_id, server_version_id, tool_id, tool_version_id) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000d3', '00000000-0000-0000-0000-0000000000e1',
   '00000000-0000-0000-0000-0000000000f3');

-- A skill version allows the tool, and an agent version pins the second server version and takes the tool from its catalog.
INSERT INTO skills (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000a9', '00000000-0000-0000-0000-0000000000b1', 'greeter');
INSERT INTO skill_versions (id, skill_id, account_id, version, content) VALUES
  ('00000000-0000-0000-0000-0000000000aa', '00000000-0000-0000-0000-0000000000a9', '00000000-0000-0000-0000-0000000000b1', 1, 'Greet');
INSERT INTO skill_version_tools (account_id, skill_version_id, tool_id) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000aa', '00000000-0000-0000-0000-0000000000e1');
INSERT INTO ai_models (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000ab', '00000000-0000-0000-0000-0000000000b1', 'm');
INSERT INTO ai_model_versions (id, ai_model_id, account_id, version, provider, provider_model_id)
VALUES ('00000000-0000-0000-0000-0000000000ac', '00000000-0000-0000-0000-0000000000ab', '00000000-0000-0000-0000-0000000000b1', 1, 'openai', 'gpt-4.1');
INSERT INTO agents (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000ad', '00000000-0000-0000-0000-0000000000b1', 'support');
INSERT INTO agent_versions (id, agent_id, account_id, ai_model_version_id, version, is_working_draft, status)
VALUES ('00000000-0000-0000-0000-0000000000ae', '00000000-0000-0000-0000-0000000000ad',
        '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000ac', 0, true, 'draft');
INSERT INTO agent_version_servers (agent_version_id, account_id, server_id, server_version_id)
VALUES ('00000000-0000-0000-0000-0000000000ae', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000d3');
INSERT INTO agent_version_tools (agent_version_id, account_id, server_version_id, tool_id)
VALUES ('00000000-0000-0000-0000-0000000000ae', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000d3', '00000000-0000-0000-0000-0000000000e1');

-- The default binding of a server applies to every environment that has no binding of its own, with one credential.
INSERT INTO mcp_server_bindings (id, account_id, server_id, environment_id)
VALUES ('00000000-0000-0000-0000-000000000096', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000c1', NULL);
INSERT INTO mcp_server_binding_versions (id, account_id, binding_id, version, url, secret_ref) VALUES
  ('00000000-0000-0000-0000-000000000097', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000096', 1,
   'https://mcp.default.example.test/mcp', 'secret://mcp-bindings/00000000-0000-0000-0000-000000000096');
SELECT is(robotelos_mcp_resolve_binding('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 'dev'),
  '00000000-0000-0000-0000-000000000091'::uuid, 'the binding of an environment wins over the default binding');
SELECT is(robotelos_mcp_resolve_binding('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 'stg'),
  '00000000-0000-0000-0000-000000000096'::uuid, 'an environment without a binding of its own gets the default binding');
SELECT is(robotelos_mcp_resolve_binding('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 'prod'),
  '00000000-0000-0000-0000-000000000096'::uuid, 'and so does prod');
SELECT is(robotelos_mcp_resolve_binding('00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000b2', 'dev'), NULL,
  'a server with neither a binding of the environment nor a default has none');
SELECT is(robotelos_mcp_resolve_binding('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b2', 'dev'), NULL,
  'a binding of another account is never resolved');
SELECT throws_ok($$ INSERT INTO mcp_server_bindings (account_id, server_id, environment_id)
  VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000c1', NULL) $$,
  '23505', NULL, 'a server has one default binding');

-- Constraints (as the owner, so only the constraints speak) ---------------------------------------------

SELECT throws_ok($$ INSERT INTO mcp_servers (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', '-lead') $$,
  '23514', NULL, 'a server name starts with a letter or digit');
SELECT throws_ok($$ INSERT INTO mcp_servers (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', 'has space') $$,
  '23514', NULL, 'a server name has letters, digits, dots, underscores and hyphens');
SELECT throws_ok($$ INSERT INTO mcp_servers (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', repeat('n', 65)) $$,
  '23514', NULL, 'a server name has at most 64 characters');
SELECT throws_ok($$ INSERT INTO mcp_servers (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', 'weather') $$,
  '23505', NULL, 'a server name is unique within the account');
SELECT lives_ok($$ INSERT INTO mcp_servers (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b2', 'weather') $$,
  'another account may use the name');
SELECT throws_ok($$ INSERT INTO mcp_server_bindings (account_id, server_id, environment_id, status)
  SELECT account_id, '00000000-0000-0000-0000-0000000000c1', id, 'fine' FROM environments
   WHERE account_id = '00000000-0000-0000-0000-0000000000b1' AND environment_name = 'stg' $$,
  '23514', NULL, 'a binding status is unknown, healthy, degraded or unhealthy');
SELECT throws_ok($$ INSERT INTO mcp_server_bindings (account_id, server_id, environment_id, health_percentage)
  SELECT account_id, '00000000-0000-0000-0000-0000000000c1', id, 101 FROM environments
   WHERE account_id = '00000000-0000-0000-0000-0000000000b1' AND environment_name = 'stg' $$,
  '23514', NULL, 'a health percentage is 0 to 100');
SELECT throws_ok($$ INSERT INTO mcp_server_bindings (account_id, server_id, environment_id)
  SELECT account_id, '00000000-0000-0000-0000-0000000000c1', id FROM environments
   WHERE account_id = '00000000-0000-0000-0000-0000000000b1' AND environment_name = 'dev' $$,
  '23505', NULL, 'a server has one binding per environment');
SELECT throws_ok($$ INSERT INTO mcp_server_bindings (account_id, server_id, environment_id)
  SELECT '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000c1', id FROM environments
   WHERE account_id = '00000000-0000-0000-0000-0000000000b2' AND environment_name = 'stg' $$,
  '23503', NULL, 'a binding cannot use an environment of another account');
SELECT throws_ok(
  $$ INSERT INTO mcp_server_versions (server_id, account_id, version, transport_type)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 3, 'carrier-pigeon') $$,
  '23514', NULL, 'the transport is streamable_http or sse');
SELECT throws_ok(
  $$ INSERT INTO mcp_server_versions (server_id, account_id, version, auth_type)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 3, 'oauth2') $$,
  '23514', NULL, 'oauth2 is not an authentication type of this slice');
SELECT throws_ok(
  $$ INSERT INTO mcp_server_versions (server_id, account_id, version, auth_config)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 3, '[]') $$,
  '23514', NULL, 'the settings of the authentication are an object');
SELECT throws_ok(
  $$ INSERT INTO mcp_server_binding_versions (account_id, binding_id, version, url, secret_ref)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000091', 3, 'https://x.example.test', 'sk-live-a-real-key') $$,
  '23514', NULL, 'a value is refused where a reference belongs');
SELECT throws_ok(
  $$ INSERT INTO mcp_server_binding_versions (account_id, binding_id, version, url, secret_ref)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000091', 3, '', 'secret://mcp-bindings/x') $$,
  '23514', NULL, 'a binding version has an address');
SELECT throws_ok(
  $$ INSERT INTO mcp_server_binding_versions (account_id, binding_id, version, url, secret_ref)
     VALUES ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-000000000091', 3, 'https://x.example.test', 'secret://mcp-bindings/x') $$,
  '23503', NULL, 'a binding version cannot attach to a binding of another account');
SELECT throws_ok(
  $$ INSERT INTO mcp_server_version_tools (account_id, server_version_id, tool_id, tool_version_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000d3', '00000000-0000-0000-0000-0000000000e2', '00000000-0000-0000-0000-0000000000f2') $$,
  '23503', NULL, 'a catalog cannot hold a tool of another account');
SELECT throws_ok(
  $$ INSERT INTO mcp_server_version_tools (account_id, server_version_id, tool_id, tool_version_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000d3', '00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000f1') $$,
  '23505', NULL, 'a catalog holds a tool once');
SELECT throws_ok($$ UPDATE mcp_server_version_tools SET tool_version_id = '00000000-0000-0000-0000-0000000000f1' WHERE server_version_id = '00000000-0000-0000-0000-0000000000d3' $$,
  '55000', NULL, 'a catalog is never changed');
SELECT throws_ok(
  $$ INSERT INTO mcp_server_versions (server_id, account_id, version)
     VALUES ('00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000b1', 2) $$,
  '23503', NULL, 'a version cannot attach to a server of another account');
SELECT throws_ok($$ UPDATE mcp_servers SET current_version_id = '00000000-0000-0000-0000-0000000000d2' WHERE id = '00000000-0000-0000-0000-0000000000c1' $$,
  '23503', NULL, 'a server cannot point at a version of another account');
SELECT throws_ok(
  $$ INSERT INTO mcp_tools (account_id, server_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000c1', 'forecast') $$,
  '23505', NULL, 'a tool name is unique per server');
SELECT throws_ok(
  $$ INSERT INTO mcp_tools (account_id, server_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000c2', 'stolen') $$,
  '23503', NULL, 'a tool cannot attach to a server of another account');
SELECT throws_ok(
  $$ INSERT INTO mcp_tool_versions (mcp_tool_id, account_id, version, definition, definition_hash)
     VALUES ('00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000b1', 3, '{}', '') $$,
  '23514', NULL, 'a tool version has a definition hash');
SELECT throws_ok(
  $$ INSERT INTO mcp_server_health_checks (account_id, binding_id, status) VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000091', 'fine') $$,
  '23514', NULL, 'a health check says healthy or unhealthy');
SELECT throws_ok(
  $$ INSERT INTO skill_version_tools (account_id, skill_version_id, tool_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000aa', '00000000-0000-0000-0000-0000000000e2') $$,
  '23503', NULL, 'a skill version cannot allow a tool of another account');

-- Test calls: stored before they run, finished once ------------------------------------------------------

INSERT INTO mcp_tool_call_attempts (id, account_id, tool_id, tool_version_id, environment, requested_by, status, arguments) VALUES
  ('00000000-0000-0000-0000-0000000000b9', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000e1',
   '00000000-0000-0000-0000-0000000000f3', 'dev', '00000000-0000-0000-0000-0000000000a1', 'PENDING', '{"city": "Berlin"}');
SELECT throws_ok(
  $$ INSERT INTO mcp_tool_call_attempts (account_id, tool_id, environment, status) VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000e1', 'dev', 'MAYBE') $$,
  '23514', NULL, 'an attempt is PENDING, SUCCEEDED, FAILED or UNKNOWN, nothing else');
SELECT throws_ok(
  $$ INSERT INTO mcp_tool_call_attempts (account_id, tool_id, environment, status) VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000e2', 'dev', 'PENDING') $$,
  '23503', NULL, 'an attempt cannot name a tool of another account');
SELECT throws_ok($$ UPDATE mcp_tool_call_attempts SET status = 'PENDING', error = 'again' WHERE id = '00000000-0000-0000-0000-0000000000b9' $$,
  '55000', NULL, 'an attempt does not go back to pending');
SELECT throws_ok($$ UPDATE mcp_tool_call_attempts SET status = 'SUCCEEDED' WHERE id = '00000000-0000-0000-0000-0000000000b9' $$,
  '23514', NULL, 'a finished attempt says when it finished');
SELECT lives_ok($$ UPDATE mcp_tool_call_attempts SET status = 'UNKNOWN', error = 'timeout', finished_at = now() WHERE id = '00000000-0000-0000-0000-0000000000b9' $$,
  'a pending attempt becomes UNKNOWN when the answer is lost');
SELECT throws_ok($$ UPDATE mcp_tool_call_attempts SET status = 'SUCCEEDED', finished_at = now() WHERE id = '00000000-0000-0000-0000-0000000000b9' $$,
  '55000', NULL, 'a finished attempt is never rewritten: an unknown outcome does not become a success afterwards');

SELECT lives_ok($$ UPDATE mcp_tool_call_attempts SET tool_version_id = NULL WHERE id = '00000000-0000-0000-0000-0000000000b9' $$,
  'detaching a finished attempt from a tool version rewrites nothing it says (a deleted server does it)');

-- Immutability and what is pinned ------------------------------------------------------------------

SELECT throws_ok($$ UPDATE mcp_server_versions SET auth_type = 'api_key' WHERE id = '00000000-0000-0000-0000-0000000000d1' $$,
  '55000', NULL, 'a server version cannot be edited');
SELECT throws_ok($$ UPDATE mcp_server_binding_versions SET url = 'https://elsewhere.example.test' WHERE id = '00000000-0000-0000-0000-000000000092' $$,
  '55000', NULL, 'a binding version cannot be edited');
SELECT throws_ok($$ DELETE FROM mcp_server_binding_versions WHERE id = '00000000-0000-0000-0000-000000000093' $$,
  '55000', NULL, 'a binding version cannot be deleted while its binding and its server live');
SELECT throws_ok($$ DELETE FROM mcp_server_versions WHERE id = '00000000-0000-0000-0000-0000000000d3' $$,
  '55000', NULL, 'a server version cannot be deleted while its server lives');
SELECT throws_ok($$ UPDATE mcp_tool_versions SET title = 'edited' WHERE id = '00000000-0000-0000-0000-0000000000f1' $$,
  '55000', NULL, 'a tool version cannot be edited');
SELECT throws_ok($$ DELETE FROM mcp_tool_versions WHERE id = '00000000-0000-0000-0000-0000000000f3' $$,
  '55000', NULL, 'a tool version cannot be deleted while its server lives');
SELECT set_config('robotelos.deleting_mcp_server', '00000000-0000-0000-0000-0000000000c1', true);
SELECT throws_ok($$ DELETE FROM mcp_tool_versions WHERE mcp_tool_id = '00000000-0000-0000-0000-0000000000e1' $$,
  '23503', NULL, 'a tool version that an agent version pins cannot be deleted, even with its server going');
SELECT set_config('robotelos.deleting_mcp_server', '', true);
SELECT throws_ok($$ DELETE FROM mcp_tools WHERE id = '00000000-0000-0000-0000-0000000000e1' $$,
  '23503', NULL, 'a tool that a skill version allows cannot be deleted (RESTRICT)');

-- Grants (the table privileges the application role has) -----------------------------------------------------

DO $$
DECLARE
    r record;
BEGIN
    FOR r IN SELECT c.relname, c.relkind FROM pg_class c
              WHERE c.relnamespace = pg_my_temp_schema() AND c.relkind IN ('r', 'S')
    LOOP
        EXECUTE format('GRANT ALL ON %s %I TO robotelos_app',
                       CASE r.relkind WHEN 'S' THEN 'SEQUENCE' ELSE 'TABLE' END, r.relname);
    END LOOP;
END
$$;

-- As the application role -----------------------------------------------------------------------------------

SET LOCAL ROLE robotelos_app;

SELECT is_empty('SELECT 1 FROM mcp_servers', 'without an account the application sees no servers');
SELECT is_empty('SELECT 1 FROM mcp_tools', 'without an account the application sees no tools');

-- The owner of the account.
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b1', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a1', true);
SELECT results_eq('SELECT name::text FROM mcp_servers', $$ VALUES ('weather'::text) $$, 'an account sees only its own servers');
SELECT is((SELECT count(*)::int FROM mcp_tools), 1, 'an account sees only its own tools');
SELECT lives_ok(
  $$ INSERT INTO mcp_servers (id, account_id, name, created_by, updated_by)
     VALUES ('00000000-0000-0000-0000-0000000000c3', '00000000-0000-0000-0000-0000000000b1', 'maps',
             '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000a1') $$,
  'an owner creates a server');
SELECT lives_ok(
  $$ INSERT INTO mcp_server_versions (id, server_id, account_id, version)
     VALUES ('00000000-0000-0000-0000-0000000000d4', '00000000-0000-0000-0000-0000000000c3', '00000000-0000-0000-0000-0000000000b1', 1) $$,
  'an owner stores its version (and the trigger moves the pointer under the owner''s rights)');
SELECT is((SELECT current_version_id FROM mcp_servers WHERE id = '00000000-0000-0000-0000-0000000000c3'),
  '00000000-0000-0000-0000-0000000000d4'::uuid, 'the pointer moved');
SELECT throws_ok($$ INSERT INTO mcp_servers (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c4', '00000000-0000-0000-0000-0000000000b2', 'steal') $$,
  '42501', NULL, 'an account cannot write a server that belongs to another account');
SELECT throws_ok($$ UPDATE mcp_server_versions SET auth_type = 'api_key' WHERE id = '00000000-0000-0000-0000-0000000000d4' $$,
  '42501', NULL, 'the application has no update right on server versions');
SELECT throws_ok($$ UPDATE mcp_server_binding_versions SET url = 'x' WHERE id = '00000000-0000-0000-0000-000000000092' $$,
  '42501', NULL, 'the application has no update right on binding versions');
SELECT lives_ok(
  $$ INSERT INTO mcp_server_bindings (id, account_id, server_id, environment_id, created_by, updated_by)
     SELECT '00000000-0000-0000-0000-000000000094', account_id, '00000000-0000-0000-0000-0000000000c3', id,
            '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000a1' FROM environments
      WHERE account_id = '00000000-0000-0000-0000-0000000000b1' AND environment_name = 'stg' $$,
  'an owner binds a server in an environment');
SELECT lives_ok(
  $$ INSERT INTO mcp_server_binding_versions (id, account_id, binding_id, version, url, secret_ref)
     VALUES ('00000000-0000-0000-0000-000000000095', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000094', 1,
             'https://maps.stg.example.test/mcp', 'secret://mcp-bindings/00000000-0000-0000-0000-000000000094') $$,
  'and stores its first version, which moves the pointer under the owner''s rights');
SELECT is((SELECT current_version_id FROM mcp_server_bindings WHERE id = '00000000-0000-0000-0000-000000000094'),
  '00000000-0000-0000-0000-000000000095'::uuid, 'the binding pointer moved');
SELECT throws_ok($$ UPDATE mcp_tool_versions SET title = 'x' WHERE id = '00000000-0000-0000-0000-0000000000f1' $$,
  '42501', NULL, 'the application has no update right on tool versions');
SELECT lives_ok(
  $$ INSERT INTO mcp_tools (id, account_id, server_id, name) VALUES ('00000000-0000-0000-0000-0000000000e3', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000c3', 'route') $$,
  'an owner stores a tool');
SELECT lives_ok($$ INSERT INTO mcp_servers (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c9', '00000000-0000-0000-0000-0000000000b1', 'second') $$,
  'an owner creates a second server');
SELECT lives_ok(
  $$ INSERT INTO mcp_tools (id, account_id, server_id, name) VALUES ('00000000-0000-0000-0000-0000000000e4', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000c9', 'forecast') $$,
  'two servers of an account may offer a tool of the same name');
SELECT is((SELECT server_name FROM mcp_tools WHERE id = '00000000-0000-0000-0000-0000000000e4'), 'second',
  'a tool is stored with the name of its server');
SELECT lives_ok(
  $$ INSERT INTO mcp_server_health_checks (account_id, binding_id, binding_version_id, server_version_id, status, latency_ms, checked_by)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000091', '00000000-0000-0000-0000-000000000093',
             '00000000-0000-0000-0000-0000000000d3', 'healthy', 12, '00000000-0000-0000-0000-0000000000a1') $$,
  'an owner records a health check');
SELECT is((SELECT count(*)::int FROM mcp_tool_call_attempts), 1, 'an owner sees the test calls of its account');

-- A maintainer manages servers too.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a4', true);
SELECT lives_ok($$ INSERT INTO mcp_servers (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c5', '00000000-0000-0000-0000-0000000000b1', 'by-maintainer') $$,
  'a maintainer creates a server');

-- A reporter reads servers and tools, cannot write, and does not see what test calls were given and answered.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a3', true);
SELECT is((SELECT count(*)::int FROM mcp_servers), 4, 'a reporter reads the servers of its account');
SELECT is((SELECT count(*)::int FROM mcp_tools), 3, 'and its tools');
SELECT throws_ok($$ INSERT INTO mcp_servers (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c6', '00000000-0000-0000-0000-0000000000b1', 'nope') $$,
  '42501', NULL, 'a reporter cannot create a server');
SELECT throws_ok(
  $$ INSERT INTO mcp_server_versions (server_id, account_id, version) VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 9) $$,
  '42501', NULL, 'a reporter cannot store a server version');
SELECT throws_ok(
  $$ INSERT INTO mcp_server_binding_versions (account_id, binding_id, version, url, secret_ref)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000091', 9, 'https://x.example.test', 'secret://mcp-bindings/x') $$,
  '42501', NULL, 'a reporter cannot store a binding version');
SELECT is((SELECT count(*)::int FROM mcp_server_bindings), 3, 'a reporter reads the bindings of its account');
SELECT is(robotelos_mcp_resolve_binding('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 'stg'),
  '00000000-0000-0000-0000-000000000096'::uuid, 'a reporter resolves the binding of an environment');
SELECT is_empty($$ UPDATE mcp_server_bindings SET status = 'healthy' WHERE id = '00000000-0000-0000-0000-000000000091' RETURNING 1 $$,
  'a reporter''s update of a binding sees no row to change');
SELECT throws_ok(
  $$ INSERT INTO mcp_tools (account_id, server_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000c1', 'nope') $$,
  '42501', NULL, 'a reporter cannot store a tool');
SELECT is_empty($$ UPDATE mcp_servers SET description = 'renamed' WHERE id = '00000000-0000-0000-0000-0000000000c1' RETURNING 1 $$,
  'a reporter''s update sees no row to change');
SELECT is_empty($$ DELETE FROM mcp_servers WHERE id = '00000000-0000-0000-0000-0000000000c5' RETURNING 1 $$,
  'a reporter''s delete sees no row to remove');
SELECT is_empty('SELECT 1 FROM mcp_tool_call_attempts', 'a reporter does not see the arguments and results of test calls');
SELECT throws_ok(
  $$ INSERT INTO mcp_tool_call_attempts (account_id, tool_id, environment, status) VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000e1', 'dev', 'PENDING') $$,
  '42501', NULL, 'a reporter cannot run a tool');
SELECT throws_ok(
  $$ INSERT INTO mcp_server_health_checks (account_id, binding_id, status) VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000091', 'healthy') $$,
  '42501', NULL, 'a reporter cannot record a health check');
SELECT throws_ok(
  $$ INSERT INTO skill_version_tools (account_id, skill_version_id, tool_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000aa', '00000000-0000-0000-0000-0000000000e3') $$,
  '42501', NULL, 'a reporter cannot allow a tool to a skill version');

-- A developer manages servers and may run a tool.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a5', true);
SELECT lives_ok($$ INSERT INTO mcp_servers (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c7', '00000000-0000-0000-0000-0000000000b1', 'by-developer') $$,
  'a developer creates a server');
SELECT lives_ok(
  $$ INSERT INTO mcp_tool_call_attempts (id, account_id, tool_id, environment, status) VALUES ('00000000-0000-0000-0000-0000000000ba', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000e1', 'dev', 'PENDING') $$,
  'a developer stores a pending test call');
SELECT lives_ok($$ UPDATE mcp_tool_call_attempts SET status = 'SUCCEEDED', finished_at = now() WHERE id = '00000000-0000-0000-0000-0000000000ba' $$,
  'and finishes it');
SELECT lives_ok(
  $$ INSERT INTO skill_version_tools (account_id, skill_version_id, tool_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000aa', '00000000-0000-0000-0000-0000000000e3') $$,
  'and allows another tool to a skill version');

-- A user who is not a member of the account can write nothing, with the account named.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a6', true);
SELECT throws_ok($$ INSERT INTO mcp_servers (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c8', '00000000-0000-0000-0000-0000000000b1', 'nope') $$,
  '42501', NULL, 'a user who is no member cannot create a server');
SELECT is_empty($$ DELETE FROM mcp_servers WHERE id = '00000000-0000-0000-0000-0000000000c1' RETURNING 1 $$,
  'a user who is no member cannot delete one');

-- Deleting: only with the permission, only for the named server, and not what a skill or an agent version uses.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a3', true);
SELECT set_config('robotelos.deleting_mcp_server', '00000000-0000-0000-0000-0000000000c3', true);
SELECT is_empty($$ DELETE FROM mcp_server_versions WHERE server_id = '00000000-0000-0000-0000-0000000000c3' RETURNING 1 $$,
  'a reporter cannot delete versions, whatever the transaction says');
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a1', true);
SELECT throws_ok($$ DELETE FROM mcp_tools WHERE id = '00000000-0000-0000-0000-0000000000e3' $$,
  '23503', NULL, 'a tool that a skill version allows cannot be deleted, even by an owner');
SELECT set_config('robotelos.deleting_mcp_server', '', true);

-- A binding is removed with its versions, once the service has named it.
SELECT throws_ok($$ DELETE FROM mcp_server_binding_versions WHERE binding_id = '00000000-0000-0000-0000-000000000094' $$,
  '55000', NULL, 'the versions of a binding are not deleted before the binding is named');
SELECT set_config('robotelos.deleting_mcp_binding', '00000000-0000-0000-0000-000000000094', true);
SELECT lives_ok($$ DELETE FROM mcp_server_binding_versions WHERE binding_id = '00000000-0000-0000-0000-000000000094' $$,
  'the versions of the named binding are deleted');
SELECT lives_ok($$ DELETE FROM mcp_server_bindings WHERE id = '00000000-0000-0000-0000-000000000094' $$,
  'and then the binding');
SELECT set_config('robotelos.deleting_mcp_binding', '', true);

-- Account two sees nothing of account one.
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b2', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a2', true);
SELECT is((SELECT count(*)::int FROM mcp_servers), 2, 'account two sees only its own servers');
SELECT is((SELECT count(*)::int FROM mcp_tool_call_attempts), 0, 'and none of the test calls of account one');
SELECT is_empty($$ DELETE FROM mcp_servers WHERE id = '00000000-0000-0000-0000-0000000000c1' RETURNING 1 $$,
  'an owner of account two cannot delete a server of account one');

SELECT set_config('robotelos.account_id', '', true);
SELECT is_empty('SELECT 1 FROM mcp_servers', 'an empty account setting matches nothing (fail closed)');

SELECT * FROM finish();
ROLLBACK;
