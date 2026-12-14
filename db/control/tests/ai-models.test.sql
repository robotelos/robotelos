-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: AI models and their versions on the control chain (migration 20261118320000).
--
-- What these tests pin down, as the application role would experience it:
--   * what the UI's data model added to the tables (columns, constraints, the current version),
--   * a credential is a reference: there is no ciphertext column and a value is refused as a reference,
--   * both tables carry forced row level security, and the policies are the new ones: the catch-all
--     account_isolation is gone, because permissive policies are OR-ed and would void the rest,
--   * an account sees only its own models, and nothing when it names no account,
--   * only a role that holds models.manage writes, and only for its own account: insert, update and delete,
--   * a version cannot be edited, cannot be deleted while its model lives, and cannot be deleted at all while an
--     agent version pins it.

BEGIN;

SELECT plan(74);

-- Structure --------------------------------------------------------------------------------------

SELECT has_column('ai_models', c) FROM unnest(ARRAY['model_type', 'labels', 'is_active', 'current_version_id', 'updated_by']) AS c;
SELECT has_column('ai_model_versions', c)
  FROM unnest(ARRAY['auth_strategy', 'auth_config', 'context_window', 'max_output_tokens', 'capabilities', 'secret_ref']) AS c;
SELECT hasnt_column('ai_model_versions', 'credential_ciphertext', 'the database holds no sealed credential');
SELECT hasnt_column('ai_model_versions', 'credential_key_id', 'the database holds no key id of a sealed credential');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname IN ('ai_models', 'ai_model_versions')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on both model tables'
);
SELECT policies_are('ai_models', ARRAY['control_all', 'models_select', 'models_insert', 'models_update', 'models_delete'],
  'ai_models has one policy per command and no catch-all');
SELECT policies_are('ai_model_versions', ARRAY['control_all', 'model_versions_select', 'model_versions_insert', 'model_versions_delete'],
  'ai_model_versions has one policy per command and no catch-all');

-- Permissions as data --------------------------------------------------------------------------------

SELECT is((SELECT array_agg(role ORDER BY role) FROM role_permissions WHERE permission = 'models.manage'),
  ARRAY['maintainer', 'owner']::varchar[], 'owners and maintainers manage models, nobody else');
SELECT is((SELECT count(*)::int FROM role_permissions WHERE permission = 'models.read'), 5, 'every role reads models');

-- Test data, written as the table owner ------------------------------------------------------------------

INSERT INTO robotelos_users (user_id, email) VALUES
  ('00000000-0000-0000-0000-0000000000a1', 'owner1@example.test'),
  ('00000000-0000-0000-0000-0000000000a2', 'owner2@example.test'),
  ('00000000-0000-0000-0000-0000000000a3', 'reporter1@example.test'),
  ('00000000-0000-0000-0000-0000000000a4', 'maintainer1@example.test'),
  ('00000000-0000-0000-0000-0000000000a5', 'developer1@example.test'),
  ('00000000-0000-0000-0000-0000000000a6', 'outsider@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'One', 'one'),
  ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000a2', 'Two', 'two');
INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES
  ('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000b1', 'owner'),
  ('00000000-0000-0000-0000-0000000000a3', '00000000-0000-0000-0000-0000000000b1', 'reporter'),
  ('00000000-0000-0000-0000-0000000000a4', '00000000-0000-0000-0000-0000000000b1', 'maintainer'),
  ('00000000-0000-0000-0000-0000000000a5', '00000000-0000-0000-0000-0000000000b1', 'developer'),
  ('00000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-0000000000b2', 'owner');
INSERT INTO ai_models (id, account_id, name) VALUES
  ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 'gpt'),
  ('00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000b2', 'claude');
-- A fixture that knows nothing of the pointer: the database keeps it.
INSERT INTO ai_model_versions (id, ai_model_id, account_id, version, provider, provider_model_id) VALUES
  ('00000000-0000-0000-0000-0000000000d1', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 1, 'openai', 'gpt-4.1'),
  ('00000000-0000-0000-0000-0000000000d2', '00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000b2', 1, 'anthropic', 'claude-sonnet');

SELECT is((SELECT current_version_id FROM ai_models WHERE id = '00000000-0000-0000-0000-0000000000c1'),
  '00000000-0000-0000-0000-0000000000d1'::uuid, 'the first version becomes the current version');
SELECT is((SELECT model_type || '/' || is_active::text || '/' || labels::text FROM ai_models WHERE id = '00000000-0000-0000-0000-0000000000c1'),
  'chat/true/{}', 'a model defaults to an active chat model with no labels');
SELECT is((SELECT auth_strategy FROM ai_model_versions WHERE id = '00000000-0000-0000-0000-0000000000d1'), 'api_key',
  'a version defaults to an api_key strategy');

INSERT INTO ai_model_versions (id, ai_model_id, account_id, version, provider, provider_model_id) VALUES
  ('00000000-0000-0000-0000-0000000000d3', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 2, 'openai', 'gpt-4.1-mini');
SELECT is((SELECT current_version_id FROM ai_models WHERE id = '00000000-0000-0000-0000-0000000000c1'),
  '00000000-0000-0000-0000-0000000000d3'::uuid, 'a newer version moves the current version');
SELECT is((SELECT version FROM ai_models WHERE id = '00000000-0000-0000-0000-0000000000c1'), 2,
  'the model''s version is the number of its current version: the number a client locks on');

-- An agent version pins a model version of account one, which makes it undeletable.
INSERT INTO prompts (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000e1', '00000000-0000-0000-0000-0000000000b1', 'p');
INSERT INTO agents (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000b1', 'support');
INSERT INTO agent_versions (id, agent_id, account_id, ai_model_version_id, version, is_working_draft, status)
VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000f1',
        '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000d1', 0, true, 'draft');

-- Constraints (as the owner, so only the constraints speak) ---------------------------------------------

SELECT throws_ok(
  $$ INSERT INTO ai_model_versions (ai_model_id, account_id, version, provider, provider_model_id)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 3, 'fake', 'x') $$,
  '23514', NULL, 'a provider must be one of the known providers');
SELECT throws_ok(
  $$ INSERT INTO ai_model_versions (ai_model_id, account_id, version, provider, provider_model_id, secret_ref)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 3, 'openai', 'x', 'sk-live-0123456789') $$,
  '23514', NULL, 'a value is refused where a reference to a secret belongs');
SELECT throws_ok(
  $$ INSERT INTO ai_model_versions (ai_model_id, account_id, version, provider, provider_model_id, auth_strategy)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 3, 'openai', 'x', 'password') $$,
  '23514', NULL, 'an auth strategy must be a known one');
SELECT throws_ok(
  $$ INSERT INTO ai_model_versions (ai_model_id, account_id, version, provider, provider_model_id, context_window)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 3, 'openai', 'x', 0) $$,
  '23514', NULL, 'a context window must be positive');
SELECT throws_ok(
  $$ INSERT INTO ai_model_versions (ai_model_id, account_id, version, provider, provider_model_id, max_output_tokens)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 3, 'openai', 'x', -1) $$,
  '23514', NULL, 'a largest output must be positive');
SELECT throws_ok(
  $$ INSERT INTO ai_models (account_id, name, model_type) VALUES ('00000000-0000-0000-0000-0000000000b1', 'x', 'audio') $$,
  '23514', NULL, 'a model type must be chat, embedding or image');
SELECT throws_ok(
  $$ INSERT INTO ai_models (account_id, name) VALUES ('00000000-0000-0000-0000-0000000000b1', repeat('n', 65)) $$,
  '23514', NULL, 'a name has at most 64 characters');
SELECT lives_ok(
  $$ INSERT INTO ai_model_versions (id, ai_model_id, account_id, version, provider, provider_model_id, secret_ref)
     VALUES ('00000000-0000-0000-0000-0000000000d4', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1',
             3, 'openai', 'gpt-4.1', 'secret://models/00000000-0000-0000-0000-0000000000c1') $$,
  'a reference to a secret is stored');
-- A local Ollama server takes no credential (migration 20261203090000): provider ollama pairs with auth strategy none,
-- and nothing else does.
SELECT lives_ok(
  $$ INSERT INTO ai_model_versions (id, ai_model_id, account_id, version, provider, provider_model_id, auth_strategy)
     VALUES ('00000000-0000-0000-0000-0000000000d9', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1',
             4, 'ollama', 'llama3', 'none') $$,
  'an ollama model with no credential is stored');
SELECT is((SELECT secret_ref FROM ai_model_versions WHERE id = '00000000-0000-0000-0000-0000000000d9'), NULL,
  'a none model holds no secret reference');
SELECT throws_ok(
  $$ INSERT INTO ai_model_versions (ai_model_id, account_id, version, provider, provider_model_id, auth_strategy, secret_ref)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 5, 'ollama', 'llama3', 'none',
             'secret://models/00000000-0000-0000-0000-0000000000c1') $$,
  '23514', NULL, 'a none model with a secret reference is refused');
SELECT throws_ok(
  $$ INSERT INTO ai_model_versions (ai_model_id, account_id, version, provider, provider_model_id, auth_strategy)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 5, 'openai', 'x', 'none') $$,
  '23514', NULL, 'auth strategy none is refused for a provider other than ollama');
SELECT throws_ok(
  $$ INSERT INTO ai_model_versions (ai_model_id, account_id, version, provider, provider_model_id, auth_strategy)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 5, 'ollama', 'llama3', 'api_key') $$,
  '23514', NULL, 'an ollama model with an api_key is refused');
SELECT throws_ok(
  $$ INSERT INTO ai_model_versions (ai_model_id, account_id, version, provider, provider_model_id)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 5, 'ollama', 'llama3') $$,
  '23514', NULL, 'an ollama model that takes the api_key default is refused');
SELECT throws_ok(
  $$ INSERT INTO ai_model_versions (ai_model_id, account_id, version, provider, provider_model_id, auth_strategy)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 5, 'ollama', 'llama3', 'oauth') $$,
  '23514', NULL, 'an ollama model with oauth is refused');
SELECT is((SELECT count(*)::int FROM pg_constraint WHERE conrelid = 'ai_model_versions'::regclass
            AND conname IN ('ai_model_versions_provider_check', 'ai_model_versions_auth_strategy_check')), 0,
  'the unnamed inline provider and auth strategy checks are gone');
SELECT is((SELECT count(*)::int FROM pg_constraint WHERE conrelid = 'ai_model_versions'::regclass
            AND conname IN ('ai_model_versions_provider_valid', 'ai_model_versions_auth_strategy_valid', 'ai_model_versions_none_pairs_ollama')), 3,
  'the provider, auth strategy and pairing checks exist');
SELECT throws_ok(
  $$ INSERT INTO ai_model_versions (ai_model_id, account_id, version, provider, provider_model_id)
     VALUES ('00000000-0000-0000-0000-0000000000c2', '00000000-0000-0000-0000-0000000000b1', 2, 'openai', 'x') $$,
  '23503', NULL, 'a version cannot attach to a model of another account');
SELECT throws_ok(
  $$ UPDATE ai_models SET current_version_id = '00000000-0000-0000-0000-0000000000d2' WHERE id = '00000000-0000-0000-0000-0000000000c1' $$,
  '23503', NULL, 'a model cannot point at a version of another account');

-- Immutability ------------------------------------------------------------------------------------------

SELECT throws_ok($$ UPDATE ai_model_versions SET provider_model_id = 'other' WHERE id = '00000000-0000-0000-0000-0000000000d1' $$,
  '55000', NULL, 'a version cannot be edited, even by its owner');
SELECT throws_ok($$ DELETE FROM ai_model_versions WHERE id = '00000000-0000-0000-0000-0000000000d3' $$,
  '55000', NULL, 'a version cannot be deleted while its model lives');
SELECT set_config('robotelos.deleting_model', '00000000-0000-0000-0000-0000000000c1', true);
SELECT throws_ok($$ DELETE FROM ai_model_versions WHERE ai_model_id = '00000000-0000-0000-0000-0000000000c1' $$,
  '23001', NULL, 'a version that an agent version pins cannot be deleted, even with its model going');
SELECT set_config('robotelos.deleting_model', '', true);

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

SELECT is_empty('SELECT 1 FROM ai_models', 'without an account the application sees no models');
SELECT is_empty('SELECT 1 FROM ai_model_versions', 'without an account the application sees no versions');

SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b1', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a1', true);
SELECT results_eq('SELECT name::text FROM ai_models', $$ VALUES ('gpt'::text) $$, 'account one sees only its own model');
SELECT is((SELECT count(*)::int FROM ai_model_versions), 4, 'account one sees only its own versions');

SELECT lives_ok(
  $$ INSERT INTO ai_models (id, account_id, name, model_type)
     VALUES ('00000000-0000-0000-0000-0000000000c3', '00000000-0000-0000-0000-0000000000b1', 'embed', 'embedding') $$,
  'an owner creates a model in its own account');
SELECT lives_ok(
  $$ INSERT INTO ai_model_versions (id, ai_model_id, account_id, version, provider, provider_model_id)
     VALUES ('00000000-0000-0000-0000-0000000000d5', '00000000-0000-0000-0000-0000000000c3', '00000000-0000-0000-0000-0000000000b1', 1, 'openai', 'text-embedding') $$,
  'an owner stores a version of it (and the trigger moves the pointer under the owner''s rights)');
SELECT is((SELECT current_version_id FROM ai_models WHERE id = '00000000-0000-0000-0000-0000000000c3'),
  '00000000-0000-0000-0000-0000000000d5'::uuid, 'the pointer moved');
SELECT throws_ok(
  $$ INSERT INTO ai_models (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c4', '00000000-0000-0000-0000-0000000000b2', 'steal') $$,
  '42501', NULL, 'an account cannot write a model that belongs to another account');
SELECT throws_ok(
  $$ INSERT INTO ai_models (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c5', '00000000-0000-0000-0000-0000000000b1', 'gpt') $$,
  '23505', NULL, 'a model name is unique within an account');
SELECT lives_ok($$ UPDATE ai_models SET labels = '{"team":"a"}', is_active = false WHERE id = '00000000-0000-0000-0000-0000000000c3' $$,
  'an owner archives and labels a model');
SELECT throws_ok($$ UPDATE ai_model_versions SET provider_model_id = 'x' WHERE id = '00000000-0000-0000-0000-0000000000d5' $$,
  '42501', NULL, 'the application has no update right on versions');

-- A maintainer manages models too.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a4', true);
SELECT lives_ok($$ INSERT INTO ai_models (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c6', '00000000-0000-0000-0000-0000000000b1', 'by-maintainer') $$,
  'a maintainer creates a model');

-- A reporter reads and cannot write; a developer, who authors agents, cannot manage models either.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a3', true);
SELECT results_eq('SELECT count(*)::int FROM ai_models', $$ VALUES (3) $$, 'a reporter can read the models of its account');
SELECT throws_ok($$ INSERT INTO ai_models (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c7', '00000000-0000-0000-0000-0000000000b1', 'nope') $$,
  '42501', NULL, 'a reporter cannot create a model');
SELECT throws_ok(
  $$ INSERT INTO ai_model_versions (ai_model_id, account_id, version, provider, provider_model_id)
     VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000b1', 9, 'openai', 'x') $$,
  '42501', NULL, 'a reporter cannot store a version');
SELECT is_empty(
  $$ UPDATE ai_models SET name = 'renamed' WHERE id = '00000000-0000-0000-0000-0000000000c1' RETURNING 1 $$,
  'a reporter''s update sees no row to change');
SELECT is_empty($$ DELETE FROM ai_models WHERE id = '00000000-0000-0000-0000-0000000000c3' RETURNING 1 $$,
  'a reporter''s delete sees no row to remove');

SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a5', true);
SELECT throws_ok($$ INSERT INTO ai_models (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c8', '00000000-0000-0000-0000-0000000000b1', 'nope') $$,
  '42501', NULL, 'a developer cannot create a model');
SELECT is_empty($$ UPDATE ai_models SET name = 'renamed' WHERE id = '00000000-0000-0000-0000-0000000000c1' RETURNING 1 $$,
  'a developer''s update sees no row to change');

-- A user who is not a member of the account, with the account named, can read and write nothing it did not have.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a6', true);
SELECT throws_ok($$ INSERT INTO ai_models (id, account_id, name) VALUES ('00000000-0000-0000-0000-0000000000c9', '00000000-0000-0000-0000-0000000000b1', 'nope') $$,
  '42501', NULL, 'a user who is no member cannot create a model');
SELECT is_empty($$ DELETE FROM ai_models WHERE id = '00000000-0000-0000-0000-0000000000c1' RETURNING 1 $$,
  'a user who is no member cannot delete one');

-- Deleting: only with the permission, only the versions of the named model, and not what an agent version pins.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a3', true);
SELECT set_config('robotelos.deleting_model', '00000000-0000-0000-0000-0000000000c3', true);
SELECT is_empty($$ DELETE FROM ai_model_versions WHERE ai_model_id = '00000000-0000-0000-0000-0000000000c3' RETURNING 1 $$,
  'a reporter cannot delete versions, whatever the transaction says');
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a1', true);
SELECT lives_ok($$ DELETE FROM ai_model_versions WHERE ai_model_id = '00000000-0000-0000-0000-0000000000c3' $$,
  'an owner deletes the versions of the model that is being deleted');
SELECT lives_ok($$ DELETE FROM ai_models WHERE id = '00000000-0000-0000-0000-0000000000c3' $$,
  'an owner then deletes the model');
SELECT throws_ok($$ DELETE FROM ai_model_versions WHERE id = '00000000-0000-0000-0000-0000000000d3' $$,
  '55000', NULL, 'the versions of another model are still protected');
SELECT set_config('robotelos.deleting_model', '00000000-0000-0000-0000-0000000000c1', true);
SELECT throws_ok($$ DELETE FROM ai_model_versions WHERE ai_model_id = '00000000-0000-0000-0000-0000000000c1' $$,
  '23001', NULL, 'a model with a pinned version cannot be deleted');
SELECT set_config('robotelos.deleting_model', '', true);

-- Account two sees nothing of account one.
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b2', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a2', true);
SELECT results_eq('SELECT name::text FROM ai_models', $$ VALUES ('claude'::text) $$, 'account two sees only its own model');
SELECT is_empty($$ DELETE FROM ai_models WHERE id = '00000000-0000-0000-0000-0000000000c1' RETURNING 1 $$,
  'an owner of account two cannot delete a model of account one');

SELECT set_config('robotelos.account_id', '', true);
SELECT is_empty('SELECT 1 FROM ai_models', 'an empty account setting matches nothing (fail closed)');

SELECT * FROM finish();
ROLLBACK;
