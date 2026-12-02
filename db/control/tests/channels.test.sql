-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

BEGIN;
SELECT plan(17);

SELECT has_table('workspace_channels');
SELECT has_function('robotelos_create_default_channels', ARRAY['uuid']);
SELECT is_empty($$ SELECT relname FROM pg_class WHERE relname = 'workspace_channels' AND NOT (relrowsecurity AND relforcerowsecurity) $$,
  'workspace channels force row level security');
SELECT policies_are('workspace_channels',
  ARRAY['workspace_channels_select','workspace_channels_insert','workspace_channels_update','workspace_channels_delete','workspace_channels_seed'],
  'workspace channels have explicit policies for every command and the seed');
SELECT is((SELECT count(*)::int FROM role_permissions WHERE permission = 'channels.read'), 5, 'every role can read channels');
SELECT is((SELECT array_agg(role ORDER BY role) FROM role_permissions WHERE permission = 'channels.manage'),
  ARRAY['maintainer','owner']::varchar[], 'channel managers are owners and maintainers');

INSERT INTO robotelos_users (user_id, email) VALUES
 ('00000000-0000-0000-0000-0000000000e1', 'ch-owner@example.test'),
 ('00000000-0000-0000-0000-0000000000e2', 'ch-dev@example.test'),
 ('00000000-0000-0000-0000-0000000000e3', 'ch-reporter@example.test'),
 ('00000000-0000-0000-0000-0000000000e4', 'ch-outsider@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES
 ('00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000e1', 'Channel account', 'channel-account'),
 ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000e4', 'Other channel account', 'other-channel-account');
INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES
 ('00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000f1', 'owner'),
 ('00000000-0000-0000-0000-0000000000e2', '00000000-0000-0000-0000-0000000000f1', 'developer'),
 ('00000000-0000-0000-0000-0000000000e3', '00000000-0000-0000-0000-0000000000f1', 'reporter'),
 ('00000000-0000-0000-0000-0000000000e4', '00000000-0000-0000-0000-0000000000f2', 'owner');

SELECT is((SELECT array_agg(channel_key ORDER BY sort_order) FROM workspace_channels WHERE account_id = '00000000-0000-0000-0000-0000000000f1'),
  ARRAY['app','web','phone','ivr'], 'a new account starts with the four default channels');
SELECT lives_ok($$ SELECT robotelos_create_default_channels('00000000-0000-0000-0000-0000000000f1') $$, 'seeding twice is harmless');
SELECT is((SELECT count(*)::int FROM workspace_channels WHERE account_id = '00000000-0000-0000-0000-0000000000f1'), 4, 'seeding twice adds nothing');

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000f1', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000e1', true);
SELECT lives_ok($$ INSERT INTO workspace_channels (account_id, channel_key, display_name, sort_order) VALUES ('00000000-0000-0000-0000-0000000000f1', 'slack', 'Slack', 40) $$, 'an owner adds a channel');
SELECT throws_ok($$ INSERT INTO workspace_channels (account_id, channel_key, display_name) VALUES ('00000000-0000-0000-0000-0000000000f1', 'slack', 'Slack again') $$, '23505', NULL, 'a key is unique in an account');
SELECT throws_ok($$ INSERT INTO workspace_channels (account_id, channel_key, display_name) VALUES ('00000000-0000-0000-0000-0000000000f1', 'Bad-Key', 'Bad') $$, '23514', NULL, 'a key is lowercase letters, digits and underscores');

SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000e2', true);
SELECT is((SELECT count(*)::int FROM workspace_channels), 5, 'a developer reads the channels of the account');
SELECT throws_ok($$ INSERT INTO workspace_channels (account_id, channel_key, display_name) VALUES ('00000000-0000-0000-0000-0000000000f1', 'teams', 'Teams') $$, '42501', NULL, 'a developer cannot add a channel');
SELECT is_empty($$ UPDATE workspace_channels SET display_name = 'Changed' RETURNING 1 $$, 'a developer cannot change a channel');

SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000e3', true);
SELECT is_empty($$ DELETE FROM workspace_channels RETURNING 1 $$, 'a reporter cannot delete a channel');

SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000f2', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000e4', true);
SELECT is((SELECT count(*)::int FROM workspace_channels WHERE channel_key = 'slack'), 0, 'another account does not see the channel');
SELECT * FROM finish();
ROLLBACK;
