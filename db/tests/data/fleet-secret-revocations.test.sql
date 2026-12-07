-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the fleet's secret revocations (db/data/migrations, docs/architecture/design-secrets.md, slice 3a).
-- The revoker role may insert and nothing else; the engine and the intake roles may read the rows of the account set on
-- their transaction and nothing else; nobody updates or deletes; robotelos_app and PUBLIC have no access. The revoker
-- has no access at all to fleet_secret_versions.

BEGIN;

SELECT plan(28);

-- Structure ------------------------------------------------------------------

SELECT has_table('fleet_secret_revocations');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relname = 'fleet_secret_revocations'
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced'
);
SELECT is_empty(
  $$ SELECT 1 FROM pg_constraint WHERE conrelid = 'fleet_secret_revocations'::regclass AND contype = 'f' $$,
  'there is no foreign key: a revocation can land before its version'
);
SELECT has_role('robotelos_secret_revoker');
SELECT is((SELECT rolcanlogin FROM pg_roles WHERE rolname = 'robotelos_secret_revoker'), false, 'the revoker role cannot log in by itself');

SELECT table_privs_are('fleet_secret_revocations', 'robotelos_secret_revoker', ARRAY['INSERT'], 'the revoker inserts only');
SELECT table_privs_are('fleet_secret_revocations', 'robotelos_engine', ARRAY['SELECT'], 'the engine reads only');
SELECT table_privs_are('fleet_secret_revocations', 'robotelos_secret_intake', ARRAY['SELECT'], 'the intake reads only');
SELECT table_privs_are('fleet_secret_revocations', 'robotelos_app', ARRAY[]::text[], 'robotelos_app has no access');
SELECT is_empty(
  $$ SELECT 1 FROM information_schema.role_table_grants
      WHERE table_schema = current_schema() AND table_name = 'fleet_secret_revocations' AND grantee = 'PUBLIC' $$,
  'PUBLIC has no access'
);
SELECT table_privs_are('fleet_secret_versions', 'robotelos_secret_revoker', ARRAY[]::text[], 'the revoker has no access to the versions');

-- The revoker ------------------------------------------------------------------------

SET LOCAL ROLE robotelos_secret_revoker;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);

SELECT lives_ok(
  $$ INSERT INTO fleet_secret_revocations (account_id, environment, secret_id, version_id)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'dev', 'models/openai', '00000000-0000-0000-0000-0000000000b1') $$,
  'the revoker revokes a version that is not stored yet'
);
SELECT lives_ok(
  $$ INSERT INTO fleet_secret_revocations (account_id, environment, secret_id, version_id)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'dev', 'models/openai', '00000000-0000-0000-0000-0000000000b1')
     ON CONFLICT DO NOTHING $$,
  'a repeat with ON CONFLICT DO NOTHING succeeds without any read right'
);
SELECT throws_ok(
  $$ INSERT INTO fleet_secret_revocations (account_id, environment, secret_id, version_id)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'dev', 'models/openai', '00000000-0000-0000-0000-0000000000b1') $$,
  '23505', NULL, 'a plain repeat is a unique violation'
);
SELECT throws_ok(
  $$ INSERT INTO fleet_secret_revocations (account_id, environment, secret_id, version_id)
     VALUES ('00000000-0000-0000-0000-00000000aaa2', 'dev', 'models/openai', '00000000-0000-0000-0000-0000000000b1')
     ON CONFLICT DO NOTHING $$,
  '42501', NULL, 'the revoker cannot revoke for an account other than the one set'
);
SELECT throws_ok(
  $$ INSERT INTO fleet_secret_revocations (account_id, environment, secret_id, version_id)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'production', 'models/openai', '00000000-0000-0000-0000-0000000000b2') $$,
  '23514', NULL, 'the environment is dev, stg or prod'
);
SELECT throws_ok($$ SELECT count(*) FROM fleet_secret_revocations $$, '42501', NULL, 'the revoker cannot select');
SELECT throws_ok($$ UPDATE fleet_secret_revocations SET revoked_at = now() $$, '42501', NULL, 'the revoker cannot update');
SELECT throws_ok($$ DELETE FROM fleet_secret_revocations $$, '42501', NULL, 'the revoker cannot delete');
SELECT throws_ok($$ SELECT count(*) FROM fleet_secret_versions $$, '42501', NULL, 'the revoker cannot select versions');
SELECT throws_ok($$ UPDATE fleet_secret_versions SET state = 'REVOKED' $$, '42501', NULL, 'the revoker cannot update versions');
SELECT throws_ok($$ DELETE FROM fleet_secret_versions $$, '42501', NULL, 'the revoker cannot delete versions');
RESET ROLE;

-- The engine and the intake ----------------------------------------------------------

SET LOCAL ROLE robotelos_engine;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);
SELECT is((SELECT count(*)::int FROM fleet_secret_revocations), 1, 'the engine reads the revocations of the account set');
SELECT throws_ok(
  $$ INSERT INTO fleet_secret_revocations (account_id, environment, secret_id, version_id)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'dev', 'x', '00000000-0000-0000-0000-0000000000b3') $$,
  '42501', NULL, 'the engine cannot insert a revocation'
);
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa2', true);
SELECT is((SELECT count(*)::int FROM fleet_secret_revocations), 0, 'a foreign account reads nothing');
RESET ROLE;

SET LOCAL ROLE robotelos_secret_intake;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);
SELECT is((SELECT count(*)::int FROM fleet_secret_revocations), 1, 'the intake reads the revocations of the account set');
SELECT throws_ok(
  $$ INSERT INTO fleet_secret_revocations (account_id, environment, secret_id, version_id)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'dev', 'x', '00000000-0000-0000-0000-0000000000b3') $$,
  '42501', NULL, 'the intake cannot insert a revocation'
);
SELECT throws_ok($$ UPDATE fleet_secret_revocations SET revoked_at = now() $$, '42501', NULL, 'the intake cannot update');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
