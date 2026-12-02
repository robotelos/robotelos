-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: an account reads the fleets granted to it (migration 20261119100000).
--
-- What these tests pin down, as the application role (robotelos_app, the accounts' login) would experience it:
--   * an account sees the fleets granted to it and no other, and of a granted fleet its session and its pools,
--   * of what a fleet reports about releases an account sees its own (named "<account id>/<agent id>/<environment>")
--     and not the releases of another account that the same fleet serves,
--   * the account sees its own grants only, so it cannot learn which other accounts a fleet serves,
--   * column privileges keep back what the view does not need: credentials, creation times, messages, digests, epochs,
--   * the role cannot write any of it,
--   * without an account in the session nothing is visible.

BEGIN;

SELECT plan(29);

-- Test data, written as the table owner ------------------------------------------------------------------

INSERT INTO robotelos_users (user_id, email) VALUES
  ('00000000-0000-0000-0000-0000000000a1', 'owner1@example.test'),
  ('00000000-0000-0000-0000-0000000000a2', 'owner2@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'One', 'one'),
  ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000a2', 'Two', 'two');
INSERT INTO fleets (id, name, fleet_class) VALUES
  ('00000000-0000-0000-0000-0000000000f1', 'shared', 'nonprod'),
  ('00000000-0000-0000-0000-0000000000f2', 'only-one', 'prod'),
  ('00000000-0000-0000-0000-0000000000f3', 'only-two', 'nonprod'),
  ('00000000-0000-0000-0000-0000000000f4', 'nobody', 'nonprod');
INSERT INTO fleet_registrations (fleet_id, credential_hash) VALUES
  ('00000000-0000-0000-0000-0000000000f1', 'hash-1'), ('00000000-0000-0000-0000-0000000000f3', 'hash-3');
INSERT INTO fleet_account_grants (fleet_id, account_id) VALUES
  ('00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000b1'),
  ('00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000b2'),
  ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000b1'),
  ('00000000-0000-0000-0000-0000000000f3', '00000000-0000-0000-0000-0000000000b2');
INSERT INTO fleet_observation_sessions (fleet_id, epoch, agent_version) VALUES
  ('00000000-0000-0000-0000-0000000000f1', 'e1', 'v1'),
  ('00000000-0000-0000-0000-0000000000f2', 'e2', 'v1'),
  ('00000000-0000-0000-0000-0000000000f3', 'e3', 'v1'),
  ('00000000-0000-0000-0000-0000000000f4', 'e4', 'v1');
INSERT INTO fleet_observed_objects (fleet_id, kind, name, phase, ready_replicas, message, epoch, seq) VALUES
  ('00000000-0000-0000-0000-0000000000f1', 'release', '00000000-0000-0000-0000-0000000000b1/a1/dev', 'Ready', 0, 'one', 'e1', 1),
  ('00000000-0000-0000-0000-0000000000f1', 'release', '00000000-0000-0000-0000-0000000000b2/a2/dev', 'Degraded', 0, 'two', 'e1', 2),
  ('00000000-0000-0000-0000-0000000000f1', 'pool', 'pool-shared', '', 2, '', 'e1', 3),
  ('00000000-0000-0000-0000-0000000000f2', 'pool', 'pool-one', '', 1, '', 'e2', 1),
  ('00000000-0000-0000-0000-0000000000f3', 'release', '00000000-0000-0000-0000-0000000000b2/a3/dev', 'Ready', 0, 'two', 'e3', 1),
  ('00000000-0000-0000-0000-0000000000f3', 'pool', 'pool-two', '', 5, '', 'e3', 2),
  ('00000000-0000-0000-0000-0000000000f4', 'pool', 'pool-nobody', '', 7, '', 'e4', 1);

-- Account one -------------------------------------------------------------------------------------------

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b1', true);

SELECT results_eq($$ SELECT name FROM fleets ORDER BY name $$, $$ VALUES ('only-one'::text), ('shared') $$,
  'account one sees the fleets granted to it, and not the fleet of account two or the one granted to nobody');
SELECT is((SELECT count(*)::int FROM fleet_account_grants), 2, 'account one sees its own grants only, so it does not learn that account two shares a fleet');
SELECT is((SELECT count(*)::int FROM fleet_account_grants WHERE account_id <> '00000000-0000-0000-0000-0000000000b1'), 0, 'no grant of another account is visible');
SELECT is((SELECT count(*)::int FROM fleet_observation_sessions), 2, 'account one sees the sessions of its two fleets');
SELECT is((SELECT count(*)::int FROM fleet_observation_sessions WHERE fleet_id IN ('00000000-0000-0000-0000-0000000000f3', '00000000-0000-0000-0000-0000000000f4')), 0, 'and no other session');
SELECT results_eq($$ SELECT kind, name FROM fleet_observed_objects WHERE fleet_id = '00000000-0000-0000-0000-0000000000f1' ORDER BY kind, name $$,
  $$ VALUES ('pool'::text, 'pool-shared'::text), ('release', '00000000-0000-0000-0000-0000000000b1/a1/dev') $$,
  'on the shared fleet account one sees the pool and its own release, not the release of account two');
SELECT is((SELECT count(*)::int FROM fleet_observed_objects), 3, 'account one sees three observed objects in all: its release and the pools of its two fleets');
SELECT is((SELECT count(*)::int FROM fleet_observed_objects WHERE fleet_id IN ('00000000-0000-0000-0000-0000000000f3', '00000000-0000-0000-0000-0000000000f4')), 0, 'and nothing of the fleets that are not granted to it');

-- What the role cannot read -------------------------------------------------------------------------------

SELECT throws_ok($$ SELECT credential_hash FROM fleet_registrations $$, '42501', NULL, 'the credential hashes of fleets are not readable by an account');
SELECT throws_ok($$ SELECT created_at FROM fleets $$, '42501', NULL, 'only the id, name, class and status of a fleet are readable');
SELECT throws_ok($$ SELECT message FROM fleet_observed_objects $$, '42501', NULL, 'what a fleet says about an object is not readable');
SELECT throws_ok($$ SELECT digest FROM fleet_observed_objects $$, '42501', NULL, 'the digest of an observed object is not readable');
SELECT throws_ok($$ SELECT epoch FROM fleet_observation_sessions $$, '42501', NULL, 'the epoch of a session is not readable');
SELECT lives_ok($$ SELECT id, name, fleet_class, status FROM fleets $$, 'the columns the view needs are readable');

-- What the role cannot write ------------------------------------------------------------------------------

SELECT throws_ok($$ INSERT INTO fleet_account_grants (fleet_id, account_id) VALUES ('00000000-0000-0000-0000-0000000000f3', '00000000-0000-0000-0000-0000000000b1') $$,
  '42501', NULL, 'an account cannot grant itself a fleet');
SELECT throws_ok($$ DELETE FROM fleet_account_grants $$, '42501', NULL, 'an account cannot revoke a grant');
SELECT throws_ok($$ UPDATE fleets SET status = 'disabled' $$, '42501', NULL, 'an account cannot change a fleet');
SELECT throws_ok($$ DELETE FROM fleet_observation_sessions $$, '42501', NULL, 'an account cannot change what a fleet observes');
SELECT throws_ok($$ INSERT INTO fleet_observed_objects (fleet_id, kind, name, epoch, seq) VALUES ('00000000-0000-0000-0000-0000000000f1', 'pool', 'x', 'e', 1) $$,
  '42501', NULL, 'an account cannot report an object');

-- Account two -------------------------------------------------------------------------------------------

SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b2', true);

SELECT results_eq($$ SELECT name FROM fleets ORDER BY name $$, $$ VALUES ('only-two'::text), ('shared') $$, 'account two sees its own two fleets');
SELECT results_eq($$ SELECT kind, name FROM fleet_observed_objects WHERE fleet_id = '00000000-0000-0000-0000-0000000000f1' ORDER BY kind, name $$,
  $$ VALUES ('pool'::text, 'pool-shared'::text), ('release', '00000000-0000-0000-0000-0000000000b2/a2/dev') $$,
  'on the shared fleet account two sees the pool and its own release, not the release of account one');
SELECT is((SELECT count(*)::int FROM fleet_observed_objects WHERE fleet_id = '00000000-0000-0000-0000-0000000000f2'), 0, 'account two sees nothing of the fleet granted to account one only');
SELECT is((SELECT count(*)::int FROM fleet_account_grants), 2, 'account two sees its own two grants');

-- No account in the session -------------------------------------------------------------------------------

SELECT set_config('robotelos.account_id', '', true);

SELECT is((SELECT count(*)::int FROM fleets), 0, 'without an account in the session no fleet is visible');
SELECT is((SELECT count(*)::int FROM fleet_observed_objects), 0, 'and nothing it observes');
SELECT is((SELECT count(*)::int FROM fleet_account_grants), 0, 'and no grant');

-- Privileges -----------------------------------------------------------------------------------------------

RESET ROLE;
SELECT ok(NOT has_table_privilege('robotelos_app', 'fleet_observed_objects', 'SELECT'), 'there is no privilege on every column of the observed objects, only on named ones');
SELECT ok(NOT has_table_privilege('robotelos_app', 'fleet_registrations', 'SELECT'), 'robotelos_app has no privilege on the fleet credentials');
SELECT ok(has_table_privilege('robotelos_control', 'fleet_observed_objects', 'SELECT') AND has_table_privilege('robotelos_fleet', 'fleet_observed_objects', 'INSERT'),
  'the platform roles keep what they had');

SELECT * FROM finish();
ROLLBACK;
