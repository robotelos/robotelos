-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: usage.read, usage_customers and usage_allowances (migration 20261217170200, ADR 0041), and the apply state and claim of
-- an allowance (migration 20261218110000, robotelos/robotelos#764).

BEGIN;

SELECT plan(24);

SELECT results_eq(
  $$ SELECT role::text FROM role_permissions WHERE permission = 'usage.read' ORDER BY role $$,
  $$ VALUES ('maintainer'), ('owner') $$,
  'usage.read belongs to owners and maintainers only (not developer, reporter or operator)');

SELECT has_table('usage_customers');
SELECT has_table('usage_allowances');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
      AND c.relname IN ('usage_customers', 'usage_allowances') AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on both tables');
SELECT policies_are('usage_customers', ARRAY['control_all']);
SELECT policies_are('usage_allowances', ARRAY['control_all']);
SELECT table_privs_are('usage_customers', 'robotelos_app', ARRAY[]::text[], 'an account login reaches neither table directly');
SELECT table_privs_are('usage_allowances', 'robotelos_app', ARRAY[]::text[], 'an account login cannot set its own allowance');
SELECT columns_are('usage_allowances', ARRAY['account_id', 'credits', 'version', 'suspended', 'suspended_reason', 'suspended_at',
  'updated_by', 'created_at', 'updated_at', 'apply_seq', 'applied_seq', 'refused_seq', 'claim_token', 'claim_until',
  'next_attempt_at', 'attempts', 'last_error'], 'an allowance carries its apply sequence, its claim and its back-off');
SELECT col_default_is('usage_allowances', 'applied_seq', '0', 'a new row is not applied until the meter confirms it');
SELECT table_privs_are('usage_allowances', 'robotelos_control', ARRAY['SELECT', 'INSERT', 'UPDATE', 'DELETE'],
  'the control role, which the usage role connects as, claims and records; the grants are unchanged');

INSERT INTO robotelos_users (user_id, email) VALUES ('00000000-0000-0000-0000-0000000000a1', 'owner1@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'One', 'one');

SET LOCAL ROLE robotelos_control;
SELECT lives_ok($$ INSERT INTO usage_customers (account_id, customer_key) VALUES ('00000000-0000-0000-0000-0000000000b1', 'acct:00000000-0000-0000-0000-0000000000b1') $$,
  'the control role creates the customer of an account');
SELECT throws_ok($$ INSERT INTO usage_customers (account_id, customer_key, state) VALUES ('00000000-0000-0000-0000-0000000000b1', 'x', 'ready') $$,
  '23505', NULL, 'an account has one customer');
SELECT throws_ok($$ INSERT INTO usage_allowances (account_id, credits, suspended_reason) VALUES ('00000000-0000-0000-0000-0000000000b1', 10, 'why') $$,
  '23514', NULL, 'a suspension reason without a suspension is refused');
SELECT lives_ok($$ INSERT INTO usage_allowances (account_id, credits) VALUES ('00000000-0000-0000-0000-0000000000b1', 0) $$,
  'an allowance of zero is an allowance (zero), not the absence of one');
SELECT throws_ok($$ INSERT INTO usage_allowances (account_id, credits) VALUES ('00000000-0000-0000-0000-0000000000b1', -1) $$,
  '23514', NULL, 'a negative allowance is refused');
SELECT is((SELECT (apply_seq, applied_seq, refused_seq IS NULL, claim_token IS NULL) FROM usage_allowances
  WHERE account_id = '00000000-0000-0000-0000-0000000000b1'), ROW(1::bigint, 0::bigint, true, true),
  'a new allowance waits for the meter: apply_seq 1, applied_seq 0, not refused, not claimed');
SELECT lives_ok($$ UPDATE usage_allowances SET claim_token = gen_random_uuid(), claim_until = now() + interval '75 seconds'
  WHERE account_id = '00000000-0000-0000-0000-0000000000b1' $$, 'the control role claims an allowance');
SELECT throws_ok($$ UPDATE usage_allowances SET claim_until = NULL WHERE account_id = '00000000-0000-0000-0000-0000000000b1' $$,
  '23514', NULL, 'a claim has its token and its end, or neither');
SELECT lives_ok($$ UPDATE usage_allowances SET applied_seq = apply_seq, claim_token = NULL, claim_until = NULL
  WHERE account_id = '00000000-0000-0000-0000-0000000000b1' $$, 'the control role records the meter''s confirmation');
SELECT throws_ok($$ UPDATE usage_allowances SET applied_seq = apply_seq + 1 WHERE account_id = '00000000-0000-0000-0000-0000000000b1' $$,
  '23514', NULL, 'no row is applied ahead of what was saved');
SELECT throws_ok($$ UPDATE usage_allowances SET refused_seq = apply_seq + 1 WHERE account_id = '00000000-0000-0000-0000-0000000000b1' $$,
  '23514', NULL, 'no row is refused ahead of what was saved');
SELECT throws_ok($$ UPDATE usage_allowances SET attempts = -1 WHERE account_id = '00000000-0000-0000-0000-0000000000b1' $$,
  '23514', NULL, 'attempts are not negative');
SELECT throws_ok($$ UPDATE usage_allowances SET apply_seq = 0, applied_seq = 0 WHERE account_id = '00000000-0000-0000-0000-0000000000b1' $$,
  '23514', NULL, 'apply_seq starts at one');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
