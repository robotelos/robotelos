-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the usage inbox (migration 20261217170100, ADR 0041).
--   * a fleet inserts rows of an account it was granted and no other, and reads back only its own,
--   * the same source key stores once,
--   * the control role forwards (update) and sweeps (delete), and a fleet changes or deletes nothing,
--   * no one else (the account's login) sees the inbox,
--   * a row carries an optional claim of the forwarder (migration 20261218100000): a token and an end, both or neither, NULL on a
--     row nobody claims; the control role claims, a fleet does not.

BEGIN;

SELECT plan(23);

INSERT INTO robotelos_users (user_id, email) VALUES
  ('00000000-0000-0000-0000-0000000000a1', 'owner1@example.test'),
  ('00000000-0000-0000-0000-0000000000a2', 'owner2@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'One', 'one'),
  ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000a2', 'Two', 'two');
INSERT INTO fleets (id, name, fleet_class) VALUES
  ('00000000-0000-0000-0000-0000000000f1', 'one', 'nonprod'),
  ('00000000-0000-0000-0000-0000000000f2', 'two', 'nonprod');
INSERT INTO fleet_account_grants (fleet_id, account_id) VALUES
  ('00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000b1'),
  ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000b2');

SELECT has_table('usage_inbox');
SELECT has_column('usage_inbox', 'rejections', 'a row counts how often it was refused for a reason a retry cannot cure');
SELECT has_index('usage_inbox', 'usage_inbox_quarantined', 'quarantined rows are found by their time');
SELECT col_is_null('usage_inbox', 'claim_token', 'a row nobody claims has no claim token');
SELECT col_is_null('usage_inbox', 'claim_until', 'a row nobody claims has no claim end');
SELECT col_hasnt_default('usage_inbox', 'claim_token', 'a new row is not claimed');
SELECT col_hasnt_default('usage_inbox', 'claim_until', 'a new row has no claim end');
SELECT col_is_pk('usage_inbox', ARRAY['source_key']);
SELECT policies_are('usage_inbox', ARRAY['fleet_insert', 'fleet_self', 'control_all']);
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
      AND c.relname IN ('usage_inbox', 'usage_report_state') AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on both tables'
);
SELECT table_privs_are('usage_inbox', 'robotelos_fleet', ARRAY['SELECT', 'INSERT'], 'a fleet inserts and reads and never changes or deletes');
SELECT table_privs_are('usage_inbox', 'robotelos_control', ARRAY['SELECT', 'UPDATE', 'DELETE'], 'the control role forwards and sweeps');

SET LOCAL ROLE robotelos_fleet;
SELECT set_config('robotelos.fleet_id', '00000000-0000-0000-0000-0000000000f1', true);
SELECT lives_ok(
  $$ INSERT INTO usage_inbox (source_key, account_id, fleet_id, occurred_at, provider, model, traffic_class, status)
     VALUES ('t1/1/1', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f1', now(), 'ollama', 'm', 'live', 'ok') $$,
  'a fleet stores a row of an account it serves');
SELECT lives_ok(
  $$ INSERT INTO usage_inbox (source_key, account_id, fleet_id, occurred_at, provider, model, traffic_class, status)
     VALUES ('t1/1/1', '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f1', now(), 'ollama', 'm', 'live', 'ok')
     ON CONFLICT DO NOTHING $$,
  'the same source key is not an error and stores once');
SELECT throws_ok(
  $$ INSERT INTO usage_inbox (source_key, account_id, fleet_id, occurred_at, provider, model, traffic_class, status)
     VALUES ('t2/1/1', '00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000f1', now(), 'ollama', 'm', 'live', 'ok') $$,
  '42501', NULL, 'a fleet cannot store a row of an account it was not granted');
SELECT throws_ok($$ UPDATE usage_inbox SET forwarded_at = now() $$, '42501', NULL, 'a fleet does not mark a row forwarded');
SELECT throws_ok($$ UPDATE usage_inbox SET claim_token = 'x', claim_until = now() $$, '42501', NULL, 'a fleet does not claim a row');
SELECT is((SELECT count(*)::int FROM usage_inbox), 1, 'the fleet reads its row once');
SELECT set_config('robotelos.fleet_id', '00000000-0000-0000-0000-0000000000f2', true);
SELECT is((SELECT count(*)::int FROM usage_inbox), 0, 'another fleet sees nothing of it');
RESET ROLE;

SET LOCAL ROLE robotelos_control;
SELECT is((SELECT count(*)::int FROM usage_inbox WHERE claim_token IS NULL AND claim_until IS NULL), 1, 'a stored row is not claimed');
SELECT lives_ok($$ UPDATE usage_inbox SET claim_token = 'c1', claim_until = now() + interval '30 seconds' WHERE source_key = 't1/1/1' $$,
  'the control role claims a row');
SELECT throws_ok($$ UPDATE usage_inbox SET claim_until = NULL WHERE source_key = 't1/1/1' $$, '23514', NULL,
  'a claim has its token and its end, or neither');
SELECT lives_ok($$ UPDATE usage_inbox SET forwarded_at = now() WHERE source_key = 't1/1/1' $$, 'the control role marks a row forwarded');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
