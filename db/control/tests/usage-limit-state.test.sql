-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the limit state the control plane publishes (migration 20261206140000, ADR 0041 slice S6, Q13).
--   * the control role replaces it, a fleet reads the accounts it was granted and the time, and writes nothing,
--   * a reason other than '' or 'suspended' is refused.

BEGIN;

SELECT plan(14);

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
INSERT INTO usage_limit_state (account_id, reason) VALUES
  ('00000000-0000-0000-0000-0000000000b1', 'suspended'),
  ('00000000-0000-0000-0000-0000000000b2', '');
INSERT INTO usage_limit_meta (computed_at) VALUES ('2026-12-06 10:00:00+00');

SELECT has_table('usage_limit_state');
SELECT has_table('usage_limit_meta');
SELECT col_is_pk('usage_limit_state', ARRAY['account_id']);
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
      AND c.relname IN ('usage_limit_state', 'usage_limit_meta') AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on both tables');
SELECT policies_are('usage_limit_state', ARRAY['control_all', 'fleet_granted']);
SELECT policies_are('usage_limit_meta', ARRAY['control_all', 'fleet_read']);
SELECT table_privs_are('usage_limit_state', 'robotelos_fleet', ARRAY['SELECT'], 'a fleet only reads');
SELECT throws_ok($$ UPDATE usage_limit_state SET reason = 'abuse' $$, '23514', NULL, 'an unknown reason is refused');

SET LOCAL ROLE robotelos_fleet;
SELECT set_config('robotelos.fleet_id', '00000000-0000-0000-0000-0000000000f1', true);
SELECT is((SELECT count(*)::int FROM usage_limit_state), 1, 'a fleet reads the limit of the account it was granted');
SELECT is((SELECT account_id::text FROM usage_limit_state), '00000000-0000-0000-0000-0000000000b1', 'and not the other');
SELECT is((SELECT count(*)::int FROM usage_limit_meta), 1, 'a fleet reads the time of the state');
SELECT throws_ok($$ DELETE FROM usage_limit_state $$, '42501', NULL, 'a fleet deletes nothing');
SELECT throws_ok($$ UPDATE usage_limit_meta SET computed_at = now() $$, '42501', NULL, 'a fleet does not set the time');
RESET ROLE;

SELECT is((SELECT count(*)::int FROM usage_limit_state), 2, 'the control role (the test owner) sees both');

SELECT * FROM finish();
ROLLBACK;
