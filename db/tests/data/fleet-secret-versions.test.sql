-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the fleet's envelope-encrypted secret versions (db/data/migrations, docs/architecture/design-secrets.md).
-- The intake role may insert and nothing else; the engine role may read the rows of the account set on its
-- transaction and nothing else; robotelos_app and PUBLIC have no access.

BEGIN;

SELECT plan(21);

-- Structure ------------------------------------------------------------------

SELECT has_table('fleet_secret_versions');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relname = 'fleet_secret_versions'
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced'
);
SELECT has_role('robotelos_secret_intake');
SELECT is((SELECT rolcanlogin FROM pg_roles WHERE rolname = 'robotelos_secret_intake'), false, 'the intake role cannot log in by itself');

SELECT table_privs_are('fleet_secret_versions', 'robotelos_secret_intake', ARRAY['INSERT'], 'the intake inserts only');
SELECT table_privs_are('fleet_secret_versions', 'robotelos_engine', ARRAY['SELECT'], 'the engine reads only');
SELECT table_privs_are('fleet_secret_versions', 'robotelos_app', ARRAY[]::text[], 'robotelos_app has no access');
SELECT is_empty(
  $$ SELECT 1 FROM information_schema.role_table_grants
      WHERE table_schema = current_schema() AND table_name = 'fleet_secret_versions' AND grantee = 'PUBLIC' $$,
  'PUBLIC has no access'
);

-- Seed as the intake ---------------------------------------------------------------

SET LOCAL ROLE robotelos_secret_intake;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);

SELECT lives_ok(
  $$ INSERT INTO fleet_secret_versions (account_id, environment, secret_id, version_id, wrapped_dek, kek_id, kek_version, nonce, ciphertext)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'dev', 'models/openai', '00000000-0000-0000-0000-0000000000b1',
             '\x01', 'file:test', 1, '\x000000000000000000000000', '\x02') $$,
  'the intake inserts a version for its account'
);
SELECT throws_ok(
  $$ INSERT INTO fleet_secret_versions (account_id, environment, secret_id, version_id, wrapped_dek, kek_id, kek_version, nonce, ciphertext)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'dev', 'models/openai', '00000000-0000-0000-0000-0000000000b1',
             '\x01', 'file:test', 1, '\x000000000000000000000000', '\x02') $$,
  '23505', NULL, 'a second insert of one version is refused'
);
SELECT throws_ok(
  $$ INSERT INTO fleet_secret_versions (account_id, environment, secret_id, version_id, wrapped_dek, kek_id, kek_version, nonce, ciphertext)
     VALUES ('00000000-0000-0000-0000-00000000aaa2', 'dev', 'models/openai', '00000000-0000-0000-0000-0000000000b2',
             '\x01', 'file:test', 1, '\x000000000000000000000000', '\x02') $$,
  '42501', NULL, 'the intake cannot insert for an account other than the one set'
);
SELECT throws_ok(
  $$ INSERT INTO fleet_secret_versions (account_id, environment, secret_id, version_id, wrapped_dek, kek_id, kek_version, nonce, ciphertext)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'production', 'models/openai', '00000000-0000-0000-0000-0000000000b3',
             '\x01', 'file:test', 1, '\x000000000000000000000000', '\x02') $$,
  '23514', NULL, 'the environment is dev, stg or prod'
);
SELECT throws_ok(
  $$ INSERT INTO fleet_secret_versions (account_id, environment, secret_id, version_id, format_version, wrapped_dek, kek_id, kek_version, nonce, ciphertext)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'dev', 'models/openai', '00000000-0000-0000-0000-0000000000b5',
             2, '\x01', 'file:test', 1, '\x000000000000000000000000', '\x02') $$,
  '23514', NULL, 'format_version 2 is refused'
);
SELECT throws_ok($$ SELECT count(*) FROM fleet_secret_versions $$, '42501', NULL, 'the intake cannot select');
SELECT throws_ok($$ UPDATE fleet_secret_versions SET state = 'REVOKED' $$, '42501', NULL, 'the intake cannot update');
RESET ROLE;

-- The engine -------------------------------------------------------------------------

SET LOCAL ROLE robotelos_engine;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);
SELECT is((SELECT count(*)::int FROM fleet_secret_versions), 1, 'the engine reads the rows of the account set');
SELECT throws_ok(
  $$ INSERT INTO fleet_secret_versions (account_id, environment, secret_id, version_id, wrapped_dek, kek_id, kek_version, nonce, ciphertext)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'dev', 's', '00000000-0000-0000-0000-0000000000b4',
             '\x01', 'file:test', 1, '\x000000000000000000000000', '\x02') $$,
  '42501', NULL, 'the engine cannot insert'
);
SELECT throws_ok($$ UPDATE fleet_secret_versions SET state = 'REVOKED' $$, '42501', NULL, 'the engine cannot update in slice 1');

SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa2', true);
SELECT is((SELECT count(*)::int FROM fleet_secret_versions), 0, 'a foreign account reads nothing');
SELECT set_config('robotelos.account_id', '', true);
SELECT is((SELECT count(*)::int FROM fleet_secret_versions), 0, 'no account set reads nothing');
RESET ROLE;

-- robotelos_app ----------------------------------------------------------------------

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);
SELECT throws_ok($$ SELECT count(*) FROM fleet_secret_versions $$, '42501', NULL, 'robotelos_app cannot select, even for the right account');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
