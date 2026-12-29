-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the release a conversation runs (canary and blue/green, slice 2). The choice is written
-- once, pinned to a stored release, never changes, and one account never sees another's.

BEGIN;

SELECT plan(18);

SELECT has_table('conversation_releases');

SET LOCAL ROLE robotelos_release_writer;
INSERT INTO compiled_releases (account_id, release_id, digest, schema_version, artifact, agent_id) VALUES
  ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000a1',
   'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, '{"agent":"support","v":1}', '00000000-0000-0000-0000-0000000000c1');
RESET ROLE;

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);

SELECT lives_ok(
  $$ INSERT INTO conversation_releases (account_id, conversation_id, agent_id, environment, release_id, digest, generation, variant)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'conv-1', '00000000-0000-0000-0000-0000000000c1', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 3, 'stable') $$,
  'the data plane pins the release of a conversation');

SELECT throws_ok(
  $$ INSERT INTO conversation_releases (account_id, conversation_id, agent_id, environment, release_id, digest, generation, variant)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'conv-1', '00000000-0000-0000-0000-0000000000c1', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 4, 'stable') $$,
  '23505', NULL, 'a conversation is pinned once per agent and environment');
SELECT throws_ok(
  $$ INSERT INTO conversation_releases (account_id, conversation_id, agent_id, environment, release_id, digest, generation, variant)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'conv-2', '00000000-0000-0000-0000-0000000000c1', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'canary') $$,
  '23514', NULL, 'the variant is stable or candidate');
SELECT throws_ok(
  $$ INSERT INTO conversation_releases (account_id, conversation_id, agent_id, environment, release_id, digest, generation, variant)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '', '00000000-0000-0000-0000-0000000000c1', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'stable') $$,
  '23514', NULL, 'a conversation id is not empty');
SELECT throws_ok(
  $$ INSERT INTO conversation_releases (account_id, conversation_id, agent_id, environment, release_id, digest, generation, variant)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'conv-3', '00000000-0000-0000-0000-0000000000c1', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:0000000000000000000000000000000000000000000000000000000000000000', 1, 'stable') $$,
  '23503', NULL, 'the pinned release must be a stored release with that digest');
SELECT throws_ok(
  $$ INSERT INTO conversation_releases (account_id, conversation_id, agent_id, environment, release_id, digest, generation, variant)
     VALUES ('00000000-0000-0000-0000-00000000aaa2', 'conv-4', '00000000-0000-0000-0000-0000000000c1', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'stable') $$,
  '42501', NULL, 'an account cannot pin for another account');

SELECT is((SELECT follows FROM conversation_releases WHERE conversation_id = 'conv-1'), false, 'a pin does not follow unless it says so');
SELECT lives_ok(
  $$ INSERT INTO conversation_releases (account_id, conversation_id, agent_id, environment, release_id, digest, generation, variant, follows)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'conv-5', '00000000-0000-0000-0000-0000000000c1', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'stable', true) $$,
  'the data plane pins a conversation that follows the eligible release (ADR 0063)');
SELECT throws_ok($$ UPDATE conversation_releases SET follows = false $$, '42501', NULL, 'the data plane cannot change whether a conversation follows');
SELECT throws_ok($$ UPDATE conversation_releases SET variant = 'candidate' $$, '42501', NULL, 'the data plane has no right to update a pin');
SELECT throws_ok($$ DELETE FROM conversation_releases $$, '42501', NULL, 'the data plane has no right to delete a pin');

SELECT is((SELECT count(*)::int FROM conversation_releases), 2, 'the account sees its own pins');
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa2', true);
SELECT is((SELECT count(*)::int FROM conversation_releases), 0, 'another account sees none of it');
RESET ROLE;

SET LOCAL ROLE robotelos_release_writer;
SELECT throws_ok($$ SELECT * FROM conversation_releases $$, '42501', NULL, 'the release writer has no access to pins');
RESET ROLE;

SET LOCAL ROLE robotelos_engine;
SELECT is((SELECT count(*)::int FROM conversation_releases), 2, 'the engine reads pins across accounts');
SELECT throws_ok($$ DELETE FROM conversation_releases $$, '42501', NULL, 'the engine cannot delete a pin');
RESET ROLE;

SELECT throws_ok($$ UPDATE conversation_releases SET follows = false $$, '55000', NULL, 'whether a conversation follows never changes, not even for the owner');

SELECT * FROM finish();
ROLLBACK;
