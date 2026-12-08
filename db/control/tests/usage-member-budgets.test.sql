-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the workspace kind, usage.manage and usage_member_budgets (migration 20261206090000, ADR 0041 slice S5).

BEGIN;

SELECT plan(10);

SELECT results_eq(
  $$ SELECT role::text FROM role_permissions WHERE permission = 'usage.manage' ORDER BY role $$,
  $$ VALUES ('owner') $$,
  'usage.manage belongs to owners only');

SELECT col_not_null('accounts', 'kind', 'every account has a kind');
SELECT col_default_is('accounts', 'kind', 'members', 'an account is for members unless it was created for customers');
SELECT has_trigger('accounts', 'accounts_kind_immutable', 'the kind is guarded by a trigger');

INSERT INTO robotelos_users (user_id, email) VALUES ('00000000-0000-0000-0000-0000000000a1', 'aud@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, is_personal_account)
  VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'A', true);

SELECT throws_ok(
  $$ UPDATE accounts SET kind = 'customers' WHERE id = '00000000-0000-0000-0000-0000000000b1' $$,
  '23514', NULL, 'the kind cannot change after creation');
SELECT throws_ok(
  $$ INSERT INTO accounts (id, primary_owner_user_id, name, slug, kind) VALUES ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000a1', 'B', 'b', 'everyone') $$,
  '23514', NULL, 'an unknown kind is refused');
SELECT lives_ok(
  $$ UPDATE accounts SET name = 'Renamed' WHERE id = '00000000-0000-0000-0000-0000000000b1' $$,
  'other columns still change');

SELECT table_privs_are('usage_member_budgets', 'robotelos_control', ARRAY['SELECT', 'INSERT', 'UPDATE', 'DELETE'], 'the control role manages budgets');
SELECT policies_are('usage_member_budgets', ARRAY['control_all'], 'one policy: the control role');

INSERT INTO usage_member_budgets (account_id, member_id, credits)
  VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 5);
SELECT throws_ok(
  $$ INSERT INTO usage_member_budgets (account_id, member_id, credits) VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 6) $$,
  '23505', NULL, 'a member has one budget per account');

SELECT * FROM finish();
ROLLBACK;
