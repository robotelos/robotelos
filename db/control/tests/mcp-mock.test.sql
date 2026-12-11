-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The MCP mock's fixtures, events and lost answers (issue #296, slice 5a): the tables, their row level security, every
-- privilege of robotelos_app and robotelos_mcpmock, the checks, and how a platform account deletion counts them.

BEGIN;
SELECT plan(105);

-- Shape -----------------------------------------------------------------------------------------------------------------

SELECT has_table('mcp_mock_fixtures');
SELECT has_table('mcp_mock_events');
SELECT has_table('mcp_mock_lost_answers');
SELECT has_index('mcp_mock_fixtures', 'mcp_mock_fixtures_match_idx', ARRAY['account_id', 'tool', '"position"', 'id'], 'fixtures are found per tool in first-match order');
SELECT col_is_pk('mcp_mock_lost_answers', ARRAY['account_id', 'idempotency_key'], 'a lost answer is keyed by account and idempotency key');
SELECT is_empty($$ SELECT relname FROM pg_class WHERE relname IN ('mcp_mock_fixtures', 'mcp_mock_events', 'mcp_mock_lost_answers') AND NOT (relrowsecurity AND relforcerowsecurity) $$,
  'the three mock tables enable and force row level security');
SELECT is((SELECT count(*)::int FROM pg_class WHERE relname IN ('mcp_mock_fixtures', 'mcp_mock_events', 'mcp_mock_lost_answers') AND relrowsecurity AND relforcerowsecurity), 3,
  'all three tables exist with forced row level security');

SELECT policies_are('mcp_mock_fixtures', ARRAY['mcp_mock_fixtures_select', 'mcp_mock_fixtures_insert', 'mcp_mock_fixtures_update', 'mcp_mock_fixtures_delete', 'mcp_mock_fixtures_mock_select'],
  'fixtures: the app reads and manages, the mock only reads');
SELECT policies_are('mcp_mock_events', ARRAY['mcp_mock_events_select', 'mcp_mock_events_insert', 'mcp_mock_events_update', 'mcp_mock_events_delete', 'mcp_mock_events_mock_select', 'mcp_mock_events_mock_update'],
  'events: the app reads and manages, the mock reads and counts');
SELECT policies_are('mcp_mock_lost_answers', ARRAY['mcp_mock_lost_answers_select', 'mcp_mock_lost_answers_delete', 'mcp_mock_lost_answers_mock_select', 'mcp_mock_lost_answers_mock_insert', 'mcp_mock_lost_answers_mock_update'],
  'lost answers: the app reads and resets, the mock claims, reads and drops');
SELECT policy_roles_are('mcp_mock_fixtures', 'mcp_mock_fixtures_mock_select', ARRAY['robotelos_mcpmock'], 'the mock read policy is for the mock alone');
SELECT policy_roles_are('mcp_mock_fixtures', 'mcp_mock_fixtures_select', ARRAY['robotelos_app'], 'the app read policy is for the app alone');
SELECT policy_roles_are('mcp_mock_lost_answers', 'mcp_mock_lost_answers_mock_insert', ARRAY['robotelos_mcpmock'], 'only the mock inserts lost answers');

-- The role --------------------------------------------------------------------------------------------------------------

SELECT has_role('robotelos_mcpmock');
SELECT is((SELECT rolcanlogin FROM pg_roles WHERE rolname = 'robotelos_mcpmock'), false, 'robotelos_mcpmock is a NOLOGIN group');
SELECT is((SELECT rolsuper FROM pg_roles WHERE rolname = 'robotelos_mcpmock'), false, 'robotelos_mcpmock is no superuser');
SELECT is((SELECT rolbypassrls FROM pg_roles WHERE rolname = 'robotelos_mcpmock'), false, 'robotelos_mcpmock does not bypass row level security');
SELECT ok(has_schema_privilege('robotelos_mcpmock', current_schema(), 'USAGE'), 'robotelos_mcpmock may use the schema');

-- Every privilege of both roles on the three tables -----------------------------------------------------------------------

SELECT table_privs_are('mcp_mock_fixtures', 'robotelos_app', ARRAY['DELETE', 'INSERT', 'SELECT', 'UPDATE'], 'the app manages fixtures');
SELECT table_privs_are('mcp_mock_events', 'robotelos_app', ARRAY['DELETE', 'INSERT', 'SELECT', 'UPDATE'], 'the app manages events');
SELECT table_privs_are('mcp_mock_lost_answers', 'robotelos_app', ARRAY['DELETE', 'SELECT'], 'the app reads and deletes lost answers, and never writes one');
SELECT table_privs_are('mcp_mock_fixtures', 'robotelos_mcpmock', ARRAY['SELECT'], 'the mock only reads fixtures');
SELECT table_privs_are('mcp_mock_events', 'robotelos_mcpmock', ARRAY['SELECT'], 'the mock has no table-wide write on events');
SELECT table_privs_are('mcp_mock_lost_answers', 'robotelos_mcpmock', ARRAY['INSERT', 'SELECT'], 'the mock claims and reads lost answers, and never deletes one');
SELECT is_empty($$ SELECT c.relname FROM pg_class c, aclexplode(c.relacl) a WHERE c.relname IN ('mcp_mock_fixtures', 'mcp_mock_events', 'mcp_mock_lost_answers') AND a.grantee = 0 $$,
  'PUBLIC has nothing on the three tables');
SELECT column_privs_are('mcp_mock_events', 'calls', 'robotelos_mcpmock', ARRAY['SELECT', 'UPDATE'], 'the mock counts calls');
SELECT column_privs_are('mcp_mock_events', 'fired_at', 'robotelos_mcpmock', ARRAY['SELECT', 'UPDATE'], 'the mock records when an event fired');
SELECT column_privs_are('mcp_mock_events', 'to_text', 'robotelos_mcpmock', ARRAY['SELECT'], 'the mock does not change what an event flips to');
SELECT column_privs_are('mcp_mock_events', 'after_calls', 'robotelos_mcpmock', ARRAY['SELECT'], 'nor when it fires');
SELECT column_privs_are('mcp_mock_lost_answers', 'dropped_at', 'robotelos_mcpmock', ARRAY['INSERT', 'SELECT', 'UPDATE'], 'the mock records when a lost answer was dropped');
SELECT column_privs_are('mcp_mock_lost_answers', 'result_text', 'robotelos_mcpmock', ARRAY['INSERT', 'SELECT'], 'the stored answer stays as it was written');
SELECT column_privs_are('mcp_mock_lost_answers', 'is_error', 'robotelos_mcpmock', ARRAY['INSERT', 'SELECT'], 'and so does its error flag');
SELECT column_privs_are('mcp_mock_lost_answers', 'input', 'robotelos_mcpmock', ARRAY['INSERT', 'SELECT'], 'and its input');
SELECT column_privs_are('mcp_mock_fixtures', 'result_text', 'robotelos_mcpmock', ARRAY['SELECT'], 'the mock does not change a fixture');

-- Data ------------------------------------------------------------------------------------------------------------------

INSERT INTO robotelos_users (user_id, email) VALUES
 ('00000000-0000-0000-0000-0000000000a1', 'mm-owner@example.test'),
 ('00000000-0000-0000-0000-0000000000a2', 'mm-dev@example.test'),
 ('00000000-0000-0000-0000-0000000000a3', 'mm-reporter@example.test'),
 ('00000000-0000-0000-0000-0000000000a4', 'mm-other@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug, is_personal_account) VALUES
 ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'Mock account', 'mock-account', false),
 ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000a4', 'Other mock account', 'other-mock-account', false);
INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES
 ('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000b1', 'owner'),
 ('00000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-0000000000b1', 'developer'),
 ('00000000-0000-0000-0000-0000000000a3', '00000000-0000-0000-0000-0000000000b1', 'reporter'),
 ('00000000-0000-0000-0000-0000000000a4', '00000000-0000-0000-0000-0000000000b2', 'owner');
INSERT INTO mcp_mock_fixtures (id, account_id, name, tool, input, behavior, result_text, position) VALUES
 ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 'order found', 'get_order', '{"id": 1}', 'result', 'order 1', 0),
 ('00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000b2', 'other order', 'get_order', '{"id": 1}', 'result', 'other order 1', 0);
INSERT INTO mcp_mock_events (id, account_id, name, tool, input, after_calls, flips, to_behavior, to_text) VALUES
 ('00000000-0000-0000-0000-0000000000d1', '00000000-0000-0000-0000-0000000000b1', 'cancel flips status', 'cancel_order', NULL, 1, 'get_status', 'result', 'cancelled'),
 ('00000000-0000-0000-0000-0000000000d2', '00000000-0000-0000-0000-0000000000b2', 'other event', 'cancel_order', NULL, 0, 'get_status', 'refusal', '');
INSERT INTO mcp_mock_lost_answers (account_id, idempotency_key, tool, input, result_text, is_error) VALUES
 ('00000000-0000-0000-0000-0000000000b2', 'other-key', 'pay', '{}', 'paid elsewhere', false);

-- The mock: account A ---------------------------------------------------------------------------------------------------

SET LOCAL ROLE robotelos_mcpmock;
SELECT is((SELECT count(*)::int FROM mcp_mock_fixtures), 0, 'without an account the mock sees no fixture');
SELECT is((SELECT count(*)::int FROM mcp_mock_events), 0, 'without an account the mock sees no event');
SELECT is((SELECT count(*)::int FROM mcp_mock_lost_answers), 0, 'without an account the mock sees no lost answer');
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b1', true);
SELECT results_eq($$ SELECT id FROM mcp_mock_fixtures $$, $$ VALUES ('00000000-0000-0000-0000-0000000000c1'::uuid) $$, 'the mock sees only the fixtures of its account');
SELECT results_eq($$ SELECT id FROM mcp_mock_events $$, $$ VALUES ('00000000-0000-0000-0000-0000000000d1'::uuid) $$, 'and only the events of its account');
SELECT is((SELECT count(*)::int FROM mcp_mock_lost_answers), 0, 'and no lost answer of another account');
SELECT throws_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'sneaky', 'get_order', '{}', 'result') $$,
  '42501', NULL, 'the mock cannot write a fixture');
SELECT throws_ok($$ DELETE FROM mcp_mock_fixtures $$, '42501', NULL, 'the mock cannot delete a fixture');
SELECT throws_ok($$ UPDATE mcp_mock_events SET to_text = 'changed' $$, '42501', NULL, 'the mock cannot change what an event flips to');
SELECT lives_ok($$ UPDATE mcp_mock_events SET calls = calls + 1, fired_at = now() WHERE id = '00000000-0000-0000-0000-0000000000d1' $$, 'the mock counts a call and records the firing');
SELECT is((SELECT calls FROM mcp_mock_events WHERE id = '00000000-0000-0000-0000-0000000000d1'), 1, 'the call was counted');
SELECT is_empty($$ UPDATE mcp_mock_events SET calls = calls + 1 WHERE id = '00000000-0000-0000-0000-0000000000d2' RETURNING 1 $$,
  'the mock cannot count a call of another account');
SELECT throws_ok($$ DELETE FROM mcp_mock_events $$, '42501', NULL, 'the mock cannot delete an event');

SELECT results_eq($$ INSERT INTO mcp_mock_lost_answers (account_id, idempotency_key, tool, input, result_text, is_error)
  VALUES ('00000000-0000-0000-0000-0000000000b1', 'key-1', 'pay', '{"amount": 1}', 'paid', false)
  ON CONFLICT (account_id, idempotency_key) DO NOTHING RETURNING idempotency_key $$,
  $$ VALUES ('key-1'::text) $$, 'the first claim of a key stores the lost answer');
SELECT is_empty($$ INSERT INTO mcp_mock_lost_answers (account_id, idempotency_key, tool, input, result_text, is_error)
  VALUES ('00000000-0000-0000-0000-0000000000b1', 'key-1', 'pay', '{"amount": 2}', 'paid twice', false)
  ON CONFLICT (account_id, idempotency_key) DO NOTHING RETURNING idempotency_key $$,
  'a second claim of the same key returns no row');
SELECT is((SELECT result_text FROM mcp_mock_lost_answers WHERE idempotency_key = 'key-1'), 'paid', 'and leaves the first answer as it was');
SELECT throws_ok($$ INSERT INTO mcp_mock_lost_answers (account_id, idempotency_key, tool, input, result_text, is_error)
  VALUES ('00000000-0000-0000-0000-0000000000b2', 'key-b', 'pay', '{}', 'x', false) $$, '42501', NULL, 'the mock cannot store a lost answer for another account');
SELECT throws_ok($$ UPDATE mcp_mock_lost_answers SET result_text = 'rewritten' $$, '42501', NULL, 'the mock cannot rewrite a stored answer');
SELECT lives_ok($$ UPDATE mcp_mock_lost_answers SET dropped_at = now() WHERE idempotency_key = 'key-1' $$, 'the mock records that the answer was dropped');
SELECT ok((SELECT dropped_at IS NOT NULL FROM mcp_mock_lost_answers WHERE idempotency_key = 'key-1'), 'the drop was recorded');
SELECT throws_ok($$ DELETE FROM mcp_mock_lost_answers $$, '42501', NULL, 'the mock never deletes a lost answer');

SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b2', true);
SELECT results_eq($$ SELECT idempotency_key FROM mcp_mock_lost_answers $$, $$ VALUES ('other-key'::text) $$, 'account B sees only its own lost answer');
SELECT results_eq($$ SELECT id FROM mcp_mock_fixtures $$, $$ VALUES ('00000000-0000-0000-0000-0000000000c2'::uuid) $$, 'and only its own fixture');
RESET ROLE;

-- The app: a developer manages, a reporter reads ------------------------------------------------------------------------

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b1', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a3', true);
SELECT is((SELECT count(*)::int FROM mcp_mock_fixtures), 1, 'a reporter reads the fixtures of the account');
SELECT is((SELECT count(*)::int FROM mcp_mock_lost_answers), 1, 'and its lost answers');
SELECT throws_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'reporter', 'get_order', '{}', 'result') $$,
  '42501', NULL, 'a reporter cannot write a fixture');
SELECT throws_ok($$ INSERT INTO mcp_mock_events (account_id, name, tool, flips, to_behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'reporter', 'a', 'b', 'result') $$,
  '42501', NULL, 'nor an event');
SELECT is_empty($$ DELETE FROM mcp_mock_lost_answers RETURNING 1 $$, 'nor delete a lost answer');
SELECT is_empty($$ DELETE FROM mcp_mock_fixtures RETURNING 1 $$, 'nor delete a fixture');

SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a2', true);
SELECT lives_ok($$ INSERT INTO mcp_mock_fixtures (id, account_id, name, tool, input, behavior, position) VALUES
  ('00000000-0000-0000-0000-0000000000c3', '00000000-0000-0000-0000-0000000000b1', 'refuse late', 'get_order', '{}', 'refusal', 1),
  ('00000000-0000-0000-0000-0000000000c5', '00000000-0000-0000-0000-0000000000b1', 'lost early b', 'get_order', '{}', 'lost_answer', 0),
  ('00000000-0000-0000-0000-0000000000c4', '00000000-0000-0000-0000-0000000000b1', 'lost early a', 'get_order', '{}', 'lost_answer', 0) $$,
  'a developer writes fixtures of every behavior');
SELECT results_eq($$ SELECT name FROM mcp_mock_fixtures WHERE tool = 'get_order' AND input = '{}' ORDER BY position, id LIMIT 1 $$,
  $$ VALUES ('lost early a'::text) $$, 'the first match is the lowest position, then the lowest id');
SELECT lives_ok($$ UPDATE mcp_mock_fixtures SET result_text = 'order one', version = version + 1 WHERE id = '00000000-0000-0000-0000-0000000000c1' $$, 'a developer changes a fixture');
SELECT lives_ok($$ INSERT INTO mcp_mock_events (id, account_id, name, tool, flips, to_behavior) VALUES
  ('00000000-0000-0000-0000-0000000000d3', '00000000-0000-0000-0000-0000000000b1', 'refund refuses', 'refund', 'get_refund', 'refusal') $$, 'a developer writes an event');
SELECT lives_ok($$ UPDATE mcp_mock_events SET calls = 0, fired_at = NULL WHERE id = '00000000-0000-0000-0000-0000000000d1' $$, 'a developer resets an event');
SELECT results_eq($$ DELETE FROM mcp_mock_events WHERE id = '00000000-0000-0000-0000-0000000000d3' RETURNING 1 $$, $$ VALUES (1) $$, 'a developer deletes an event');
SELECT results_eq($$ DELETE FROM mcp_mock_fixtures WHERE id = '00000000-0000-0000-0000-0000000000c3' RETURNING 1 $$, $$ VALUES (1) $$, 'a developer deletes a fixture');
SELECT throws_ok($$ INSERT INTO mcp_mock_lost_answers (account_id, idempotency_key, tool, input, result_text, is_error) VALUES ('00000000-0000-0000-0000-0000000000b1', 'app-key', 'pay', '{}', 'x', false) $$,
  '42501', NULL, 'the app never writes a lost answer');
SELECT throws_ok($$ UPDATE mcp_mock_lost_answers SET dropped_at = NULL $$, '42501', NULL, 'nor changes one');
SELECT results_eq($$ DELETE FROM mcp_mock_lost_answers RETURNING 1 $$, $$ VALUES (1) $$, 'a developer deletes the lost answers of the account (test reset)');
SELECT throws_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior) VALUES ('00000000-0000-0000-0000-0000000000b2', 'cross', 'get_order', '{}', 'result') $$,
  '42501', NULL, 'a developer cannot write a fixture into another account');
SELECT is_empty($$ DELETE FROM mcp_mock_fixtures WHERE account_id = '00000000-0000-0000-0000-0000000000b2' RETURNING 1 $$, 'nor delete one there');
RESET ROLE;

-- Checks and keys (as the test superuser) -------------------------------------------------------------------------------

SELECT throws_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'order found', 'other_tool', '{}', 'result') $$,
  '23505', NULL, 'a fixture name is unique per account');
SELECT lives_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior) VALUES ('00000000-0000-0000-0000-0000000000b2', 'order found', 'get_order', '{}', 'result') $$,
  'the same name in another account is fine');
SELECT throws_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'bad behavior', 'get_order', '{}', 'lost_answers') $$,
  '23514', NULL, 'a fixture behavior is result, refusal or lost_answer');
SELECT throws_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', '', 'get_order', '{}', 'result') $$,
  '23514', NULL, 'a fixture name is not empty');
SELECT throws_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'empty tool', '', '{}', 'result') $$,
  '23514', NULL, 'a tool name is not empty');
SELECT throws_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'long tool', repeat('t', 129), '{}', 'result') $$,
  '23514', NULL, 'a tool name has at most 128 characters');
SELECT lives_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'max tool', repeat('t', 128), '{}', 'result') $$,
  'a tool name of 128 characters is fine');
SELECT throws_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'spaced tool', 'get order', '{}', 'result') $$,
  '23514', NULL, 'a tool name has only letters, digits, underscore, dot and hyphen');
SELECT throws_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'null input', 'get_order', 'null', 'result') $$,
  '23514', NULL, 'a fixture input is not JSON null');
SELECT throws_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'sql null input', 'get_order', NULL, 'result') $$,
  '23502', NULL, 'a fixture input is not SQL null either');
SELECT throws_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior, version) VALUES ('00000000-0000-0000-0000-0000000000b1', 'zero version', 'get_order', '{}', 'result', 0) $$,
  '23514', NULL, 'a fixture version is positive');
SELECT throws_ok($$ INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'nul input', 'get_order', '{"q": "a\u0000b"}', 'result') $$,
  '22P05', NULL, 'an input with a NUL character is refused');

SELECT throws_ok($$ INSERT INTO mcp_mock_events (account_id, name, tool, flips, to_behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'self flip', 'get_status', 'get_status', 'result') $$,
  '23514', NULL, 'an event does not flip its own tool');
SELECT throws_ok($$ INSERT INTO mcp_mock_events (account_id, name, tool, flips, to_behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'second flip', 'refund', 'get_status', 'result') $$,
  '23505', NULL, 'one event per flipped tool and account');
SELECT throws_ok($$ INSERT INTO mcp_mock_events (account_id, name, tool, flips, to_behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'cancel flips status', 'refund', 'get_refund', 'result') $$,
  '23505', NULL, 'an event name is unique per account');
SELECT throws_ok($$ INSERT INTO mcp_mock_events (account_id, name, tool, flips, to_behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'lost flip', 'refund', 'get_refund', 'lost_answer') $$,
  '23514', NULL, 'an event flips to a result or a refusal, never to a lost answer');
SELECT throws_ok($$ INSERT INTO mcp_mock_events (account_id, name, tool, flips, to_behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'bad flips', 'refund', 'get refund', 'result') $$,
  '23514', NULL, 'the flipped tool has a valid tool name');
SELECT throws_ok($$ INSERT INTO mcp_mock_events (account_id, name, tool, input, flips, to_behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'null event input', 'refund', 'null', 'get_refund', 'result') $$,
  '23514', NULL, 'an event input is SQL null (any input) or JSON other than null');
SELECT throws_ok($$ INSERT INTO mcp_mock_events (account_id, name, tool, after_calls, flips, to_behavior) VALUES ('00000000-0000-0000-0000-0000000000b1', 'negative', 'refund', -1, 'get_refund', 'result') $$,
  '23514', NULL, 'an event does not fire after a negative number of calls');
SELECT throws_ok($$ UPDATE mcp_mock_events SET calls = -1 WHERE id = '00000000-0000-0000-0000-0000000000d1' $$,
  '23514', NULL, 'the call count is never negative');

SELECT throws_ok($$ INSERT INTO mcp_mock_lost_answers (account_id, idempotency_key, tool, input, result_text, is_error) VALUES ('00000000-0000-0000-0000-0000000000b1', '', 'pay', '{}', 'x', false) $$,
  '23514', NULL, 'an idempotency key is not empty');
SELECT throws_ok($$ INSERT INTO mcp_mock_lost_answers (account_id, idempotency_key, tool, input, result_text, is_error) VALUES ('00000000-0000-0000-0000-0000000000b1', repeat('k', 256), 'pay', '{}', 'x', false) $$,
  '23514', NULL, 'an idempotency key has at most 255 characters');
SELECT throws_ok($$ INSERT INTO mcp_mock_lost_answers (account_id, idempotency_key, tool, input, result_text, is_error) VALUES ('00000000-0000-0000-0000-0000000000b1', 'null-key', 'pay', 'null', 'x', false) $$,
  '23514', NULL, 'a lost answer input is not JSON null');

-- jsonb normalises numbers: unlike the in-memory matcher, which keeps a number as it was written, 1, 1.0 and 1e0 are equal here.
SELECT ok('1'::jsonb = '1.0'::jsonb, 'jsonb: 1 equals 1.0');
SELECT ok('1'::jsonb = '1e0'::jsonb, 'jsonb: 1 equals 1e0');
SELECT is((SELECT name FROM mcp_mock_fixtures WHERE account_id = '00000000-0000-0000-0000-0000000000b1' AND tool = 'get_order' AND input = '{"id": 1.0}'), 'order found',
  'a fixture stored with {"id": 1} matches an input of {"id": 1.0}');

-- Platform account deletion counts the mock tables as owned (the function is unchanged). This file runs as the test
-- superuser, which is not subject to row level security; the function is SECURITY DEFINER and the tables force row level
-- security, so this test shows what the function does for its superuser owner here, the same as for personas today, and
-- no more.
INSERT INTO mcp_mock_lost_answers (account_id, idempotency_key, tool, input, result_text, is_error) VALUES
 ('00000000-0000-0000-0000-0000000000b2', 'b2-key', 'pay', '{}', 'paid', false);
DELETE FROM mcp_mock_events WHERE account_id = '00000000-0000-0000-0000-0000000000b2';
DELETE FROM mcp_mock_lost_answers WHERE account_id = '00000000-0000-0000-0000-0000000000b2' AND idempotency_key = 'other-key';
SELECT throws_ok($$ SELECT robotelos_platform_delete_account('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000b2', 'other-mock-account') $$,
  '55000', 'the account still owns: mcp_mock_fixtures, mcp_mock_lost_answers. Delete what it owns first.', 'an account with mock fixtures and lost answers is refused, naming them');
SELECT is((SELECT count(*)::int FROM mcp_mock_fixtures WHERE account_id = '00000000-0000-0000-0000-0000000000b2'), 2, 'the refusal left the fixtures in place');
DELETE FROM mcp_mock_fixtures WHERE account_id = '00000000-0000-0000-0000-0000000000b2';
DELETE FROM mcp_mock_lost_answers WHERE account_id = '00000000-0000-0000-0000-0000000000b2';
SELECT lives_ok($$ SELECT robotelos_platform_delete_account('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000b2', 'other-mock-account') $$,
  'once they are deleted the account is deleted');
SELECT is((SELECT count(*)::int FROM accounts WHERE id = '00000000-0000-0000-0000-0000000000b2'), 0, 'the account is gone');

SELECT * FROM finish();
ROLLBACK;
