-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the personal connections and their credentials (db/data/migrations/20270121140000, ADR 0060). Only the broker reaches them, and
-- only the rows of the account and the person set on its transaction.

BEGIN;

SELECT plan(33);

-- Structure ------------------------------------------------------------------

SELECT has_table('personal_connections');
SELECT has_table('personal_credential_versions');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relname IN ('personal_connections', 'personal_credential_versions')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced'
);
SELECT has_role('robotelos_broker');
SELECT is((SELECT rolcanlogin OR rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = 'robotelos_broker'), false, 'the broker role cannot log in or pass row level security');

SELECT table_privs_are('personal_connections', 'robotelos_broker', ARRAY['SELECT', 'INSERT'], 'the broker reads and adds connections');
SELECT table_privs_are('personal_credential_versions', 'robotelos_broker', ARRAY['SELECT', 'INSERT'], 'the broker reads and adds credentials');
SELECT column_privs_are('personal_connections', 'state', 'robotelos_broker', ARRAY['SELECT', 'INSERT', 'UPDATE'], 'the broker ends a connection');
SELECT column_privs_are('personal_connections', 'principal', 'robotelos_broker', ARRAY['SELECT', 'INSERT'], 'the person of a connection never changes');
SELECT column_privs_are('personal_connections', 'destination', 'robotelos_broker', ARRAY['SELECT', 'INSERT'], 'the destination of a connection never changes');
SELECT is_empty(
  $$ SELECT grantee, table_name FROM information_schema.role_table_grants
      WHERE table_schema = current_schema() AND table_name IN ('personal_connections', 'personal_credential_versions')
        AND grantee <> 'robotelos_broker' AND grantee NOT IN (SELECT rolname FROM pg_roles WHERE rolsuper) $$,
  'no other role and not PUBLIC has a right on them'
);

-- One person's rows ------------------------------------------------------------

SET LOCAL ROLE robotelos_broker;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true), set_config('robotelos.principal', 'par_anna', true);

SELECT lives_ok(
  $$ INSERT INTO personal_connections (account_id, connection_id, principal, environment, kind, destination, via, credential_version_id)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'par_anna', 'dev', 'calendar', 'https://calendar.example', 'direct', '00000000-0000-0000-0000-0000000000b1') $$,
  'the broker adds a connection of the person');
SELECT lives_ok(
  $$ INSERT INTO personal_credential_versions (account_id, connection_id, principal, version_id, format_version, wrapped_dek, kek_id, kek_version, nonce, ciphertext)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'par_anna', '00000000-0000-0000-0000-0000000000b1', 2, '\x01', 'file:test', 1, '\x000000000000000000000000', '\x02') $$,
  'and its credential');

PREPARE connect_as(text, text, text, text, text) AS
  INSERT INTO personal_connections (account_id, connection_id, principal, environment, kind, destination, via, credential_version_id)
  VALUES ('00000000-0000-0000-0000-00000000aaa1', gen_random_uuid(), $1, $2, $3, $4, $5, gen_random_uuid());
SELECT throws_ok($$ EXECUTE connect_as('par_ben', 'dev', 'calendar', 'https://calendar.example', 'direct') $$, '42501', NULL, 'not a connection of another person');
SELECT throws_ok($$ EXECUTE connect_as('par_anna', 'dev', 'calendar', 'https://calendar.example', 'direct') $$, '23505', NULL, 'one active connection for a principal, environment and kind');
SELECT lives_ok($$ EXECUTE connect_as('par_anna', 'prod', 'calendar', 'https://calendar.example', 'direct') $$, 'another environment has its own');
SELECT lives_ok($$ EXECUTE connect_as('par_anna', 'dev', 'mail', 'https://mail.example:8443', 'direct') $$, 'another kind has its own');
SELECT throws_ok($$ EXECUTE connect_as('par_anna', 'dev', 'k1', 'https://calendar.example', 'gateway:portal') $$, '23514', NULL, 'not through a gateway');
SELECT throws_ok($$ EXECUTE connect_as('par_anna', 'dev', 'k1', 'https://calendar.example', NULL) $$, '23502', NULL, 'not by an unknown path');
SELECT throws_ok($$ EXECUTE connect_as('par_anna', 'dev', 'k1', 'http://calendar.example', 'direct') $$, '23514', NULL, 'not without TLS');
SELECT throws_ok($$ EXECUTE connect_as('par_anna', 'dev', 'k1', 'https://calendar.example/path', 'direct') $$, '23514', NULL, 'a destination is an origin without a path');
SELECT throws_ok($$ EXECUTE connect_as('par_anna', 'dev', 'k1', 'https://good.example@bad.example', 'direct') $$, '23514', NULL, 'and names no user');
SELECT throws_ok($$ EXECUTE connect_as('par_anna', 'production', 'k1', 'https://calendar.example', 'direct') $$, '23514', NULL, 'the environment is dev, stg or prod');
SELECT throws_ok(
  $$ INSERT INTO personal_credential_versions (account_id, connection_id, principal, version_id, format_version, wrapped_dek, kek_id, kek_version, nonce, ciphertext)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'par_anna', '00000000-0000-0000-0000-0000000000b2', 1, '\x01', 'file:test', 1, '\x000000000000000000000000', '\x02') $$,
  '23514', NULL, 'a credential of format 1 names no person and is refused');
SELECT throws_ok($$ UPDATE personal_credential_versions SET ciphertext = '\x03' $$, '42501', NULL, 'a credential never changes');
SELECT throws_ok($$ UPDATE personal_connections SET principal = 'par_ben' $$, '42501', NULL, 'a connection never changes its person');
SELECT throws_ok($$ DELETE FROM personal_connections $$, '42501', NULL, 'nothing is deleted');

-- Another person of the same account ----------------------------------------------

SELECT set_config('robotelos.principal', 'par_ben', true);
SELECT is((SELECT count(*)::int FROM personal_connections) + (SELECT count(*)::int FROM personal_credential_versions), 0, 'another person of the account sees nothing');
SELECT throws_ok(
  $$ INSERT INTO personal_credential_versions (account_id, connection_id, principal, version_id, format_version, wrapped_dek, kek_id, kek_version, nonce, ciphertext)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'par_ben', '00000000-0000-0000-0000-0000000000b3', 2, '\x01', 'file:test', 1, '\x000000000000000000000000', '\x02') $$,
  '23503', NULL, 'and adds no credential to a connection that is not theirs');

-- The same name in another account, and nobody -----------------------------------------

SELECT set_config('robotelos.principal', 'par_anna', true), set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa2', true);
SELECT is((SELECT count(*)::int FROM personal_connections), 0, 'the same person id in another account sees nothing');
SELECT set_config('robotelos.principal', '', true), set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);
SELECT is((SELECT count(*)::int FROM personal_connections), 0, 'without a person nothing is seen');
RESET ROLE;

SET LOCAL ROLE robotelos_engine;
SELECT throws_ok($$ SELECT count(*) FROM personal_connections $$, '42501', NULL, 'the engine cannot read connections');
SELECT throws_ok($$ SELECT count(*) FROM personal_credential_versions $$, '42501', NULL, 'the engine cannot read credentials');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
