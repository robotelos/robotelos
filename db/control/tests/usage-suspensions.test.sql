-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: usage_suspensions (migration 20261206150000, ADR 0041, review of 2026-12-06).
--   * a suspension is its own row, so it does not depend on an allowance row,
--   * it needs a reason, one row per account, and goes with the account,
--   * only the control role reaches it.

BEGIN;

SELECT plan(11);

INSERT INTO robotelos_users (user_id, email) VALUES ('00000000-0000-0000-0000-0000000000a1', 'owner1@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'One', 'one');

SELECT has_table('usage_suspensions');
SELECT col_is_pk('usage_suspensions', ARRAY['account_id']);
SELECT col_has_check('usage_suspensions', 'reason', 'a suspension needs a reason');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
      AND c.relname = 'usage_suspensions' AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced');
SELECT policies_are('usage_suspensions', ARRAY['control_all']);
SELECT table_privs_are('usage_suspensions', 'robotelos_control', ARRAY['SELECT', 'INSERT', 'UPDATE', 'DELETE'], 'the control role manages it');
SELECT table_privs_are('usage_suspensions', 'robotelos_app', ARRAY[]::text[], 'the tenants login has no right on it');

SELECT lives_ok($$ INSERT INTO usage_suspensions (account_id, reason) VALUES ('00000000-0000-0000-0000-0000000000b1', 'abuse') $$,
  'an account is suspended without any allowance row');
SELECT throws_ok($$ INSERT INTO usage_suspensions (account_id, reason) VALUES ('00000000-0000-0000-0000-0000000000b1', 'again') $$,
  '23505', NULL, 'one suspension per account');
SELECT throws_ok($$ UPDATE usage_suspensions SET reason = '' $$, '23514', NULL, 'an empty reason is refused');

DELETE FROM accounts WHERE id = '00000000-0000-0000-0000-0000000000b1';
SELECT is_empty($$ SELECT 1 FROM usage_suspensions $$, 'the suspension goes with the account');

SELECT * FROM finish();
ROLLBACK;
