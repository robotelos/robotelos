-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the limit state the data plane refuses on (migration 20261206130000, ADR 0041 slice S6, Q13).
--   * only the usage reader writes the tables, and the platform roles read through a definer function,
--   * a state without limits is one row with no account, and no state at all is no row.

BEGIN;

SELECT plan(14);

SELECT has_table('robotelos_usage_limits');
SELECT has_table('robotelos_usage_limits_state');
SELECT col_is_pk('robotelos_usage_limits', ARRAY['account_id']);
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
      AND c.relname IN ('robotelos_usage_limits', 'robotelos_usage_limits_state') AND NOT c.relrowsecurity $$,
  'row level security is enabled on both tables');
SELECT table_privs_are('robotelos_usage_limits', 'robotelos_usage_reader', ARRAY['SELECT', 'INSERT', 'UPDATE', 'DELETE'], 'the reader writes the state');
SELECT table_privs_are('robotelos_usage_limits', 'robotelos_app', ARRAY[]::text[], 'the application reads it only through the function');
SELECT table_privs_are('robotelos_usage_limits', 'robotelos_engine', ARRAY[]::text[], 'the engine reads it only through the function');
SELECT function_privs_are('robotelos_usage_limits_snapshot', ARRAY[]::text[], 'robotelos_app', ARRAY['EXECUTE'], 'the application runs the snapshot');
SELECT function_privs_are('robotelos_usage_limits_snapshot', ARRAY[]::text[], 'robotelos_engine', ARRAY['EXECUTE'], 'the engine runs the snapshot');
SELECT is((SELECT prosecdef FROM pg_proc WHERE proname = 'robotelos_usage_limits_snapshot'), true, 'it is a definer function');

SELECT is_empty($$ SELECT 1 FROM robotelos_usage_limits_snapshot() $$, 'no state at all is no row');

INSERT INTO robotelos_usage_limits_state (computed_at) VALUES ('2026-12-06 10:00:00+00');
SELECT results_eq($$ SELECT account_id FROM robotelos_usage_limits_snapshot() $$, $$ VALUES (NULL::text) $$,
  'a state without limits is one row with no account');

INSERT INTO robotelos_usage_limits (account_id, reason, blocked_members) VALUES ('a1', 'suspended', '{}'), ('a2', '', '{u1,u2}');
SELECT is((SELECT count(*)::int FROM robotelos_usage_limits_snapshot()), 2, 'one row per limit');
SELECT throws_ok($$ INSERT INTO robotelos_usage_limits (account_id, reason) VALUES ('a3', 'abuse') $$, '23514', NULL, 'an unknown reason is refused');

SELECT * FROM finish();
ROLLBACK;
