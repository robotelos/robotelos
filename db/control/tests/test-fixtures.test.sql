-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

BEGIN;
SELECT plan(35);

SELECT has_table('personas');
SELECT has_table('mock_users');
SELECT has_index('personas', 'personas_account_name_idx', 'a persona name is unique in its account, team and personal alike');
SELECT hasnt_index('personas', 'personas_team_name_idx', 'the per-scope team name index is gone');
SELECT hasnt_index('personas', 'personas_personal_name_idx', 'the per-scope personal name index is gone');
SELECT has_index('mock_users', 'mock_users_team_linked_auth_idx', 'team linked principals are unique only among team mock users');
SELECT has_index('mock_users', 'mock_users_personal_linked_auth_idx', 'personal linked principals are unique per owner');
SELECT is_empty($$ SELECT relname FROM pg_class WHERE relname IN ('personas','mock_users') AND NOT (relrowsecurity AND relforcerowsecurity) $$,
  'both fixture tables force row level security');
SELECT policies_are('personas', ARRAY['personas_select','personas_insert','personas_update','personas_delete'],'personas has explicit account/scope policies for all commands');
SELECT policies_are('mock_users', ARRAY['mock_users_select','mock_users_insert','mock_users_update','mock_users_delete'],'mock users have explicit account/scope policies for all commands');
SELECT is((SELECT count(*)::int FROM role_permissions WHERE permission='personas.read'),5,'all roles can read personas');
SELECT is((SELECT array_agg(role ORDER BY role) FROM role_permissions WHERE permission='personas.manage'),ARRAY['developer','maintainer','owner']::varchar[],'fixture managers are owners, maintainers and developers');
SELECT is((SELECT count(*)::int FROM role_permissions WHERE permission='tests.read'),5,'all roles can read mock users');
SELECT is((SELECT array_agg(role ORDER BY role) FROM role_permissions WHERE permission='tests.manage'),ARRAY['developer','maintainer','owner']::varchar[],'test fixture managers are owners, maintainers and developers');

INSERT INTO robotelos_users (user_id,email) VALUES
 ('00000000-0000-0000-0000-0000000000a1','fx-owner@example.test'),
 ('00000000-0000-0000-0000-0000000000a2','fx-dev@example.test'),
 ('00000000-0000-0000-0000-0000000000a3','fx-reporter@example.test'),
 ('00000000-0000-0000-0000-0000000000a4','fx-outsider@example.test');
INSERT INTO accounts (id,primary_owner_user_id,name,slug) VALUES
 ('00000000-0000-0000-0000-0000000000b1','00000000-0000-0000-0000-0000000000a1','Fixture account','fixture-account'),
 ('00000000-0000-0000-0000-0000000000b2','00000000-0000-0000-0000-0000000000a4','Other account','other-account');
INSERT INTO accounts_memberships (user_id,account_id,account_role) VALUES
 ('00000000-0000-0000-0000-0000000000a1','00000000-0000-0000-0000-0000000000b1','owner'),
 ('00000000-0000-0000-0000-0000000000a2','00000000-0000-0000-0000-0000000000b1','developer'),
 ('00000000-0000-0000-0000-0000000000a3','00000000-0000-0000-0000-0000000000b1','reporter'),
 ('00000000-0000-0000-0000-0000000000a4','00000000-0000-0000-0000-0000000000b2','owner');
INSERT INTO personas(id,account_id,name,scope,owner_user_id,tone,knowledge_level,emotional_state) VALUES
 ('00000000-0000-0000-0000-0000000000c1','00000000-0000-0000-0000-0000000000b1','team caller','team',NULL,'Professional','Intermediate','Neutral'),
 ('00000000-0000-0000-0000-0000000000c2','00000000-0000-0000-0000-0000000000b1','private caller','personal','00000000-0000-0000-0000-0000000000a2','Polite','Beginner','Confused');
INSERT INTO mock_users(id,account_id,name,user_id,actor_kind) VALUES
 ('00000000-0000-0000-0000-0000000000d1','00000000-0000-0000-0000-0000000000b1','Test account member','test-member','account_member');
INSERT INTO mock_users(id,account_id,name,user_id,actor_kind,scope,owner_user_id) VALUES
 ('00000000-0000-0000-0000-0000000000d2','00000000-0000-0000-0000-0000000000b1','Private customer','customer-one','customer','personal','00000000-0000-0000-0000-0000000000a2');
SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id','00000000-0000-0000-0000-0000000000b1',true);
SELECT set_config('robotelos.user_id','00000000-0000-0000-0000-0000000000a2',true);
SELECT is((SELECT count(*)::int FROM personas),2,'a developer sees team and own personal personas');
SELECT is((SELECT count(*)::int FROM mock_users),2,'a developer sees team and own personal mock users');
SELECT is((SELECT count(*)::int FROM personas WHERE id='00000000-0000-0000-0000-0000000000c2'),1,'the personal persona is visible to its owner');

SELECT lives_ok($$ INSERT INTO personas(account_id,name,tone,knowledge_level,emotional_state) VALUES ('00000000-0000-0000-0000-0000000000b1','new persona','Direct','Expert','Neutral') $$,'developer creates a team persona');
SELECT lives_ok($$ INSERT INTO mock_users(account_id,name,user_id,actor_kind) VALUES ('00000000-0000-0000-0000-0000000000b1','new mock user','new-user','customer') $$,'developer creates a team mock user');
SELECT throws_ok($$ INSERT INTO personas(account_id,name,scope,owner_user_id,tone,knowledge_level,emotional_state) VALUES ('00000000-0000-0000-0000-0000000000b1','someone else','personal','00000000-0000-0000-0000-0000000000a1','Direct','Expert','Neutral') $$,'42501',NULL,'personal resources cannot be created for another member');

SELECT lives_ok($$ INSERT INTO personas(account_id,name,language,tone,knowledge_level,emotional_state) VALUES ('00000000-0000-0000-0000-0000000000b1','german caller','German','Direct','Expert','Neutral') $$,'a German persona is accepted');
SELECT throws_ok($$ INSERT INTO personas(account_id,name,language,tone,knowledge_level,emotional_state) VALUES ('00000000-0000-0000-0000-0000000000b1','french caller','French','Direct','Expert','Neutral') $$,'23514',NULL,'a French persona is rejected');
SELECT lives_ok($$ INSERT INTO personas(account_id,name,tone,knowledge_level,emotional_state) VALUES ('00000000-0000-0000-0000-0000000000b1','unspecified caller','','','') $$,'tone, knowledge level and emotional state may be empty');
SELECT lives_ok($$ INSERT INTO personas(account_id,name) VALUES ('00000000-0000-0000-0000-0000000000b1','bare caller') $$,'a name is enough');
SELECT results_eq($$ SELECT tone,knowledge_level,emotional_state,traits,speech::text FROM personas WHERE name='bare caller' $$,
  $$ VALUES (''::text,''::text,''::text,'{}'::text[],'{}'::text) $$,'unspecified fields default to empty');
SELECT throws_ok($$ INSERT INTO personas(account_id,name,speech) VALUES ('00000000-0000-0000-0000-0000000000b1','list speech','[]') $$,'23514',NULL,'speech must be a JSON object');
SELECT throws_ok($$ INSERT INTO personas(account_id,name,tone) VALUES ('00000000-0000-0000-0000-0000000000b1','sarcastic caller','Sarcastic') $$,'23514',NULL,'an unknown tone is still rejected');
SELECT throws_ok($$ INSERT INTO personas(account_id,name,scope,owner_user_id) VALUES ('00000000-0000-0000-0000-0000000000b1','team caller','personal','00000000-0000-0000-0000-0000000000a2') $$,'23505',NULL,'a personal persona cannot take the name of a team persona');
SELECT throws_ok($$ UPDATE personas SET name='team caller' WHERE id='00000000-0000-0000-0000-0000000000c2' $$,'23505',NULL,'a persona cannot be renamed onto a taken name');

SELECT set_config('robotelos.user_id','00000000-0000-0000-0000-0000000000a1',true);
SELECT throws_ok($$ INSERT INTO personas(account_id,name) VALUES ('00000000-0000-0000-0000-0000000000b1','private caller') $$,'23505',NULL,'a team persona cannot take the name of another member''s personal persona');

SELECT set_config('robotelos.user_id','00000000-0000-0000-0000-0000000000a3',true);
SELECT is((SELECT count(*)::int FROM personas WHERE scope='personal'),0,'another member cannot read a personal persona');
SELECT is((SELECT count(*)::int FROM mock_users WHERE scope='personal'),0,'another member cannot read a personal mock user');
SELECT throws_ok($$ INSERT INTO mock_users(account_id,name,user_id) VALUES ('00000000-0000-0000-0000-0000000000b1','denied','denied-user') $$,'42501',NULL,'reporter cannot manage mock users');

SELECT set_config('robotelos.account_id','00000000-0000-0000-0000-0000000000b2',true);
SELECT is((SELECT count(*)::int FROM personas),0,'account switch hides prior account personas');

RESET ROLE;
SELECT lives_ok($$ INSERT INTO personas(account_id,name) VALUES ('00000000-0000-0000-0000-0000000000b2','team caller') $$,'another account may use a taken name');
SELECT * FROM finish();
ROLLBACK;
