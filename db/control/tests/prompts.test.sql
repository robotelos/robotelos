-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: prompts and their versions on the control chain (migration 20261118340000).
--
-- What these tests pin down, as the application role would experience it:
--   * what the UI's data model added to the tables (type, scope and owner, the output contract, the current version),
--   * both tables carry forced row level security with one policy per command; the catch-all account_isolation is
--     gone, because permissive policies are OR-ed and would void the rest,
--   * a personal prompt, and with it every one of its versions, is seen and changed by its owner only; the other
--     members of the account see nothing of it, and cannot tell that it exists,
--   * a name is unique in its account, team and personal alike (migration 20261211090508),
--   * only a role that holds prompts.manage writes, and only in its own account; every role reads,
--   * a version cannot be edited, cannot be deleted while its prompt lives, and cannot be deleted at all while an agent
--     version pins it.

BEGIN;

SELECT plan(89);

-- Structure --------------------------------------------------------------------------------------

SELECT has_column('prompts', c) FROM unnest(ARRAY['prompt_type', 'features', 'scope', 'owner_user_id', 'current_version_id', 'updated_by']) AS c;
SELECT has_column('prompt_versions', c)
  FROM unnest(ARRAY['args', 'messages', 'output_mode', 'output_schema', 'output_enum_values', 'output_examples', 'output_strict']) AS c;
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname IN ('prompts', 'prompt_versions')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on both prompt tables'
);
SELECT policies_are('prompts', ARRAY['control_all', 'prompts_select', 'prompts_insert', 'prompts_update', 'prompts_delete'],
  'prompts has one policy per command and no catch-all');
SELECT policies_are('prompt_versions', ARRAY['control_all', 'prompt_versions_select', 'prompt_versions_insert', 'prompt_versions_delete'],
  'prompt_versions has one policy per command and no catch-all');

-- Permissions as data --------------------------------------------------------------------------------

SELECT is((SELECT array_agg(role ORDER BY role) FROM role_permissions WHERE permission = 'prompts.manage'),
  ARRAY['developer', 'maintainer', 'owner']::varchar[], 'owners, maintainers and developers manage prompts, nobody else');
SELECT is((SELECT count(*)::int FROM role_permissions WHERE permission = 'prompts.read'), 5, 'every role reads prompts');

-- Test data, written as the table owner ------------------------------------------------------------------

INSERT INTO robotelos_users (user_id, email) VALUES
  ('00000000-0000-0000-0000-0000000000a1', 'owner1@example.test'),
  ('00000000-0000-0000-0000-0000000000a2', 'owner2@example.test'),
  ('00000000-0000-0000-0000-0000000000a3', 'reporter1@example.test'),
  ('00000000-0000-0000-0000-0000000000a4', 'maintainer1@example.test'),
  ('00000000-0000-0000-0000-0000000000a5', 'developer1@example.test'),
  ('00000000-0000-0000-0000-0000000000a6', 'outsider@example.test'),
  ('00000000-0000-0000-0000-0000000000a7', 'developer2@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'One', 'one'),
  ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000a2', 'Two', 'two');
INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES
  ('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000b1', 'owner'),
  ('00000000-0000-0000-0000-0000000000a3', '00000000-0000-0000-0000-0000000000b1', 'reporter'),
  ('00000000-0000-0000-0000-0000000000a4', '00000000-0000-0000-0000-0000000000b1', 'maintainer'),
  ('00000000-0000-0000-0000-0000000000a5', '00000000-0000-0000-0000-0000000000b1', 'developer'),
  ('00000000-0000-0000-0000-0000000000a7', '00000000-0000-0000-0000-0000000000b1', 'developer'),
  ('00000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-0000000000b2', 'owner');
-- A team prompt of each account, and a personal prompt of developer one. The fixtures know nothing of the pointer.
INSERT INTO prompts (id, account_id, name) VALUES
  ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 'greeter'),
  ('00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000b2', 'helper');
INSERT INTO prompts (id, account_id, name, scope, owner_user_id) VALUES
  ('00000000-0000-0000-0000-0000000000c3', '00000000-0000-0000-0000-0000000000b1', 'notes', 'personal', '00000000-0000-0000-0000-0000000000a5');
INSERT INTO prompt_versions (id, prompt_id, account_id, version, content) VALUES
  ('00000000-0000-0000-0000-0000000000d1', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 1, 'Hello {{name}}'),
  ('00000000-0000-0000-0000-0000000000d2', '00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000b2', 1, 'Help'),
  ('00000000-0000-0000-0000-0000000000d3', '00000000-0000-0000-0000-0000000000c3', '00000000-0000-0000-0000-0000000000b1', 1, 'My notes');

SELECT is((SELECT current_version_id FROM prompts WHERE id = '00000000-0000-0000-0000-0000000000c1'),
  '00000000-0000-0000-0000-0000000000d1'::uuid, 'the first version becomes the current version');
SELECT is((SELECT prompt_type || '/' || scope || '/' || features::text FROM prompts WHERE id = '00000000-0000-0000-0000-0000000000c1'),
  'completion/team/{}', 'a prompt defaults to a team completion prompt with no features');
SELECT is((SELECT output_mode || '/' || output_strict::text || '/' || args::text || '/' || output_examples::text
             FROM prompt_versions WHERE id = '00000000-0000-0000-0000-0000000000d1'),
  'text/true/[]/[]', 'a version defaults to a strict text contract with no arguments and no examples');

INSERT INTO prompt_versions (id, prompt_id, account_id, version, content) VALUES
  ('00000000-0000-0000-0000-0000000000d4', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 2, 'Hi {{name}}');
SELECT is((SELECT current_version_id FROM prompts WHERE id = '00000000-0000-0000-0000-0000000000c1'),
  '00000000-0000-0000-0000-0000000000d4'::uuid, 'a newer version moves the current version');
SELECT is((SELECT version FROM prompts WHERE id = '00000000-0000-0000-0000-0000000000c1'), 2,
  'the prompt''s version is the number of its current version: the number a client locks on');

-- Metadata is no version: what the prompt row holds (name, description, type, scope) can change without one, and the
-- number a client locks on does not move with it. The service relies on this; only a new version moves it.
UPDATE prompts SET name = 'greeter-renamed', description = 'now with a description', prompt_type = 'chat'
 WHERE id = '00000000-0000-0000-0000-0000000000c1';
SELECT is((SELECT version FROM prompts WHERE id = '00000000-0000-0000-0000-0000000000c1'), 2,
  'a rename, a new description and a new type do not move the lock number');
SELECT is((SELECT current_version_id FROM prompts WHERE id = '00000000-0000-0000-0000-0000000000c1'),
  '00000000-0000-0000-0000-0000000000d4'::uuid, 'and do not move the current version');
UPDATE prompts SET name = 'greeter', description = NULL, prompt_type = 'completion' WHERE id = '00000000-0000-0000-0000-0000000000c1';

-- An agent version pins the first version of the greeter, which makes that version undeletable.
INSERT INTO ai_models (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000b1', 'm');
INSERT INTO ai_model_versions (id, ai_model_id, account_id, version, provider, provider_model_id)
VALUES ('00000000-0000-0000-0000-0000000000e2', '00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000b1', 1, 'openai', 'gpt-4.1');
INSERT INTO agents (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000b1', 'support');
INSERT INTO agent_versions (id, agent_id, account_id, ai_model_version_id, prompt_version_id, version, is_working_draft, status)
VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000f1',
        '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000e2', '00000000-0000-0000-0000-0000000000d1', 0, true, 'draft');

-- Constraints (as the owner, so only the constraints speak) ---------------------------------------------

SELECT throws_ok(
  $$ INSERT INTO prompts (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', 'Not Lower') $$,
  '23514', NULL, 'a name is lower case letters, digits and hyphens');
SELECT throws_ok(
  $$ INSERT INTO prompts (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', 'a--b') $$,
  '23514', NULL, 'a name has no two hyphens in a row');
SELECT throws_ok(
  $$ INSERT INTO prompts (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', '-lead') $$,
  '23514', NULL, 'a name does not start with a hyphen');
SELECT throws_ok(
  $$ INSERT INTO prompts (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', repeat('n', 65)) $$,
  '23514', NULL, 'a name has at most 64 characters');
SELECT throws_ok(
  $$ INSERT INTO prompts (account_id, name, prompt_type) VALUES ('00000000-0000-0000-0000-0000000000b1', 'typed', 'audio') $$,
  '23514', NULL, 'a prompt type is chat, completion or personality');
SELECT throws_ok(
  $$ INSERT INTO prompts (account_id, name, scope) VALUES ('00000000-0000-0000-0000-0000000000b1', 'orphan', 'personal') $$,
  '23514', NULL, 'a personal prompt has an owner');
SELECT throws_ok(
  $$ INSERT INTO prompts (account_id, name, owner_user_id) VALUES ('00000000-0000-0000-0000-0000000000b1', 'owned', '00000000-0000-0000-0000-0000000000a5') $$,
  '23514', NULL, 'a team prompt has no owner');
SELECT throws_ok(
  $$ INSERT INTO prompts (account_id, name, scope) VALUES ('00000000-0000-0000-0000-0000000000b1', 'scoped', 'shared') $$,
  '23514', NULL, 'a scope is team or personal');
SELECT throws_ok(
  $$ INSERT INTO prompt_versions (prompt_id, account_id, version, content)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 3, '') $$,
  '23514', NULL, 'a version has content');
SELECT throws_ok(
  $$ INSERT INTO prompt_versions (prompt_id, account_id, version, content, output_mode)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 3, 'x', 'yaml') $$,
  '23514', NULL, 'an output mode is text, object, array or enum');
SELECT throws_ok(
  $$ INSERT INTO prompt_versions (prompt_id, account_id, version, content, args)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 3, 'x', '{}') $$,
  '23514', NULL, 'arguments are a list');
SELECT throws_ok(
  $$ INSERT INTO prompt_versions (prompt_id, account_id, version, content)
     VALUES ('00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000b1', 2, 'x') $$,
  '23503', NULL, 'a version cannot attach to a prompt of another account');
SELECT throws_ok(
  $$ UPDATE prompts SET current_version_id = '00000000-0000-0000-0000-0000000000d2' WHERE id = '00000000-0000-0000-0000-0000000000c1' $$,
  '23503', NULL, 'a prompt cannot point at a version of another account');

-- Names are unique per account, team and personal alike ----------------------------------------------------------

SELECT throws_ok(
  $$ INSERT INTO prompts (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', 'greeter') $$,
  '23505', NULL, 'a team prompt name is unique within the account');
SELECT lives_ok(
  $$ INSERT INTO prompts (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b2', 'greeter') $$,
  'another account may use the name');
SELECT throws_ok(
  $$ INSERT INTO prompts (account_id, name, scope, owner_user_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'greeter', 'personal', '00000000-0000-0000-0000-0000000000a5') $$,
  '23505', NULL, 'a personal prompt cannot take the name of a team prompt');
SELECT lives_ok(
  $$ INSERT INTO prompts (account_id, name, scope, owner_user_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'my-greeter', 'personal', '00000000-0000-0000-0000-0000000000a5') $$,
  'a personal prompt with a free name is written');
SELECT throws_ok(
  $$ INSERT INTO prompts (account_id, name, scope, owner_user_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'my-greeter', 'personal', '00000000-0000-0000-0000-0000000000a5') $$,
  '23505', NULL, 'a personal prompt name is unique for its owner');
SELECT throws_ok(
  $$ INSERT INTO prompts (account_id, name, scope, owner_user_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'my-greeter', 'personal', '00000000-0000-0000-0000-0000000000a7') $$,
  '23505', NULL, 'another member cannot take the name of a personal prompt');
SELECT throws_ok(
  $$ INSERT INTO prompts (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', 'my-greeter') $$,
  '23505', NULL, 'a team prompt cannot take the name of a personal prompt');

-- Immutability ------------------------------------------------------------------------------------------

SELECT throws_ok($$ UPDATE prompt_versions SET content = 'other' WHERE id = '00000000-0000-0000-0000-0000000000d1' $$,
  '55000', NULL, 'a version cannot be edited, even by its owner');
SELECT throws_ok($$ DELETE FROM prompt_versions WHERE id = '00000000-0000-0000-0000-0000000000d4' $$,
  '55000', NULL, 'a version cannot be deleted while its prompt lives');
SELECT set_config('robotelos.deleting_prompt', '00000000-0000-0000-0000-0000000000c1', true);
SELECT throws_ok($$ DELETE FROM prompt_versions WHERE prompt_id = '00000000-0000-0000-0000-0000000000c1' $$,
  '23001', NULL, 'a version that an agent version pins cannot be deleted, even with its prompt going');
SELECT set_config('robotelos.deleting_prompt', '', true);

-- Grants (the table privileges the application role has) -----------------------------------------------------

DO $$
DECLARE
    r record;
BEGIN
    FOR r IN SELECT c.relname, c.relkind FROM pg_class c
              WHERE c.relnamespace = pg_my_temp_schema() AND c.relkind IN ('r', 'S')
    LOOP
        EXECUTE format('GRANT ALL ON %s %I TO robotelos_app',
                       CASE r.relkind WHEN 'S' THEN 'SEQUENCE' ELSE 'TABLE' END, r.relname);
    END LOOP;
END
$$;

-- As the application role -----------------------------------------------------------------------------------

SET LOCAL ROLE robotelos_app;

SELECT is_empty('SELECT 1 FROM prompts', 'without an account the application sees no prompts');
SELECT is_empty('SELECT 1 FROM prompt_versions', 'without an account the application sees no versions');

-- The owner of the account: every team prompt, no personal prompt of anyone else.
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b1', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a1', true);
SELECT is((SELECT count(*)::int FROM prompts WHERE scope = 'team'), 1, 'account one has one team prompt');
SELECT is((SELECT count(*)::int FROM prompts WHERE scope = 'personal'), 0, 'an owner sees no personal prompt of a member');
SELECT is((SELECT count(*)::int FROM prompt_versions), 2, 'and no version of one: only the two versions of the team prompt');
SELECT is_empty($$ SELECT 1 FROM prompt_versions WHERE prompt_id = '00000000-0000-0000-0000-0000000000c3' $$,
  'the versions of a personal prompt are invisible to another member');
SELECT is_empty($$ UPDATE prompts SET description = 'peek' WHERE id = '00000000-0000-0000-0000-0000000000c3' RETURNING 1 $$,
  'an owner cannot change a member''s personal prompt: there is no row to change');
SELECT is_empty($$ DELETE FROM prompts WHERE id = '00000000-0000-0000-0000-0000000000c3' RETURNING 1 $$,
  'an owner cannot delete a member''s personal prompt');
SELECT throws_ok(
  $$ INSERT INTO prompt_versions (prompt_id, account_id, version, content)
     VALUES ('00000000-0000-0000-0000-0000000000c3', '00000000-0000-0000-0000-0000000000b1', 2, 'planted') $$,
  '42501', NULL, 'a version cannot be added to a prompt that the writer cannot see');

SELECT lives_ok(
  $$ INSERT INTO prompts (id, account_id, name, prompt_type, created_by, updated_by)
     VALUES ('00000000-0000-0000-0000-0000000000c4', '00000000-0000-0000-0000-0000000000b1', 'by-owner', 'chat',
             '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000a1') $$,
  'an owner creates a team prompt');
SELECT lives_ok(
  $$ INSERT INTO prompt_versions (id, prompt_id, account_id, version, content)
     VALUES ('00000000-0000-0000-0000-0000000000d5', '00000000-0000-0000-0000-0000000000c4', '00000000-0000-0000-0000-0000000000b1', 1, 'x') $$,
  'an owner stores its version (and the trigger moves the pointer under the owner''s rights)');
SELECT is((SELECT current_version_id FROM prompts WHERE id = '00000000-0000-0000-0000-0000000000c4'),
  '00000000-0000-0000-0000-0000000000d5'::uuid, 'the pointer moved');
SELECT throws_ok(
  $$ INSERT INTO prompts (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c5', '00000000-0000-0000-0000-0000000000b2', 'steal') $$,
  '42501', NULL, 'an account cannot write a prompt that belongs to another account');
SELECT throws_ok($$ UPDATE prompt_versions SET content = 'x' WHERE id = '00000000-0000-0000-0000-0000000000d5' $$,
  '42501', NULL, 'the application has no update right on versions');

-- A maintainer manages prompts too.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a4', true);
SELECT lives_ok($$ INSERT INTO prompts (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c6', '00000000-0000-0000-0000-0000000000b1', 'by-maintainer') $$,
  'a maintainer creates a prompt');

-- A reporter reads and cannot write.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a3', true);
SELECT is((SELECT count(*)::int FROM prompts), 3, 'a reporter reads the team prompts of its account and no personal prompt');
SELECT throws_ok($$ INSERT INTO prompts (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c7', '00000000-0000-0000-0000-0000000000b1', 'nope') $$,
  '42501', NULL, 'a reporter cannot create a prompt');
SELECT throws_ok(
  $$ INSERT INTO prompt_versions (prompt_id, account_id, version, content)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 9, 'x') $$,
  '42501', NULL, 'a reporter cannot store a version');
SELECT is_empty($$ UPDATE prompts SET description = 'renamed' WHERE id = '00000000-0000-0000-0000-0000000000c1' RETURNING 1 $$,
  'a reporter''s update sees no row to change');
SELECT is_empty($$ DELETE FROM prompts WHERE id = '00000000-0000-0000-0000-0000000000c4' RETURNING 1 $$,
  'a reporter''s delete sees no row to remove');

-- A developer manages prompts, sees its own personal prompts, and nobody else's.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a5', true);
SELECT is((SELECT count(*)::int FROM prompts WHERE scope = 'personal'), 2, 'a developer sees its own personal prompts');
SELECT is((SELECT count(*)::int FROM prompt_versions WHERE prompt_id = '00000000-0000-0000-0000-0000000000c3'), 1,
  'and their versions');
SELECT lives_ok($$ INSERT INTO prompts (id, account_id, name, scope, owner_user_id)
  VALUES ('00000000-0000-0000-0000-0000000000c8', '00000000-0000-0000-0000-0000000000b1', 'mine', 'personal', '00000000-0000-0000-0000-0000000000a5') $$,
  'a developer creates a personal prompt of its own');
SELECT throws_ok($$ INSERT INTO prompts (id, account_id, name, scope, owner_user_id)
  VALUES ('00000000-0000-0000-0000-0000000000c9', '00000000-0000-0000-0000-0000000000b1', 'planted', 'personal', '00000000-0000-0000-0000-0000000000a7') $$,
  '42501', NULL, 'a developer cannot create a personal prompt for someone else');
SELECT lives_ok($$ UPDATE prompts SET description = 'edited' WHERE id = '00000000-0000-0000-0000-0000000000c3' $$,
  'a developer edits its own personal prompt');
SELECT throws_ok($$ UPDATE prompts SET owner_user_id = '00000000-0000-0000-0000-0000000000a7' WHERE id = '00000000-0000-0000-0000-0000000000c3' $$,
  '42501', NULL, 'a developer cannot hand its personal prompt to another member by an update');
SELECT lives_ok($$ UPDATE prompts SET scope = 'team', owner_user_id = NULL, name = 'shared-notes' WHERE id = '00000000-0000-0000-0000-0000000000c3' $$,
  'a developer shares its personal prompt with the team');
SELECT is((SELECT count(*)::int FROM prompts WHERE scope = 'team'), 4, 'and the team sees it afterwards');

-- Another developer of the account: the former personal prompt of 'mine' is invisible, the others' team prompts are.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a7', true);
SELECT is_empty($$ SELECT 1 FROM prompts WHERE name = 'mine' $$, 'a member does not see another member''s personal prompt');
SELECT is_empty($$ UPDATE prompts SET description = 'peek' WHERE name = 'mine' RETURNING 1 $$,
  'and cannot change it');
SELECT is_empty($$ DELETE FROM prompts WHERE name = 'mine' RETURNING 1 $$, 'and cannot delete it');

-- A user who is not a member of the account, with the account named, can read and write nothing it did not have.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a6', true);
SELECT throws_ok($$ INSERT INTO prompts (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000ca', '00000000-0000-0000-0000-0000000000b1', 'nope') $$,
  '42501', NULL, 'a user who is no member cannot create a prompt');
SELECT is_empty($$ DELETE FROM prompts WHERE id = '00000000-0000-0000-0000-0000000000c1' RETURNING 1 $$,
  'a user who is no member cannot delete one');

-- Deleting: only with the permission, only the versions of the named prompt, and not what an agent version pins.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a3', true);
SELECT set_config('robotelos.deleting_prompt', '00000000-0000-0000-0000-0000000000c4', true);
SELECT is_empty($$ DELETE FROM prompt_versions WHERE prompt_id = '00000000-0000-0000-0000-0000000000c4' RETURNING 1 $$,
  'a reporter cannot delete versions, whatever the transaction says');
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a1', true);
SELECT lives_ok($$ DELETE FROM prompt_versions WHERE prompt_id = '00000000-0000-0000-0000-0000000000c4' $$,
  'an owner deletes the versions of the prompt that is being deleted');
SELECT lives_ok($$ DELETE FROM prompts WHERE id = '00000000-0000-0000-0000-0000000000c4' $$,
  'an owner then deletes the prompt');
SELECT throws_ok($$ DELETE FROM prompt_versions WHERE id = '00000000-0000-0000-0000-0000000000d4' $$,
  '55000', NULL, 'the versions of another prompt are still protected');
SELECT set_config('robotelos.deleting_prompt', '00000000-0000-0000-0000-0000000000c1', true);
SELECT throws_ok($$ DELETE FROM prompt_versions WHERE prompt_id = '00000000-0000-0000-0000-0000000000c1' $$,
  '23001', NULL, 'a prompt with a pinned version cannot be deleted');
SELECT set_config('robotelos.deleting_prompt', '', true);

-- Account two sees nothing of account one.
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b2', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a2', true);
SELECT is((SELECT count(*)::int FROM prompts), 2, 'account two sees only its own prompts');
SELECT is_empty($$ DELETE FROM prompts WHERE id = '00000000-0000-0000-0000-0000000000c1' RETURNING 1 $$,
  'an owner of account two cannot delete a prompt of account one');

SELECT set_config('robotelos.account_id', '', true);
SELECT is_empty('SELECT 1 FROM prompts', 'an empty account setting matches nothing (fail closed)');

SELECT * FROM finish();
ROLLBACK;
