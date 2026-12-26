-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the capabilities of an agent version (migration 20261226100000, ADR 0058). The column is a list or nothing, it
-- moves the revision of the draft, and a published version keeps it: the guard of agent_versions covers it.

BEGIN;

SELECT plan(7);

SELECT has_column('agent_versions', 'capabilities');
SELECT col_type_is('agent_versions', 'capabilities', 'jsonb');

INSERT INTO robotelos_users (user_id, email) VALUES ('00000000-0000-0000-0000-0000000000a1', 'owner1@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'One', 'one');
INSERT INTO ai_models (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000b1', 'm');
INSERT INTO ai_model_versions (id, ai_model_id, account_id, version, provider, provider_model_id) VALUES
  ('00000000-0000-0000-0000-0000000000e2', '00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000b1', 1, 'openai', 'x');
INSERT INTO agents (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 'support');
INSERT INTO agent_versions (id, agent_id, account_id, ai_model_version_id, version, is_working_draft, status) VALUES
  ('00000000-0000-0000-0000-0000000000d1', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1',
   '00000000-0000-0000-0000-0000000000e2', 0, true, 'draft');

SELECT throws_ok(
  $$ UPDATE agent_versions SET capabilities = '{"capability":"calendar.busy"}' WHERE id = '00000000-0000-0000-0000-0000000000d1' $$,
  '23514', NULL, 'the capabilities are a list');
SELECT lives_ok(
  $$ UPDATE agent_versions SET capabilities = '[{"capability":"calendar.busy"}]' WHERE id = '00000000-0000-0000-0000-0000000000d1' $$,
  'a draft takes a list');
SELECT is((SELECT draft_revision::int FROM agent_versions WHERE id = '00000000-0000-0000-0000-0000000000d1'), 1,
  'a change of the capabilities moves the revision of the draft');

INSERT INTO agent_versions (id, agent_id, account_id, ai_model_version_id, version, is_working_draft, status, capabilities) VALUES
  ('00000000-0000-0000-0000-0000000000d2', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1',
   '00000000-0000-0000-0000-0000000000e2', 1, false, 'published', '[{"capability":"calendar.busy"}]');
SELECT throws_ok(
  $$ UPDATE agent_versions SET capabilities = NULL WHERE id = '00000000-0000-0000-0000-0000000000d2' $$,
  '55000', NULL, 'a published version keeps its capabilities');
SELECT is((SELECT count(*)::int FROM agent_versions WHERE id = '00000000-0000-0000-0000-0000000000d2' AND capabilities IS NOT NULL), 1,
  'and still has them');

SELECT * FROM finish();
ROLLBACK;
