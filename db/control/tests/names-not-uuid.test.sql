-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: no named resource has a name shaped like a UUID (migration 20261213130000, issue #230; runtime pools: issue
-- #478).
--
-- What these tests pin down, written as the table owner:
--   * each new constraint exists and is validated,
--   * a UUID-shaped name, in lower, upper or mixed case, is refused by each table with its constraint,
--   * a name that only comes near that shape is stored,
--   * a personal account, which has no slug, is still stored.

BEGIN;

SELECT plan(33);

INSERT INTO robotelos_users (user_id, email) VALUES ('00000000-0000-0000-0000-0000000230a1', 'o@uuid-names.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES
  ('00000000-0000-0000-0000-0000000230b1', '00000000-0000-0000-0000-0000000230a1', 'Names', 'uuid-names');

SELECT ok(EXISTS (SELECT 1 FROM pg_constraint WHERE conname = c AND convalidated), c || ' exists and is validated')
  FROM unnest(ARRAY['agents_name_not_uuid', 'prompts_name_not_uuid', 'skills_name_not_uuid', 'ai_models_name_not_uuid',
                    'mcp_servers_name_not_uuid', 'fleets_name_not_uuid', 'accounts_slug_not_uuid', 'personas_name_not_uuid']) AS c;

SELECT throws_ok($$INSERT INTO agents (account_id, name) VALUES ('00000000-0000-0000-0000-0000000230b1', '3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b')$$,
  '23514', NULL, 'an agent named like an id is refused');
SELECT throws_like($$INSERT INTO agents (account_id, name) VALUES ('00000000-0000-0000-0000-0000000230b1', '3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b')$$,
  '%agents_name_not_uuid%', 'the refusal names agents_name_not_uuid');
SELECT lives_ok($$INSERT INTO agents (account_id, name) VALUES ('00000000-0000-0000-0000-0000000230b1', '3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9')$$,
  'an agent name that only comes near an id is stored');

SELECT throws_like($$INSERT INTO prompts (account_id, name) VALUES ('00000000-0000-0000-0000-0000000230b1', '3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b')$$,
  '%prompts_name_not_uuid%', 'a prompt named like an id is refused');
SELECT lives_ok($$INSERT INTO prompts (account_id, name) VALUES ('00000000-0000-0000-0000-0000000230b1', '3f2a9c1g-7b4d-4e8a-9f10-2c5d6e7f8a9b')$$,
  'a prompt name with a letter that is no hex digit is stored');

SELECT throws_like($$INSERT INTO skills (account_id, name) VALUES ('00000000-0000-0000-0000-0000000230b1', '3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b')$$,
  '%skills_name_not_uuid%', 'a skill named like an id is refused');
SELECT lives_ok($$INSERT INTO skills (account_id, name) VALUES ('00000000-0000-0000-0000-0000000230b1', 'abcdefgh-ijkl-mnop-qrst-uvwxyz012345')$$,
  'a skill name of 36 characters that is no id is stored');

SELECT throws_like($$INSERT INTO ai_models (id, account_id, name) VALUES (gen_random_uuid(), '00000000-0000-0000-0000-0000000230b1', '3F2A9C1E-7B4D-4E8A-9F10-2C5D6E7F8A9B')$$,
  '%ai_models_name_not_uuid%', 'a model named like an id in capitals is refused');
SELECT throws_like($$INSERT INTO ai_models (id, account_id, name) VALUES (gen_random_uuid(), '00000000-0000-0000-0000-0000000230b1', '3f2A9c1E-7b4D-4e8A-9F10-2c5D6e7F8a9B')$$,
  '%ai_models_name_not_uuid%', 'a model named like an id in mixed case is refused');
SELECT lives_ok($$INSERT INTO ai_models (id, account_id, name) VALUES (gen_random_uuid(), '00000000-0000-0000-0000-0000000230b1', '3f2a9c1e7b4d4e8a9f102c5d6e7f8a9b')$$,
  'a model name of 32 hex digits without hyphens is stored');

SELECT throws_like($$INSERT INTO mcp_servers (account_id, name) VALUES ('00000000-0000-0000-0000-0000000230b1', '3F2A9C1E-7b4d-4e8a-9f10-2c5d6e7f8a9b')$$,
  '%mcp_servers_name_not_uuid%', 'an MCP server named like an id is refused');
SELECT lives_ok($$INSERT INTO mcp_servers (account_id, name) VALUES ('00000000-0000-0000-0000-0000000230b1', 'x3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b')$$,
  'an MCP server name with a prefix before the id shape is stored');

SELECT throws_like($$INSERT INTO personas (account_id, name) VALUES ('00000000-0000-0000-0000-0000000230b1', '3F2A9C1E-7B4D-4E8A-9F10-2C5D6E7F8A9B')$$,
  '%personas_name_not_uuid%', 'a persona named like an id is refused');
SELECT lives_ok($$INSERT INTO personas (account_id, name) VALUES ('00000000-0000-0000-0000-0000000230b1', 'a1b2c3')$$,
  'a persona with an ordinary name is stored');

SELECT throws_like($$INSERT INTO fleets (name, fleet_class) VALUES ('3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b', 'nonprod')$$,
  '%fleets_name_not_uuid%', 'a fleet named like an id is refused');
SELECT lives_ok($$INSERT INTO fleets (name, fleet_class) VALUES ('uuid-names-fleet', 'nonprod')$$,
  'a fleet with an ordinary name is stored');

SELECT ok(EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'runtime_pool_intents_name_not_uuid' AND convalidated),
  'runtime_pool_intents_name_not_uuid exists and is validated');
SELECT throws_like($$INSERT INTO runtime_pool_intents (fleet_id, name, profile, digest) SELECT id, '3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b', '{"image":"x"}', 'd' FROM fleets WHERE name = 'uuid-names-fleet'$$,
  '%runtime_pool_intents_name_not_uuid%', 'a pool named like an id is refused');
SELECT lives_ok($$INSERT INTO runtime_pool_intents (fleet_id, name, profile, digest) SELECT id, '3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9', '{"image":"x"}', 'd' FROM fleets WHERE name = 'uuid-names-fleet'$$,
  'a pool name one hex digit short of an id is stored');
SELECT lives_ok($$INSERT INTO runtime_pool_intents (fleet_id, name, profile, digest) SELECT id, 'shared', '{"image":"x"}', 'd' FROM fleets WHERE name = 'uuid-names-fleet'$$,
  'a pool with an ordinary name is stored');
SELECT throws_like($$UPDATE runtime_pool_intents SET name = '3F2A9C1E-7B4D-4E8A-9F10-2C5D6E7F8A9B' WHERE name = 'shared'$$,
  '%runtime_pool_intents_name_not_uuid%', 'a pool renamed to one like an id in capitals is refused');

SELECT throws_like($$INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES (gen_random_uuid(), '00000000-0000-0000-0000-0000000230a1', 'Id', '3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b')$$,
  '%accounts_slug_not_uuid%', 'a team account with a slug like an id is refused');
SELECT throws_like($$UPDATE accounts SET slug = '3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b' WHERE id = '00000000-0000-0000-0000-0000000230b1'$$,
  '%accounts_slug_not_uuid%', 'a slug changed to one like an id is refused');
SELECT lives_ok($$INSERT INTO accounts (id, primary_owner_user_id, name, is_personal_account) VALUES ('00000000-0000-0000-0000-0000000230a1', '00000000-0000-0000-0000-0000000230a1', 'Personal', true)$$,
  'a personal account without a slug is stored');

SELECT is((SELECT count(*)::int FROM agents WHERE account_id = '00000000-0000-0000-0000-0000000230b1'), 1, 'only the agent near an id was stored');

SELECT * FROM finish();
ROLLBACK;
