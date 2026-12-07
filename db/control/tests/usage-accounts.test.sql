-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: usage.read, usage_customers and usage_allowances (migration 20261204120000, ADR 0041).

BEGIN;

SELECT plan(13);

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
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
