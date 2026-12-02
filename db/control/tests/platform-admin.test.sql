-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

BEGIN;
SELECT plan(8);

SELECT has_function('robotelos_platform_account_counts', ARRAY[]::name[]);
SELECT is((SELECT prosecdef FROM pg_proc WHERE proname = 'robotelos_platform_account_counts'), true, 'the counts are read with the rights of the owner, not of the caller');
SELECT is(has_function_privilege('robotelos_control', 'robotelos_platform_account_counts()', 'EXECUTE'), true, 'the control login may read the counts');
SELECT is(has_function_privilege('robotelos_app', 'robotelos_platform_account_counts()', 'EXECUTE'), false, 'a tenant login may not');
SELECT is(has_function_privilege('public', 'robotelos_platform_account_counts()', 'EXECUTE'), false, 'nobody else may');

INSERT INTO robotelos_users (user_id, email) VALUES
 ('00000000-0000-0000-0000-0000000000c1', 'count-owner@example.test'),
 ('00000000-0000-0000-0000-0000000000c2', 'count-other@example.test');
CREATE TEMP TABLE before_counts AS SELECT personal, team FROM robotelos_platform_account_counts();
INSERT INTO accounts (id, primary_owner_user_id, name, slug, is_personal_account) VALUES
 ('00000000-0000-0000-0000-0000000000d1', '00000000-0000-0000-0000-0000000000c1', 'Personal one', NULL, true),
 ('00000000-0000-0000-0000-0000000000d2', '00000000-0000-0000-0000-0000000000c1', 'Team one', 'count-team-one', false),
 ('00000000-0000-0000-0000-0000000000d3', '00000000-0000-0000-0000-0000000000c2', 'Team two', 'count-team-two', false);

SELECT is((SELECT personal FROM robotelos_platform_account_counts()) - (SELECT personal FROM before_counts), 1::bigint, 'a personal account is counted as one user');
SELECT is((SELECT team FROM robotelos_platform_account_counts()) - (SELECT team FROM before_counts), 2::bigint, 'team accounts are counted as teams');
SELECT is((SELECT count(*)::int FROM robotelos_platform_account_counts()), 1, 'one row comes back');
SELECT * FROM finish();
ROLLBACK;
