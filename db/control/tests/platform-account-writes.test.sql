-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

BEGIN;
SELECT plan(20);

SELECT has_function('robotelos_platform_create_team_account', ARRAY['uuid', 'text', 'text', 'text']);
SELECT has_function('robotelos_platform_create_team_account', ARRAY['uuid', 'text', 'text', 'text', 'text']);
SELECT is(has_function_privilege('robotelos_control', 'robotelos_platform_create_team_account(uuid,text,text,text,text)', 'EXECUTE'), true, 'the control login may create a team account with a kind');
SELECT is(has_function_privilege('robotelos_app', 'robotelos_platform_create_team_account(uuid,text,text,text,text)', 'EXECUTE'), false, 'a tenant login may not');
SELECT has_function('robotelos_platform_invite', ARRAY['uuid', 'uuid', 'text', 'text', 'bytea']);
SELECT is(has_function_privilege('robotelos_control', 'robotelos_platform_create_team_account(uuid,text,text,text)', 'EXECUTE'), true, 'the control login may create a team account');
SELECT is(has_function_privilege('robotelos_app', 'robotelos_platform_create_team_account(uuid,text,text,text)', 'EXECUTE'), false, 'a tenant login may not');
SELECT is(has_function_privilege('robotelos_app', 'robotelos_platform_invite(uuid,uuid,text,text,bytea)', 'EXECUTE'), false, 'nor invite on behalf of the platform');

INSERT INTO robotelos_users (user_id, email, display_name) VALUES
 ('00000000-0000-0000-0000-0000000000b1', 'pw-admin@example.test', 'Ada Admin'),
 ('00000000-0000-0000-0000-0000000000b2', 'pw-owner@example.test', 'Owen Owner');
INSERT INTO accounts (id, primary_owner_user_id, name, slug, is_personal_account) VALUES
 ('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000b2', 'Owen personal', NULL, true);

SELECT lives_ok($$ SELECT robotelos_platform_create_team_account('00000000-0000-0000-0000-0000000000b1', 'Walnut Team', 'walnut-team', 'PW-Owner@Example.test') $$, 'a team account is created for an existing user, found by email ignoring case');
SELECT is((SELECT a.primary_owner_user_id::text FROM accounts a WHERE a.slug = 'walnut-team'), '00000000-0000-0000-0000-0000000000b2', 'the user is the primary owner');
SELECT is((SELECT m.account_role::text FROM accounts_memberships m JOIN accounts a ON a.id = m.account_id WHERE a.slug = 'walnut-team' AND m.user_id = '00000000-0000-0000-0000-0000000000b2'), 'owner', 'and an owner member');
SELECT is((SELECT count(*)::int FROM audit_events e JOIN accounts a ON a.id = e.account_id WHERE a.slug = 'walnut-team' AND e.action = 'platform.account.create' AND e.actor_user_id = '00000000-0000-0000-0000-0000000000b1'), 1, 'the platform administrator who did it is in the trail of the account');
SELECT throws_ok($$ SELECT robotelos_platform_create_team_account('00000000-0000-0000-0000-0000000000b1', 'Nobody Team', 'nobody-team', 'missing@example.test') $$, 'P0002', NULL, 'an owner that does not exist is refused');
SELECT throws_ok($$ SELECT robotelos_platform_create_team_account('00000000-0000-0000-0000-0000000000b1', 'Again', 'walnut-team', 'pw-owner@example.test') $$, '23505', NULL, 'a slug in use is refused');
SELECT throws_ok($$ SELECT robotelos_platform_create_team_account('00000000-0000-0000-0000-0000000000b1', 'Bad', 'Bad Slug!', 'pw-owner@example.test') $$, '22023', NULL, 'a slug with other characters than lowercase letters, digits and hyphens is refused');

SELECT is((SELECT count(*)::int FROM robotelos_platform_invite('00000000-0000-0000-0000-0000000000b1', (SELECT id FROM accounts WHERE slug = 'walnut-team'), 'New.Person@Example.test', 'developer', decode(repeat('aa', 32), 'hex'))), 1, 'an invitation is created');
SELECT is((SELECT count(*)::int FROM invitations i JOIN accounts a ON a.id = i.account_id WHERE a.slug = 'walnut-team' AND lower(i.email) = 'new.person@example.test' AND i.status = 'pending' AND i.role = 'developer'), 1, 'one pending invitation for the email');
SELECT lives_ok($$ SELECT * FROM robotelos_platform_invite('00000000-0000-0000-0000-0000000000b1', (SELECT id FROM accounts WHERE slug = 'walnut-team'), 'new.person@example.test', 'maintainer', decode(repeat('bb', 32), 'hex')) $$, 'inviting the same email again refreshes the invitation');
SELECT is((SELECT array_agg(i.role::text) FROM invitations i JOIN accounts a ON a.id = i.account_id WHERE a.slug = 'walnut-team' AND i.status = 'pending'), ARRAY['maintainer'], 'with the new role, and still one pending');
SELECT throws_ok($$ SELECT * FROM robotelos_platform_invite('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'x@example.test', 'developer', decode(repeat('cc', 32), 'hex')) $$, '22023', NULL, 'a personal account cannot be invited to');
SELECT * FROM finish();
ROLLBACK;
