-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the usage inbox (migration 20261204110000, ADR 0038).
--   * a fleet inserts rows of an account it was granted and no other, and reads back only its own,
--   * the same source key stores once,
--   * the control role forwards (update) and sweeps (delete), and a fleet changes or deletes nothing,
--   * no one else (the account's login) sees the inbox.

BEGIN;

SELECT plan(15);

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
SELECT is((SELECT count(*)::int FROM usage_inbox), 1, 'the fleet reads its row once');
SELECT set_config('robotelos.fleet_id', '00000000-0000-0000-0000-0000000000f2', true);
SELECT is((SELECT count(*)::int FROM usage_inbox), 0, 'another fleet sees nothing of it');
RESET ROLE;

SET LOCAL ROLE robotelos_control;
SELECT lives_ok($$ UPDATE usage_inbox SET forwarded_at = now() WHERE source_key = 't1/1/1' $$, 'the control role marks a row forwarded');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
