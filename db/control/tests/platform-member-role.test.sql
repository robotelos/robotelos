-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

BEGIN;
SELECT plan(10);

SELECT has_function('robotelos_platform_update_member_role', ARRAY['uuid', 'uuid', 'uuid', 'text']);
SELECT is(has_function_privilege('robotelos_control', 'robotelos_platform_update_member_role(uuid,uuid,uuid,text)', 'EXECUTE'), true, 'the control login may change a role');
SELECT is(has_function_privilege('robotelos_app', 'robotelos_platform_update_member_role(uuid,uuid,uuid,text)', 'EXECUTE'), false, 'a tenant login may not');

INSERT INTO robotelos_users (user_id, email) VALUES
 ('00000000-0000-0000-0000-0000000000a1', 'mr-admin@example.test'),
 ('00000000-0000-0000-0000-0000000000a2', 'mr-owner@example.test'),
 ('00000000-0000-0000-0000-0000000000a3', 'mr-member@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug, is_personal_account) VALUES
 ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000a2', 'Role Team', 'role-team', false),
 ('00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000a2', 'Owner personal', NULL, true);
INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES
 ('00000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-0000000000c1', 'owner'),
 ('00000000-0000-0000-0000-0000000000a3', '00000000-0000-0000-0000-0000000000c1', 'developer'),
 ('00000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-0000000000c2', 'owner');

SELECT lives_ok($$ SELECT robotelos_platform_update_member_role('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000a3', 'maintainer') $$, 'a role is changed');
SELECT is((SELECT account_role::text FROM accounts_memberships WHERE account_id = '00000000-0000-0000-0000-0000000000c1' AND user_id = '00000000-0000-0000-0000-0000000000a3'), 'maintainer', 'the member has the new role');
SELECT is((SELECT detail ->> 'from' || '>' || (detail ->> 'to') FROM audit_events WHERE account_id = '00000000-0000-0000-0000-0000000000c1' AND action = 'platform.account.member_role'), 'developer>maintainer', 'the change is in the audit trail of the account, with both roles');
SELECT throws_ok($$ SELECT robotelos_platform_update_member_role('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000a2', 'developer') $$, '22023', NULL, 'the primary owner keeps the owner role');
SELECT throws_ok($$ SELECT robotelos_platform_update_member_role('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000a2', 'developer') $$, '22023', NULL, 'a personal account has no roles to change');
SELECT throws_ok($$ SELECT robotelos_platform_update_member_role('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000a3', 'emperor') $$, '22023', NULL, 'a role that does not exist is refused');
SELECT throws_ok($$ SELECT robotelos_platform_update_member_role('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000a1', 'developer') $$, 'P0002', NULL, 'someone who is not a member is not found');
SELECT * FROM finish();
ROLLBACK;
