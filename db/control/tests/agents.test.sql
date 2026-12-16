-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: agents, their drafts, versions, links and releases on the control chain (migration 20261118370000).
--
-- What these tests pin down, as the application role would experience it:
--   * what the UI's data model added to agents (scope and owner), and the new pins on MCP servers,
--   * every table below an agent carries forced row level security with one policy per command; the catch-all
--     account_isolation is gone, because permissive policies are OR-ed and would void the rest,
--   * a personal agent, and with it its draft, versions, links and releases, is seen and changed by its owner only,
--   * only roles that hold the permissions of the command write, and only in their own account: agents.create,
--     agents.update, versions.publish, and agents.delete for removing an agent (owners and maintainers),
--   * a team agent pins team prompts and skills only; a personal agent pins team ones and its owner's own,
--   * an agent version pins one version of each MCP server and takes its tools from that version's catalog,
--   * the scope of an agent never changes, a published version and its release go only with their agent.

BEGIN;

SELECT plan(104);

-- Structure --------------------------------------------------------------------------------------

SELECT has_column('agents', c) FROM unnest(ARRAY['scope', 'owner_user_id', 'category', 'version']) AS c;
SELECT has_table('agent_version_servers');
SELECT has_table('agent_create_command_receipts');
SELECT has_column('agent_create_command_receipts', c) FROM unnest(ARRAY['account_id', 'subject_user_id', 'command_id', 'payload_digest', 'agent_id']) AS c;
SELECT has_column('agent_version_servers', c) FROM unnest(ARRAY['agent_version_id', 'server_id', 'server_version_id']) AS c;
SELECT has_column('agent_version_tools', c) FROM unnest(ARRAY['agent_version_id', 'server_version_id', 'tool_id']) AS c;
SELECT hasnt_column('agent_version_tools', 'mcp_tool_version_id', 'a tool is no longer pinned by its version');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname IN ('agents', 'agent_versions', 'agent_version_prompts', 'agent_version_skills', 'agent_version_servers',
                          'agent_version_tools', 'agent_version_agents', 'agent_releases', 'agent_create_command_receipts')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on every table of an agent'
);
SELECT policies_are('agents', ARRAY['control_all', 'agents_select', 'agents_insert', 'agents_update', 'agents_delete'],
  'agents has one policy per command and no catch-all');
SELECT policies_are('agent_versions', ARRAY['control_all', 'agent_versions_select', 'agent_versions_insert', 'agent_versions_update', 'agent_versions_delete'],
  'agent_versions has one policy per command and no catch-all');
SELECT policies_are('agent_version_servers', ARRAY['control_all', 'agent_version_servers_select', 'agent_version_servers_insert', 'agent_version_servers_delete', 'control_read'],
  'agent_version_servers has no update policy: a pin is replaced, not edited');
SELECT policies_are('agent_version_tools', ARRAY['control_all', 'agent_version_tools_select', 'agent_version_tools_insert', 'agent_version_tools_delete'],
  'agent_version_tools has no update policy');
SELECT policies_are('agent_releases', ARRAY['control_all', 'fleet_granted', 'agent_releases_select', 'agent_releases_insert', 'agent_releases_delete'],
  'agent_releases has no update policy: a release holds still');
SELECT policies_are('agent_create_command_receipts', ARRAY['agent_create_command_receipts_select', 'agent_create_command_receipts_insert'],
  'create receipts are scoped to the authenticated subject and are insert-only');

-- Permissions as data ----------------------------------------------------------------------------

SELECT is((SELECT count(*)::int FROM role_permissions WHERE permission = 'agents.delete'), 0,
  'the permission agents.delete is gone: whoever may update an agent may delete it');
SELECT is((SELECT array_agg(role ORDER BY role) FROM role_permissions WHERE permission = 'agents.create'),
  ARRAY['developer', 'maintainer', 'owner']::varchar[], 'owners, maintainers and developers create agents');

-- Test data, written as the table owner ---------------------------------------------------------------

INSERT INTO robotelos_users (user_id, email) VALUES
  ('00000000-0000-0000-0000-0000000000a1', 'owner1@example.test'),
  ('00000000-0000-0000-0000-0000000000a2', 'owner2@example.test'),
  ('00000000-0000-0000-0000-0000000000a3', 'reporter1@example.test'),
  ('00000000-0000-0000-0000-0000000000a4', 'maintainer1@example.test'),
  ('00000000-0000-0000-0000-0000000000a5', 'developer1@example.test'),
  ('00000000-0000-0000-0000-0000000000a7', 'developer2@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'One', 'one'),
  ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000a2', 'Two', 'two');
INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES
  ('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000b1', 'owner'),
  ('00000000-0000-0000-0000-0000000000a3', '00000000-0000-0000-0000-0000000000b1', 'reporter'),
  ('00000000-0000-0000-0000-0000000000a4', '00000000-0000-0000-0000-0000000000b1', 'maintainer'),
  ('00000000-0000-0000-0000-0000000000a5', '00000000-0000-0000-0000-0000000000b1', 'developer'),
  ('00000000-0000-0000-0000-0000000000a7', '00000000-0000-0000-0000-0000000000b1', 'developer'),
  ('00000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-0000000000b2', 'owner');

-- A model, prompts and skills: a team one of each, and a personal one of developer one and of developer two.
INSERT INTO ai_models (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000b1', 'm');
INSERT INTO ai_model_versions (id, ai_model_id, account_id, version, provider, provider_model_id)
VALUES ('00000000-0000-0000-0000-0000000000e2', '00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000b1', 1, 'openai', 'gpt-4.1');
INSERT INTO prompts (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 'team-prompt');
INSERT INTO prompts (id, account_id, name, scope, owner_user_id) VALUES
  ('00000000-0000-0000-0000-0000000000c3', '00000000-0000-0000-0000-0000000000b1', 'mine', 'personal', '00000000-0000-0000-0000-0000000000a5'),
  ('00000000-0000-0000-0000-0000000000c8', '00000000-0000-0000-0000-0000000000b1', 'theirs', 'personal', '00000000-0000-0000-0000-0000000000a7');
INSERT INTO prompt_versions (id, prompt_id, account_id, version, content) VALUES
  ('00000000-0000-0000-0000-0000000000d1', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 1, 'team'),
  ('00000000-0000-0000-0000-0000000000d3', '00000000-0000-0000-0000-0000000000c3', '00000000-0000-0000-0000-0000000000b1', 1, 'mine'),
  ('00000000-0000-0000-0000-0000000000d8', '00000000-0000-0000-0000-0000000000c8', '00000000-0000-0000-0000-0000000000b1', 1, 'theirs');
INSERT INTO skills (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000a9', '00000000-0000-0000-0000-0000000000b1', 'team-skill');
INSERT INTO skills (id, account_id, name, scope, owner_user_id) VALUES
  ('00000000-0000-0000-0000-0000000000aa', '00000000-0000-0000-0000-0000000000b1', 'my-skill', 'personal', '00000000-0000-0000-0000-0000000000a5');
INSERT INTO skill_versions (id, skill_id, account_id, version, content) VALUES
  ('00000000-0000-0000-0000-0000000000ab', '00000000-0000-0000-0000-0000000000a9', '00000000-0000-0000-0000-0000000000b1', 1, 'team skill'),
  ('00000000-0000-0000-0000-0000000000ac', '00000000-0000-0000-0000-0000000000aa', '00000000-0000-0000-0000-0000000000b1', 1, 'my skill');

-- An MCP server with two versions: the first offers nothing, the second two tools. A second server is archived.
INSERT INTO mcp_servers (id, account_id, name) VALUES
  ('00000000-0000-0000-0000-000000000051', '00000000-0000-0000-0000-0000000000b1', 'weather'),
  ('00000000-0000-0000-0000-000000000052', '00000000-0000-0000-0000-0000000000b1', 'old-server');
INSERT INTO mcp_server_versions (id, server_id, account_id, version) VALUES
  ('00000000-0000-0000-0000-000000000061', '00000000-0000-0000-0000-000000000051', '00000000-0000-0000-0000-0000000000b1', 1),
  ('00000000-0000-0000-0000-000000000062', '00000000-0000-0000-0000-000000000051', '00000000-0000-0000-0000-0000000000b1', 2),
  ('00000000-0000-0000-0000-000000000063', '00000000-0000-0000-0000-000000000052', '00000000-0000-0000-0000-0000000000b1', 1);
UPDATE mcp_servers SET archived_at = now() WHERE id = '00000000-0000-0000-0000-000000000052';
INSERT INTO mcp_tools (id, account_id, server_id, name) VALUES
  ('00000000-0000-0000-0000-000000000071', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000051', 'forecast'),
  ('00000000-0000-0000-0000-000000000072', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000051', 'alert'),
  ('00000000-0000-0000-0000-000000000073', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000052', 'legacy');
INSERT INTO mcp_tool_versions (id, mcp_tool_id, account_id, version, definition, definition_hash) VALUES
  ('00000000-0000-0000-0000-000000000081', '00000000-0000-0000-0000-000000000071', '00000000-0000-0000-0000-0000000000b1', 1, '{"name": "forecast"}', 'h1'),
  ('00000000-0000-0000-0000-000000000082', '00000000-0000-0000-0000-000000000072', '00000000-0000-0000-0000-0000000000b1', 1, '{"name": "alert"}', 'h2'),
  ('00000000-0000-0000-0000-000000000083', '00000000-0000-0000-0000-000000000073', '00000000-0000-0000-0000-0000000000b1', 1, '{"name": "legacy"}', 'h3');
INSERT INTO mcp_server_version_tools (account_id, server_version_id, tool_id, tool_version_id) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000062', '00000000-0000-0000-0000-000000000071', '00000000-0000-0000-0000-000000000081'),
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000062', '00000000-0000-0000-0000-000000000072', '00000000-0000-0000-0000-000000000082'),
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000063', '00000000-0000-0000-0000-000000000073', '00000000-0000-0000-0000-000000000083');

-- Agents: a team agent, a personal agent of developer one and one of developer two; each with its working draft.
INSERT INTO agents (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000b1', 'support');
INSERT INTO agents (id, account_id, name, scope, owner_user_id) VALUES
  ('00000000-0000-0000-0000-0000000000f3', '00000000-0000-0000-0000-0000000000b1', 'mine', 'personal', '00000000-0000-0000-0000-0000000000a5'),
  ('00000000-0000-0000-0000-0000000000f5', '00000000-0000-0000-0000-0000000000b1', 'theirs', 'personal', '00000000-0000-0000-0000-0000000000a7');
INSERT INTO agent_versions (id, agent_id, account_id, ai_model_version_id, prompt_version_id, version, is_working_draft, status) VALUES
  ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000e2', '00000000-0000-0000-0000-0000000000d1', 0, true, 'draft'),
  ('00000000-0000-0000-0000-0000000000f4', '00000000-0000-0000-0000-0000000000f3', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000e2', '00000000-0000-0000-0000-0000000000d3', 0, true, 'draft'),
  ('00000000-0000-0000-0000-0000000000f6', '00000000-0000-0000-0000-0000000000f5', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000e2', '00000000-0000-0000-0000-0000000000d8', 0, true, 'draft');

SELECT is((SELECT scope || '/' || coalesce(owner_user_id::text, '-') FROM agents WHERE id = '00000000-0000-0000-0000-0000000000f1'),
  'team/-', 'an agent is a team agent unless it says otherwise');

-- Constraints (as the owner of the tables, so only the constraints speak) -----------------------------

SELECT throws_ok(
  $$ INSERT INTO agents (account_id, name, scope) VALUES ('00000000-0000-0000-0000-0000000000b1', 'no-owner', 'personal') $$,
  '23514', NULL, 'a personal agent has an owner');
SELECT throws_ok(
  $$ INSERT INTO agents (account_id, name, owner_user_id) VALUES ('00000000-0000-0000-0000-0000000000b1', 'owned-team', '00000000-0000-0000-0000-0000000000a5') $$,
  '23514', NULL, 'a team agent has no owner');
SELECT throws_ok(
  $$ INSERT INTO agents (account_id, name, scope, owner_user_id) VALUES ('00000000-0000-0000-0000-0000000000b1', 'mine', 'personal', '00000000-0000-0000-0000-0000000000a7') $$,
  '23505', NULL, 'one name over team and personal agents: another member cannot take the name');
SELECT throws_ok(
  $$ INSERT INTO agents (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', 'support') $$,
  '23505', NULL, 'a team agent name is unique within the account');
SELECT lives_ok(
  $$ INSERT INTO agents (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b2', 'support') $$,
  'another account may use the name');
SELECT throws_ok(
  $$ INSERT INTO agents (account_id, name, category) VALUES ('00000000-0000-0000-0000-0000000000b1', 'long-category', repeat('x', 65)) $$,
  '23514', NULL, 'a category has at most 64 characters');
SELECT throws_ok(
  $$ UPDATE agents SET scope = 'personal', owner_user_id = '00000000-0000-0000-0000-0000000000a5' WHERE id = '00000000-0000-0000-0000-0000000000f1' $$,
  '55000', NULL, 'the scope of an agent never changes: a team agent does not become personal');
SELECT throws_ok(
  $$ UPDATE agents SET scope = 'team', owner_user_id = NULL WHERE id = '00000000-0000-0000-0000-0000000000f3' $$,
  '55000', NULL, 'and a personal agent is not shared');
SELECT throws_ok(
  $$ UPDATE agents SET owner_user_id = '00000000-0000-0000-0000-0000000000a4' WHERE id = '00000000-0000-0000-0000-0000000000f3' $$,
  '55000', NULL, 'and is not handed to another owner');

-- What an agent may pin: the scope rule ----------------------------------------------------------------

SELECT throws_ok(
  $$ UPDATE agent_versions SET prompt_version_id = '00000000-0000-0000-0000-0000000000d3' WHERE id = '00000000-0000-0000-0000-0000000000f2' $$,
  '23514', NULL, 'a team agent cannot pin a personal prompt');
SELECT throws_ok(
  $$ UPDATE agent_versions SET personality_prompt_version_id = '00000000-0000-0000-0000-0000000000d3' WHERE id = '00000000-0000-0000-0000-0000000000f2' $$,
  '23514', NULL, 'nor a personal personality');
SELECT throws_ok(
  $$ UPDATE agent_versions SET prompt_version_id = '00000000-0000-0000-0000-0000000000d8' WHERE id = '00000000-0000-0000-0000-0000000000f4' $$,
  '23514', NULL, 'a personal agent cannot pin the personal prompt of another member');
SELECT lives_ok(
  $$ UPDATE agent_versions SET prompt_version_id = '00000000-0000-0000-0000-0000000000d1' WHERE id = '00000000-0000-0000-0000-0000000000f4' $$,
  'a personal agent pins a team prompt');
SELECT lives_ok(
  $$ UPDATE agent_versions SET prompt_version_id = '00000000-0000-0000-0000-0000000000d3' WHERE id = '00000000-0000-0000-0000-0000000000f4' $$,
  'and its owner''s own personal prompt');
SELECT throws_ok(
  $$ INSERT INTO agent_version_skills (agent_version_id, skill_version_id, account_id)
     VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000ac', '00000000-0000-0000-0000-0000000000b1') $$,
  '23514', NULL, 'a team agent cannot pin a personal skill');
SELECT throws_ok(
  $$ INSERT INTO agent_version_skills (agent_version_id, skill_version_id, account_id)
     VALUES ('00000000-0000-0000-0000-0000000000f6', '00000000-0000-0000-0000-0000000000ac', '00000000-0000-0000-0000-0000000000b1') $$,
  '23514', NULL, 'a personal agent cannot pin the personal skill of another member');
SELECT lives_ok(
  $$ INSERT INTO agent_version_skills (agent_version_id, skill_version_id, account_id)
     VALUES ('00000000-0000-0000-0000-0000000000f4', '00000000-0000-0000-0000-0000000000ac', '00000000-0000-0000-0000-0000000000b1') $$,
  'a personal agent pins its owner''s own skill');
SELECT lives_ok(
  $$ INSERT INTO agent_version_skills (agent_version_id, skill_version_id, account_id)
     VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000ab', '00000000-0000-0000-0000-0000000000b1') $$,
  'a team agent pins a team skill');

-- The pins on MCP servers --------------------------------------------------------------------------------

SELECT throws_ok(
  $$ INSERT INTO agent_version_servers (agent_version_id, account_id, server_id, server_version_id)
     VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000051', '00000000-0000-0000-0000-000000000063') $$,
  '23503', NULL, 'a pin names a version of its own server');
SELECT throws_ok(
  $$ INSERT INTO agent_version_servers (agent_version_id, account_id, server_id, server_version_id)
     VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000052', '00000000-0000-0000-0000-000000000063') $$,
  '23514', NULL, 'an archived server is not pinned any more');
SELECT lives_ok(
  $$ INSERT INTO agent_version_servers (agent_version_id, account_id, server_id, server_version_id)
     VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000051', '00000000-0000-0000-0000-000000000061') $$,
  'an agent version pins the first version of a server');
SELECT throws_ok(
  $$ INSERT INTO agent_version_servers (agent_version_id, account_id, server_id, server_version_id)
     VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000051', '00000000-0000-0000-0000-000000000062') $$,
  '23505', NULL, 'and only one version of it');
SELECT throws_ok(
  $$ INSERT INTO agent_version_tools (agent_version_id, account_id, server_version_id, tool_id)
     VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000061', '00000000-0000-0000-0000-000000000071') $$,
  '23503', NULL, 'a tool must be in the catalog of the pinned server version: the first version offers nothing');
SELECT throws_ok(
  $$ INSERT INTO agent_version_tools (agent_version_id, account_id, server_version_id, tool_id)
     VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000062', '00000000-0000-0000-0000-000000000071') $$,
  '23503', NULL, 'a tool of a server version the agent version does not pin is refused');
DELETE FROM agent_version_servers WHERE agent_version_id = '00000000-0000-0000-0000-0000000000f2';
INSERT INTO agent_version_servers (agent_version_id, account_id, server_id, server_version_id)
VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000051', '00000000-0000-0000-0000-000000000062');
SELECT lives_ok(
  $$ INSERT INTO agent_version_tools (agent_version_id, account_id, server_version_id, tool_id)
     VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000062', '00000000-0000-0000-0000-000000000071') $$,
  'a tool of the catalog of the pinned server version is used');
DELETE FROM agent_version_servers WHERE agent_version_id = '00000000-0000-0000-0000-0000000000f2';
SELECT is((SELECT count(*)::int FROM agent_version_tools WHERE agent_version_id = '00000000-0000-0000-0000-0000000000f2'), 0,
  'removing a pin removes the tools taken from it');
INSERT INTO agent_version_servers (agent_version_id, account_id, server_id, server_version_id)
VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000051', '00000000-0000-0000-0000-000000000062');
INSERT INTO agent_version_tools (agent_version_id, account_id, server_version_id, tool_id)
VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000062', '00000000-0000-0000-0000-000000000071');
SELECT throws_ok(
  $$ DELETE FROM mcp_server_versions WHERE id = '00000000-0000-0000-0000-000000000062' $$,
  '55000', NULL, 'a server version is immutable');
SELECT is((SELECT draft_revision FROM agent_versions WHERE id = '00000000-0000-0000-0000-0000000000f2') > 0, true,
  'changing the pins counts as a change of the draft');

-- A published version holds its links and goes only with its agent ---------------------------------------------------

INSERT INTO agent_versions (id, agent_id, account_id, ai_model_version_id, prompt_version_id, version, status)
VALUES ('00000000-0000-0000-0000-0000000000f7', '00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000b1',
        '00000000-0000-0000-0000-0000000000e2', '00000000-0000-0000-0000-0000000000d1', 1, 'published');
INSERT INTO agent_version_servers (agent_version_id, account_id, server_id, server_version_id)
VALUES ('00000000-0000-0000-0000-0000000000f7', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000051', '00000000-0000-0000-0000-000000000062');
INSERT INTO agent_releases (id, account_id, agent_id, agent_version_id, version, digest, schema_version, artifact)
VALUES ('00000000-0000-0000-0000-0000000000f8', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f1',
        '00000000-0000-0000-0000-0000000000f7', 1, 'sha256:' || repeat('a', 64), 3, '{}');
SELECT throws_ok(
  $$ INSERT INTO agent_version_tools (agent_version_id, account_id, server_version_id, tool_id)
     VALUES ('00000000-0000-0000-0000-0000000000f7', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000062', '00000000-0000-0000-0000-000000000072') $$,
  '55000', NULL, 'the links of a published version cannot change');
SELECT throws_ok($$ DELETE FROM agent_versions WHERE id = '00000000-0000-0000-0000-0000000000f7' $$,
  '55000', NULL, 'a published version cannot be deleted on its own');
SELECT throws_ok($$ DELETE FROM agent_releases WHERE id = '00000000-0000-0000-0000-0000000000f8' $$,
  '55000', NULL, 'nor can its release');
SELECT set_config('robotelos.deleting_mcp_server', '00000000-0000-0000-0000-000000000051', true);
SELECT throws_ok($$ DELETE FROM mcp_server_versions WHERE id = '00000000-0000-0000-0000-000000000062' $$,
  '23001', NULL, 'a server version that an agent version pins cannot be deleted, even with its server going');
SELECT set_config('robotelos.deleting_mcp_server', '', true);

-- Grants (the table privileges the application role has) -----------------------------------------------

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

-- As the application role -------------------------------------------------------------------------------

SET LOCAL ROLE robotelos_app;

SELECT is_empty('SELECT 1 FROM agents', 'without an account the application sees no agents');
SELECT is_empty('SELECT 1 FROM agent_versions', 'and no versions');

-- The owner of the account: the team agent with all that hangs on it, no personal agent of a member.
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b1', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a1', true);
SELECT is((SELECT count(*)::int FROM agents), 1, 'an owner sees the one team agent and no personal agent');
SELECT is((SELECT count(*)::int FROM agent_versions), 2, 'and its draft and its version only');
SELECT is_empty($$ SELECT 1 FROM agent_versions WHERE agent_id IN ('00000000-0000-0000-0000-0000000000f3', '00000000-0000-0000-0000-0000000000f5') $$,
  'the drafts of personal agents are invisible to another member');
SELECT is_empty($$ SELECT 1 FROM agent_version_skills WHERE agent_version_id = '00000000-0000-0000-0000-0000000000f4' $$,
  'and so are their links');
SELECT is_empty($$ UPDATE agents SET description = 'peek' WHERE id = '00000000-0000-0000-0000-0000000000f3' RETURNING 1 $$,
  'an owner cannot change a member''s personal agent: there is no row to change');
SELECT is_empty($$ DELETE FROM agents WHERE id = '00000000-0000-0000-0000-0000000000f3' RETURNING 1 $$,
  'and cannot delete it');
SELECT throws_ok(
  $$ INSERT INTO agent_versions (agent_id, account_id, ai_model_version_id, version, is_working_draft, status)
     VALUES ('00000000-0000-0000-0000-0000000000f3', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000e2', 7, false, 'published') $$,
  '42501', NULL, 'a version cannot be added to an agent that the writer cannot see');

-- Developer one: the team agent and the own personal agent; creates and edits, publishes, does not delete.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a5', true);
SELECT is((SELECT count(*)::int FROM agents), 2, 'a developer sees the team agent and its own personal agent');
SELECT is((SELECT count(*)::int FROM agents WHERE name = 'theirs'), 0, 'and not the personal agent of the other developer');
SELECT is((SELECT count(*)::int FROM agent_version_skills WHERE agent_version_id = '00000000-0000-0000-0000-0000000000f4'), 1,
  'the links of its own personal agent are visible');
SELECT lives_ok(
  $$ INSERT INTO agents (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000f9', '00000000-0000-0000-0000-0000000000b1', 'by-developer') $$,
  'a developer creates a team agent (agents.create)');
SELECT lives_ok(
  $$ INSERT INTO agents (id, account_id, name, scope, owner_user_id)
     VALUES ('00000000-0000-0000-0000-0000000000fa', '00000000-0000-0000-0000-0000000000b1', 'dev-personal', 'personal', '00000000-0000-0000-0000-0000000000a5') $$,
  'and a personal agent of its own');
SELECT lives_ok(
  $$ INSERT INTO agent_create_command_receipts (account_id, subject_user_id, command_id, payload_digest, agent_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a5',
             '00000000-0000-0000-0000-000000000101', 'sha256:' || repeat('a', 64), '00000000-0000-0000-0000-0000000000f9') $$,
  'a developer records a create receipt');
SELECT is((SELECT count(*)::int FROM agent_create_command_receipts), 1, 'and can read its own receipt');
SELECT throws_ok(
  $$ INSERT INTO agents (account_id, name, scope, owner_user_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'for-another', 'personal', '00000000-0000-0000-0000-0000000000a7') $$,
  '42501', NULL, 'but not a personal agent for another member');
SELECT lives_ok(
  $$ INSERT INTO agent_versions (id, agent_id, account_id, ai_model_version_id, version, is_working_draft, status)
     VALUES ('00000000-0000-0000-0000-0000000000fb', '00000000-0000-0000-0000-0000000000f9', '00000000-0000-0000-0000-0000000000b1',
             '00000000-0000-0000-0000-0000000000e2', 0, true, 'draft') $$,
  'a developer writes the draft of its agent');
SELECT lives_ok(
  $$ UPDATE agent_versions SET temperature = 0.5 WHERE id = '00000000-0000-0000-0000-0000000000fb' $$,
  'and edits it (agents.update)');
SELECT lives_ok(
  $$ UPDATE agents SET description = 'edited', updated_at = now() WHERE id = '00000000-0000-0000-0000-0000000000f9' $$,
  'and the record of the agent');
SELECT throws_ok($$ DELETE FROM agents WHERE id = '00000000-0000-0000-0000-0000000000f9' $$, '23001', NULL,
  'a developer may delete an agent (agents.update), but its draft version holds it until the versions go with it');
SELECT is_empty($$ DELETE FROM agent_releases WHERE id = '00000000-0000-0000-0000-0000000000f8' RETURNING 1 $$,
  'nor a release');
SELECT throws_ok(
  $$ INSERT INTO agent_releases (account_id, agent_id, agent_version_id, version, digest, schema_version, artifact)
     VALUES ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000f7', 2, 'sha256:' || repeat('b', 64), 3, '{}') $$,
  '42501', NULL, 'a release cannot be written for another account');
SELECT throws_ok($$ UPDATE agent_releases SET version = 9 $$, '42501', NULL, 'the application has no update right on releases');
SELECT is_empty($$ UPDATE agent_version_tools SET tool_id = tool_id RETURNING 1 $$, 'no policy lets a tool pin be updated: there is no row to change');

-- The other developer: sees the team agent, not the first developer's personal agent.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a7', true);
SELECT is_empty('SELECT 1 FROM agent_create_command_receipts', 'another subject cannot read the developer''s create receipt');
SELECT is((SELECT count(*)::int FROM agents WHERE name IN ('mine', 'dev-personal')), 0, 'another developer sees no personal agent of the first');
SELECT is((SELECT count(*)::int FROM agents WHERE name = 'theirs'), 1, 'but its own');
SELECT is_empty($$ SELECT 1 FROM agent_versions WHERE agent_id = '00000000-0000-0000-0000-0000000000f3' $$,
  'and none of the versions of the first one''s agent');

-- A maintainer deletes an agent, with its draft, versions and release.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a4', true);
SELECT set_config('robotelos.deleting_agent', '00000000-0000-0000-0000-0000000000f1', true);
SELECT lives_ok($$ DELETE FROM agent_releases WHERE agent_id = '00000000-0000-0000-0000-0000000000f1' $$,
  'a maintainer removes the release of an agent that is being deleted');
SELECT lives_ok($$ DELETE FROM agent_versions WHERE agent_id = '00000000-0000-0000-0000-0000000000f1' $$,
  'and its versions, the draft and the published one, with their links');
SELECT lives_ok($$ DELETE FROM agents WHERE id = '00000000-0000-0000-0000-0000000000f1' $$, 'and the agent');
SELECT is((SELECT count(*)::int FROM agents WHERE id = '00000000-0000-0000-0000-0000000000f1'), 0, 'it is gone');
SELECT set_config('robotelos.deleting_agent', '', true);
SELECT is((SELECT count(*)::int FROM agent_version_tools), 0, 'the tool pins went with the versions');
SELECT is((SELECT count(*)::int FROM agent_version_servers), 0, 'and the server pins');

-- A reporter reads and cannot write.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a3', true);
SELECT is((SELECT count(*)::int FROM agents), 1, 'a reporter reads the team agents of its account and no personal agent');
SELECT throws_ok(
  $$ INSERT INTO agents (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', 'nope') $$,
  '42501', NULL, 'a reporter cannot create an agent');
SELECT is_empty($$ UPDATE agents SET description = 'x' WHERE id = '00000000-0000-0000-0000-0000000000f9' RETURNING 1 $$,
  'a reporter''s update sees no row to change');
SELECT is_empty($$ DELETE FROM agent_versions WHERE id = '00000000-0000-0000-0000-0000000000fb' RETURNING 1 $$,
  'a reporter''s delete sees no row to remove');
SELECT throws_ok(
  $$ INSERT INTO agent_version_servers (agent_version_id, account_id, server_id, server_version_id)
     VALUES ('00000000-0000-0000-0000-0000000000fb', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000051', '00000000-0000-0000-0000-000000000062') $$,
  '42501', NULL, 'a reporter cannot pin a server');

-- Another account sees none of it.
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b2', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a2', true);
SELECT is_empty('SELECT 1 FROM agent_create_command_receipts', 'another account cannot read a create receipt');
SELECT is((SELECT count(*)::int FROM agents WHERE account_id = '00000000-0000-0000-0000-0000000000b1'), 0, 'another account sees none of the agents');
SELECT is((SELECT count(*)::int FROM agent_versions), 0, 'nor their versions');
SELECT throws_ok(
  $$ INSERT INTO agents (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', 'steal') $$,
  '42501', NULL, 'an account cannot write an agent that belongs to another account');

RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
