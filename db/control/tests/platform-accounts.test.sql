-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

BEGIN;
SELECT plan(13);

SELECT has_function('robotelos_platform_list_accounts', ARRAY['text', 'text', 'integer', 'integer']);
SELECT has_function('robotelos_platform_account', ARRAY['uuid']);
SELECT has_function('robotelos_platform_account_members', ARRAY['uuid']);
SELECT is(has_function_privilege('robotelos_control', 'robotelos_platform_list_accounts(text,text,integer,integer)', 'EXECUTE'), true, 'the control login may list accounts');
SELECT is(has_function_privilege('robotelos_app', 'robotelos_platform_list_accounts(text,text,integer,integer)', 'EXECUTE'), false, 'a tenant login may not');
SELECT is(has_function_privilege('robotelos_app', 'robotelos_platform_account_members(uuid)', 'EXECUTE'), false, 'nor read the members of any account');

INSERT INTO robotelos_users (user_id, email, display_name) VALUES
 ('00000000-0000-0000-0000-0000000000f1', 'pa-owner@example.test', 'Pat Owner'),
 ('00000000-0000-0000-0000-0000000000f2', 'pa-member@example.test', 'Max Member');
INSERT INTO accounts (id, primary_owner_user_id, name, slug, is_personal_account) VALUES
 ('00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000f1', 'Pat personal', NULL, true),
 ('00000000-0000-0000-0000-0000000000e2', '00000000-0000-0000-0000-0000000000f1', 'Platform Team Zeta', 'platform-team-zeta', false);
INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES
 ('00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000e2', 'owner'),
 ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000e2', 'developer');

SELECT is((SELECT count(*)::int FROM robotelos_platform_list_accounts('platform team zeta', 'all', 10, 0)), 1, 'a search by name finds the team, ignoring case');
SELECT is((SELECT count(*)::int FROM robotelos_platform_list_accounts('pa-owner@example.test', 'all', 10, 0)), 2, 'a search by the owner email finds both accounts of the owner');
SELECT is((SELECT count(*)::int FROM robotelos_platform_list_accounts('pa-owner@example.test', 'personal', 10, 0)), 1, 'the type filter keeps personal accounts only');
SELECT is((SELECT total FROM robotelos_platform_list_accounts('pa-owner@example.test', 'all', 1, 0) LIMIT 1), 2::bigint, 'the total counts every match, not one page');
SELECT is((SELECT members FROM robotelos_platform_account('00000000-0000-0000-0000-0000000000e2')), 2::bigint, 'an account knows its member count');
SELECT is((SELECT array_agg(email || ':' || account_role ORDER BY email) FROM robotelos_platform_account_members('00000000-0000-0000-0000-0000000000e2')),
  ARRAY['pa-member@example.test:developer', 'pa-owner@example.test:owner'], 'the members come with their roles');
SELECT is((SELECT is_primary_owner FROM robotelos_platform_account_members('00000000-0000-0000-0000-0000000000e2') WHERE email = 'pa-owner@example.test'), true, 'the primary owner is marked');
SELECT * FROM finish();
ROLLBACK;
