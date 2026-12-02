-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

BEGIN;
SELECT plan(14);

SELECT has_function('robotelos_platform_delete_account', ARRAY['uuid', 'uuid', 'text']);
SELECT is(has_function_privilege('robotelos_control', 'robotelos_platform_delete_account(uuid,uuid,text)', 'EXECUTE'), true, 'the control login may delete an account');
SELECT is(has_function_privilege('robotelos_app', 'robotelos_platform_delete_account(uuid,uuid,text)', 'EXECUTE'), false, 'a tenant login may not');

INSERT INTO robotelos_users (user_id, email) VALUES
 ('00000000-0000-0000-0000-0000000000a1', 'pd-admin@example.test'),
 ('00000000-0000-0000-0000-0000000000a2', 'pd-owner@example.test'),
 ('00000000-0000-0000-0000-0000000000a3', 'pd-member@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug, is_personal_account) VALUES
 ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000a2', 'Doomed Team', 'doomed-team', false),
 ('00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000a2', 'Owner personal', NULL, true);
INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES
 ('00000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-0000000000c1', 'owner'),
 ('00000000-0000-0000-0000-0000000000a3', '00000000-0000-0000-0000-0000000000c1', 'developer');
UPDATE robotelos_users SET active_account_id = '00000000-0000-0000-0000-0000000000c1' WHERE user_id = '00000000-0000-0000-0000-0000000000a3';
INSERT INTO personas(id, account_id, name, tone, knowledge_level, emotional_state) VALUES
 ('00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000c1', 'a caller', 'Polite', 'Beginner', 'Neutral');

SELECT throws_ok($$ SELECT robotelos_platform_delete_account('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000c1', 'another-slug') $$, '22023', NULL, 'the slug of the account must be typed to delete it');
SELECT throws_ok($$ SELECT robotelos_platform_delete_account('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000c2', '') $$, '22023', NULL, 'a personal account is not deleted here');
SELECT throws_ok($$ SELECT robotelos_platform_delete_account('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000dd', 'x') $$, 'P0002', NULL, 'an account that does not exist is not found');
SELECT is((SELECT count(*)::int FROM accounts WHERE id = '00000000-0000-0000-0000-0000000000c1'), 1, 'the refused attempts left the account alone');

SELECT throws_ok($$ SELECT robotelos_platform_delete_account('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000c1', 'doomed-team') $$, '55000', 'the account still owns: personas. Delete what it owns first.', 'an account that owns a persona is refused, with what it owns');
DELETE FROM personas WHERE id = '00000000-0000-0000-0000-0000000000e1';

SELECT lives_ok($$ SELECT robotelos_platform_delete_account('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000c1', 'doomed-team') $$, 'the account is deleted with its slug once it owns nothing');
SELECT is((SELECT count(*)::int FROM accounts WHERE id = '00000000-0000-0000-0000-0000000000c1'), 0, 'the account is gone');
SELECT is((SELECT count(*)::int FROM accounts_memberships WHERE account_id = '00000000-0000-0000-0000-0000000000c1'), 0, 'with its memberships');
SELECT is((SELECT active_account_id FROM robotelos_users WHERE user_id = '00000000-0000-0000-0000-0000000000a3'), NULL, 'a member whose active account it was has none now');
SELECT is((SELECT count(*)::int FROM accounts WHERE id = '00000000-0000-0000-0000-0000000000c2'), 1, 'the personal account of its owner is untouched');
SELECT is((SELECT detail ->> 'slug' || ':' || (detail ->> 'members') FROM audit_events WHERE account_id IS NULL AND action = 'platform.account.delete' AND actor_user_id = '00000000-0000-0000-0000-0000000000a1'), 'doomed-team:2', 'the deletion is kept in the platform trail, which no account owns, with its name and members');
SELECT * FROM finish();
ROLLBACK;
