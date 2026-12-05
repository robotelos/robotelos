-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: robotelos_usage_member_budgets_in_force (migration 20261206100000, ADR 0038 slice S6).

BEGIN;

SELECT plan(6);

SELECT has_function('robotelos_usage_member_budgets_in_force', 'the definer function exists');
SELECT function_privs_are('robotelos_usage_member_budgets_in_force', ARRAY[]::text[], 'robotelos_control', ARRAY['EXECUTE'], 'the control role runs it');
SELECT function_privs_are('robotelos_usage_member_budgets_in_force', ARRAY[]::text[], 'robotelos_app', ARRAY[]::text[], 'the tenants login does not');

INSERT INTO robotelos_users (user_id, email) VALUES
  ('00000000-0000-0000-0000-0000000000c1', 'in@example.test'),
  ('00000000-0000-0000-0000-0000000000c2', 'gone@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug, audience) VALUES
  ('00000000-0000-0000-0000-0000000000d1', '00000000-0000-0000-0000-0000000000c1', 'Members', 'm', 'members'),
  ('00000000-0000-0000-0000-0000000000d2', '00000000-0000-0000-0000-0000000000c1', 'Customers', 'c', 'customers');
INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES
  ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000d1', 'owner'),
  ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000d2', 'owner');
INSERT INTO usage_member_budgets (account_id, member_id, credits) VALUES
  ('00000000-0000-0000-0000-0000000000d1', '00000000-0000-0000-0000-0000000000c1', 5),
  ('00000000-0000-0000-0000-0000000000d1', '00000000-0000-0000-0000-0000000000c2', 7),
  ('00000000-0000-0000-0000-0000000000d2', '00000000-0000-0000-0000-0000000000c1', 9);

SELECT results_eq(
  $$ SELECT account_id::text, member_id::text, credits FROM robotelos_usage_member_budgets_in_force() $$,
  $$ VALUES ('00000000-0000-0000-0000-0000000000d1', '00000000-0000-0000-0000-0000000000c1', 5::bigint) $$,
  'only a budget of a member who still belongs to an account for members counts');

DELETE FROM accounts_memberships WHERE user_id = '00000000-0000-0000-0000-0000000000c1' AND account_id = '00000000-0000-0000-0000-0000000000d1';
SELECT is_empty($$ SELECT 1 FROM robotelos_usage_member_budgets_in_force() $$, 'a member who left no longer counts');

SELECT is((SELECT prosecdef FROM pg_proc WHERE proname = 'robotelos_usage_member_budgets_in_force'), true, 'it is a definer function');

SELECT * FROM finish();
ROLLBACK;
