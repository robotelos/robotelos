-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: which secret versions a fleet was granted, which were revoked, and the per-fleet state of a revocation
-- (migrations 20261207100000, 20261207100100 and 20261207100200; docs/architecture/plan-secrets-3b.md, steps 0b and 0d).
--
-- What these tests pin down:
--   * row level security is forced on the three tables, and an account reads and writes only its own rows,
--   * an account records a version only for a fleet granted to it, and revokes only a version it recorded,
--     in its own name (requested_by is the user of the session),
--   * a revocation is idempotent (ON CONFLICT DO NOTHING) and lands in one transaction with its outbox and audit rows,
--   * the fleet role reads the versions granted to its own fleet and the revocations of the accounts granted to it, nothing else,
--   * the fleet role reads and writes the states of its own fleet for the accounts still granted to it, only APPLIED or
--     UNRESOLVED, only the state column, and never deletes one (plan v7, migration 20261207100200),
--   * nobody (no role but a superuser) may UPDATE, DELETE or TRUNCATE secret_versions or secret_revocations, or
--     DELETE or TRUNCATE secret_version_states,
--   * a state names a version granted to that fleet and a revocation of it, APPLIED is terminal, and UNRESOLVED never
--     moves back to REQUESTED,
--   * kind "secret" observations and the events secret.revoked and secret.unresolved are allowed, fleet level only.
-- No secret value appears anywhere: the tables hold references and version ids only.

BEGIN;

SELECT plan(107);

-- Test data, written as the table owner ------------------------------------------------------------------

INSERT INTO robotelos_users (user_id, email) VALUES
  ('00000000-0000-0000-0000-0000000000a1', 'owner1@example.test'),
  ('00000000-0000-0000-0000-0000000000a2', 'owner2@example.test');
INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'One', 'one'),
  ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000a2', 'Two', 'two');
INSERT INTO fleets (id, name, fleet_class) VALUES
  ('00000000-0000-0000-0000-0000000000f1', 'shared', 'nonprod'),
  ('00000000-0000-0000-0000-0000000000f2', 'only-one', 'nonprod'),
  ('00000000-0000-0000-0000-0000000000f3', 'only-two', 'prod');
INSERT INTO fleet_account_grants (fleet_id, account_id) VALUES
  ('00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000b1'),
  ('00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000b2'),
  ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000b1'),
  ('00000000-0000-0000-0000-0000000000f3', '00000000-0000-0000-0000-0000000000b2');

-- Version 1 of account one is granted to fleets f1 and f2; version 2 of account two to f1; version 3 of account two to f3.
INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f1', 'dev', 'secret://models/m1', '10000000-0000-0000-0000-000000000001'),
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f2', 'dev', 'secret://models/m1', '10000000-0000-0000-0000-000000000001'),
  ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000f1', 'dev', 'secret://models/m2', '10000000-0000-0000-0000-000000000002'),
  ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000f3', 'prod', 'secret://mcp-bindings/x', '10000000-0000-0000-0000-000000000003');
INSERT INTO secret_revocations (account_id, environment, secret_ref, version_id, requested_by) VALUES
  ('00000000-0000-0000-0000-0000000000b2', 'prod', 'secret://mcp-bindings/x', '10000000-0000-0000-0000-000000000003', '00000000-0000-0000-0000-0000000000a2');

-- Shape ----------------------------------------------------------------------------------------------------

SELECT has_table(t) FROM unnest(ARRAY['secret_versions', 'secret_revocations', 'secret_version_states']) AS t;
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname IN ('secret_versions', 'secret_revocations', 'secret_version_states')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on the three secret tables');
SELECT col_is_pk('secret_versions', ARRAY['account_id', 'fleet_id', 'environment', 'version_id'], 'a version is granted once per fleet and environment');
SELECT col_is_pk('secret_revocations', ARRAY['account_id', 'environment', 'version_id'], 'a version is revoked once per account and environment');
SELECT col_is_pk('secret_version_states', ARRAY['account_id', 'fleet_id', 'environment', 'version_id'], 'one state per fleet and version');

-- Privileges: nobody changes or removes a grant record or a revocation --------------------------------------

SELECT table_privs_are('secret_versions', 'robotelos_app', ARRAY['INSERT', 'SELECT'], 'an account records and reads its grant records');
SELECT table_privs_are('secret_revocations', 'robotelos_app', ARRAY['INSERT', 'SELECT'], 'an account revokes and reads its revocations');
SELECT table_privs_are('secret_version_states', 'robotelos_app', ARRAY['SELECT'], 'an account only reads the states');
SELECT table_privs_are('secret_versions', 'robotelos_control', ARRAY['SELECT'], 'the control plane reads grant records');
SELECT table_privs_are('secret_revocations', 'robotelos_control', ARRAY['SELECT'], 'the control plane reads revocations');
SELECT table_privs_are('secret_version_states', 'robotelos_control', ARRAY['INSERT', 'SELECT', 'UPDATE'], 'the control plane writes the states and never deletes one');
SELECT table_privs_are('secret_versions', 'robotelos_fleet', ARRAY['SELECT'], 'a fleet reads its grant records');
SELECT table_privs_are('secret_revocations', 'robotelos_fleet', ARRAY['SELECT'], 'a fleet reads the revocations of its accounts');
SELECT table_privs_are('secret_version_states', 'robotelos_fleet', ARRAY['INSERT', 'SELECT'], 'a fleet reads and records states, and never deletes one');
SELECT column_privs_are('secret_version_states', 'state', 'robotelos_fleet', ARRAY['INSERT', 'SELECT', 'UPDATE'], 'a fleet changes the state of a state');
SELECT column_privs_are('secret_version_states', 'updated_at', 'robotelos_fleet', ARRAY['INSERT', 'SELECT'], 'and no other column');
SELECT column_privs_are('secret_version_states', 'fleet_id', 'robotelos_fleet', ARRAY['INSERT', 'SELECT'], 'not even the fleet of a state');
SELECT has_index('secret_versions', 'idx_secret_versions_fleet_version', ARRAY['fleet_id', 'version_id'], 'the grant records of a fleet are found by version id');
SELECT ok(NOT (has_table_privilege('public', t, 'SELECT') OR has_table_privilege('public', t, 'INSERT')
              OR has_table_privilege('public', t, 'UPDATE') OR has_table_privilege('public', t, 'DELETE')), 'PUBLIC has no access to ' || t)
  FROM unnest(ARRAY['secret_versions', 'secret_revocations', 'secret_version_states']) AS t;
-- Built-in pg_* roles (pg_write_all_data) are cluster administration, like a superuser.
SELECT is_empty(
  $$ SELECT r.rolname FROM pg_roles r
      WHERE NOT r.rolsuper AND r.rolname NOT LIKE 'pg\_%'
        AND (has_table_privilege(r.oid, 'secret_versions', 'UPDATE') OR has_table_privilege(r.oid, 'secret_versions', 'DELETE')
          OR has_table_privilege(r.oid, 'secret_versions', 'TRUNCATE')
          OR has_table_privilege(r.oid, 'secret_revocations', 'UPDATE') OR has_table_privilege(r.oid, 'secret_revocations', 'DELETE')
          OR has_table_privilege(r.oid, 'secret_revocations', 'TRUNCATE')
          OR has_table_privilege(r.oid, 'secret_version_states', 'DELETE') OR has_table_privilege(r.oid, 'secret_version_states', 'TRUNCATE')) $$,
  'no role but a superuser may update or delete a grant record or a revocation, or delete a state');

-- Account one as the application ------------------------------------------------------------------------------

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b1', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a1', true);

SELECT is((SELECT count(*)::int FROM secret_versions), 2, 'account one reads its two grant records');
SELECT is((SELECT count(*)::int FROM secret_versions WHERE account_id <> '00000000-0000-0000-0000-0000000000b1'), 0, 'and none of account two');
SELECT is((SELECT count(*)::int FROM secret_revocations), 0, 'account one does not read the revocation of account two');

SELECT lives_ok(
  $$ INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f2', 'dev', 'secret://models/m1', '10000000-0000-0000-0000-000000000004') $$,
  'an account records a version granted to a fleet of its own');
SELECT throws_ok(
  $$ INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id)
     VALUES ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000f1', 'dev', 'secret://models/m2', '10000000-0000-0000-0000-000000000005') $$,
  '42501', NULL, 'an account cannot record a version in another account');
SELECT throws_ok(
  $$ INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f3', 'prod', 'secret://models/m1', '10000000-0000-0000-0000-000000000006') $$,
  '42501', NULL, 'an account cannot record a version for a fleet not granted to it');
SELECT throws_ok(
  $$ INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f1', 'dev', 'secret://models/other', '10000000-0000-0000-0000-000000000001') $$,
  '23505', NULL, 'one version id never names two secrets');
SELECT throws_ok(
  $$ INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f1', 'prod', 'secret://models/m1', '10000000-0000-0000-0000-000000000001') $$,
  '23505', NULL, 'one version id never names two environments');
SELECT throws_ok(
  $$ INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f1', 'dev', 'models/m1', '10000000-0000-0000-0000-000000000007') $$,
  '23514', NULL, 'a grant record holds a secret:// reference');
SELECT throws_ok(
  $$ INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f1', 'draft', 'secret://models/m1', '10000000-0000-0000-0000-000000000008') $$,
  '23514', NULL, 'a grant record names dev, stg or prod');
SELECT throws_ok($$ UPDATE secret_versions SET secret_ref = 'secret://models/x' $$, '42501', NULL, 'an account cannot change a grant record');
SELECT throws_ok($$ DELETE FROM secret_versions $$, '42501', NULL, 'an account cannot delete a grant record');

-- One transaction: the revocation, the outbox row that makes the reconciler bump the fleets' revisions, the audit entry.
SELECT lives_ok(
  $$ INSERT INTO secret_revocations (account_id, environment, secret_ref, version_id, requested_by)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'dev', 'secret://models/m1', '10000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-0000000000a1') $$,
  'an account revokes a version it recorded');
SELECT lives_ok(
  $$ INSERT INTO outbox_events (account_id, event_type, payload)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'secret.revoked', '{"versionId":"10000000-0000-0000-0000-000000000001"}') $$,
  'in the same transaction it appends the outbox row');
SELECT lives_ok(
  $$ INSERT INTO audit_events (account_id, actor_user_id, action, resource_type, resource_id, detail)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', 'secret.revoke', 'secret', 'secret://models/m1',
             '{"versionId":"10000000-0000-0000-0000-000000000001","environment":"dev"}') $$,
  'and the audit entry');
SELECT lives_ok(
  $$ INSERT INTO secret_revocations (account_id, environment, secret_ref, version_id, requested_by)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'dev', 'secret://models/m1', '10000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-0000000000a1')
     ON CONFLICT DO NOTHING $$,
  'a repeated revocation succeeds and changes nothing');
SELECT throws_ok(
  $$ INSERT INTO secret_revocations (account_id, environment, secret_ref, version_id, requested_by)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'dev', 'secret://models/m1', '10000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-0000000000a1') $$,
  '23505', NULL, 'a version is revoked once');
SELECT is((SELECT count(*)::int FROM secret_revocations), 1, 'the account reads its one revocation');
SELECT throws_ok(
  $$ INSERT INTO secret_revocations (account_id, environment, secret_ref, version_id, requested_by)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'dev', 'secret://models/m1', '10000000-0000-0000-0000-000000000004', '00000000-0000-0000-0000-0000000000a2') $$,
  '42501', NULL, 'a revocation is requested in the name of the session''s user and nobody else');
SELECT throws_ok(
  $$ INSERT INTO secret_revocations (account_id, environment, secret_ref, version_id, requested_by)
     VALUES ('00000000-0000-0000-0000-0000000000b2', 'dev', 'secret://models/m2', '10000000-0000-0000-0000-000000000002', '00000000-0000-0000-0000-0000000000a1') $$,
  '42501', NULL, 'an account cannot revoke a version of another account');
SELECT throws_ok(
  $$ INSERT INTO secret_revocations (account_id, environment, secret_ref, version_id, requested_by)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'dev', 'secret://models/m1', '10000000-0000-0000-0000-0000000000ff', '00000000-0000-0000-0000-0000000000a1') $$,
  '23503', NULL, 'an account cannot revoke a version it never recorded');
SELECT throws_ok(
  $$ INSERT INTO secret_revocations (account_id, environment, secret_ref, version_id, requested_by)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'dev', 'secret://models/m9', '10000000-0000-0000-0000-000000000004', '00000000-0000-0000-0000-0000000000a1') $$,
  '23503', NULL, 'a revocation names the secret its version belongs to');
SELECT throws_ok(
  $$ INSERT INTO secret_revocations (account_id, environment, secret_ref, version_id, requested_by)
     VALUES ('00000000-0000-0000-0000-0000000000b1', 'prod', 'secret://models/m1', '10000000-0000-0000-0000-000000000004', '00000000-0000-0000-0000-0000000000a1') $$,
  '23503', NULL, 'a revocation names the environment its version belongs to');
SELECT throws_ok($$ UPDATE secret_revocations SET requested_at = now() $$, '42501', NULL, 'an account cannot change a revocation');
SELECT throws_ok($$ DELETE FROM secret_revocations $$, '42501', NULL, 'an account cannot withdraw a revocation');
SELECT throws_ok(
  $$ INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f1', 'dev', 'secret://models/m1', '10000000-0000-0000-0000-000000000001', 'APPLIED') $$,
  '42501', NULL, 'an account cannot write a state');

-- Account two as the application ------------------------------------------------------------------------------

SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b2', true);
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000a2', true);
SELECT is((SELECT count(*)::int FROM secret_versions), 2, 'account two reads its own two grant records');
SELECT is((SELECT count(*)::int FROM secret_revocations), 1, 'and its own revocation, not the one of account one');

-- Without an account nothing is visible and nothing can be written.
SELECT set_config('robotelos.account_id', '', true);
SELECT is((SELECT count(*)::int FROM secret_versions) + (SELECT count(*)::int FROM secret_revocations), 0, 'without an account in the session nothing is visible');
RESET ROLE;

SELECT is((SELECT count(*)::int FROM outbox_events WHERE event_type = 'secret.revoked'), 1, 'the outbox row of the revocation was committed with it');
SELECT is((SELECT count(*)::int FROM audit_events WHERE action = 'secret.revoke'), 1, 'and the audit entry');

-- The fleet role ----------------------------------------------------------------------------------------------

SET LOCAL ROLE robotelos_fleet;
SELECT set_config('robotelos.fleet_id', '00000000-0000-0000-0000-0000000000f2', true);
SELECT results_eq($$ SELECT version_id::text FROM secret_versions ORDER BY version_id $$,
  $$ VALUES ('10000000-0000-0000-0000-000000000001'::text), ('10000000-0000-0000-0000-000000000004') $$,
  'fleet f2 reads the versions granted to it, not those granted to f1 or f3');
SELECT results_eq($$ SELECT version_id::text FROM secret_revocations $$, $$ VALUES ('10000000-0000-0000-0000-000000000001'::text) $$,
  'fleet f2 reads the revocations of account one, which is granted to it, and not those of account two');

SELECT set_config('robotelos.fleet_id', '00000000-0000-0000-0000-0000000000f1', true);
SELECT is((SELECT count(*)::int FROM secret_versions), 2, 'fleet f1 reads the versions granted to it by both its accounts');
SELECT is((SELECT count(*)::int FROM secret_revocations), 2, 'and the revocations of both its accounts');

SELECT set_config('robotelos.fleet_id', '00000000-0000-0000-0000-0000000000f3', true);
SELECT results_eq($$ SELECT version_id::text FROM secret_versions $$, $$ VALUES ('10000000-0000-0000-0000-000000000003'::text) $$,
  'fleet f3 reads only its own grant record');
SELECT results_eq($$ SELECT version_id::text FROM secret_revocations $$, $$ VALUES ('10000000-0000-0000-0000-000000000003'::text) $$,
  'and only the revocation of account two');
SELECT throws_ok(
  $$ INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id)
     VALUES ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000f3', 'prod', 'secret://models/m2', '10000000-0000-0000-0000-000000000009') $$,
  '42501', NULL, 'a fleet cannot record a grant');
SELECT throws_ok(
  $$ INSERT INTO secret_revocations (account_id, environment, secret_ref, version_id, requested_by)
     VALUES ('00000000-0000-0000-0000-0000000000b2', 'dev', 'secret://models/m2', '10000000-0000-0000-0000-000000000002', '00000000-0000-0000-0000-0000000000a2') $$,
  '42501', NULL, 'a fleet cannot revoke');
SELECT throws_ok($$ UPDATE secret_versions SET recorded_at = now() $$, '42501', NULL, 'a fleet cannot change a grant record');
SELECT throws_ok($$ DELETE FROM secret_revocations $$, '42501', NULL, 'a fleet cannot withdraw a revocation');
SELECT is((SELECT count(*)::int FROM secret_version_states), 0, 'a fleet reads no state before one is written');

SELECT set_config('robotelos.fleet_id', '', true);
SELECT is((SELECT count(*)::int FROM secret_versions) + (SELECT count(*)::int FROM secret_revocations), 0, 'without a fleet in the session nothing is visible');
RESET ROLE;

-- A withdrawn account grant hides the account's records from the fleet at once.
DELETE FROM fleet_account_grants WHERE fleet_id = '00000000-0000-0000-0000-0000000000f2' AND account_id = '00000000-0000-0000-0000-0000000000b1';
SET LOCAL ROLE robotelos_fleet;
SELECT set_config('robotelos.fleet_id', '00000000-0000-0000-0000-0000000000f2', true);
SELECT is((SELECT count(*)::int FROM secret_versions) + (SELECT count(*)::int FROM secret_revocations), 0, 'a fleet no longer granted an account reads none of its records');
RESET ROLE;
INSERT INTO fleet_account_grants (fleet_id, account_id) VALUES ('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000b1');

-- The control plane writes the states -----------------------------------------------------------------------

SET LOCAL ROLE robotelos_control;
SELECT throws_ok($$ UPDATE secret_versions SET recorded_at = now() $$, '42501', NULL, 'the control plane cannot change a grant record');
SELECT throws_ok($$ DELETE FROM secret_revocations $$, '42501', NULL, 'the control plane cannot withdraw a revocation');
SELECT lives_ok(
  $$ INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f1', 'dev', 'secret://models/m1', '10000000-0000-0000-0000-000000000001', 'REQUESTED'),
            ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f2', 'dev', 'secret://models/m1', '10000000-0000-0000-0000-000000000001', 'UNRESOLVED') $$,
  'the control plane records a state per fleet that holds the revoked version');
SELECT throws_ok(
  $$ INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f3', 'dev', 'secret://models/m1', '10000000-0000-0000-0000-000000000001', 'REQUESTED') $$,
  '23503', NULL, 'a state names a fleet the version was granted to');
SELECT throws_ok(
  $$ INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state)
     VALUES ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000f1', 'dev', 'secret://models/m2', '10000000-0000-0000-0000-000000000002', 'REQUESTED') $$,
  '23503', NULL, 'a state names a version that was revoked');
SELECT throws_ok(
  $$ INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state)
     VALUES ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000f3', 'prod', 'secret://mcp-bindings/x', '10000000-0000-0000-0000-000000000003', 'REVOKED') $$,
  '23514', NULL, 'a state is REQUESTED, APPLIED or UNRESOLVED');
SELECT lives_ok(
  $$ UPDATE secret_version_states SET state = 'APPLIED' WHERE fleet_id = '00000000-0000-0000-0000-0000000000f1' $$,
  'REQUESTED moves to APPLIED');
SELECT throws_ok(
  $$ UPDATE secret_version_states SET state = 'REQUESTED' WHERE fleet_id = '00000000-0000-0000-0000-0000000000f2' $$,
  '23514', NULL, 'UNRESOLVED never moves back to REQUESTED');
SELECT throws_ok(
  $$ UPDATE secret_version_states SET state = 'REQUESTED' WHERE fleet_id = '00000000-0000-0000-0000-0000000000f1' $$,
  '23514', NULL, 'APPLIED never moves back to REQUESTED');
SELECT throws_ok(
  $$ UPDATE secret_version_states SET state = 'UNRESOLVED' WHERE fleet_id = '00000000-0000-0000-0000-0000000000f1' $$,
  '23514', NULL, 'APPLIED never moves to UNRESOLVED');
SELECT throws_ok(
  $$ UPDATE secret_version_states SET fleet_id = '00000000-0000-0000-0000-0000000000f2' WHERE fleet_id = '00000000-0000-0000-0000-0000000000f1' $$,
  '23514', NULL, 'a state never moves to another fleet or version');
SELECT lives_ok(
  $$ INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f1', 'dev', 'secret://models/m1', '10000000-0000-0000-0000-000000000001', 'APPLIED')
     ON CONFLICT (account_id, fleet_id, environment, version_id) DO UPDATE SET state = EXCLUDED.state, updated_at = now() $$,
  'a repeated APPLIED report (an agent restarted) is accepted and changes nothing');
SELECT throws_ok($$ DELETE FROM secret_version_states $$, '42501', NULL, 'nobody deletes a state');
RESET ROLE;

SELECT is((SELECT state FROM secret_version_states WHERE fleet_id = '00000000-0000-0000-0000-0000000000f1'), 'APPLIED', 'the state of f1 stays APPLIED');

-- An account reads its own states; another account does not.
SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b1', true);
SELECT is((SELECT count(*)::int FROM secret_version_states), 2, 'account one reads the states of its revocation');
SELECT throws_ok($$ UPDATE secret_version_states SET state = 'REQUESTED' $$, '42501', NULL, 'an account cannot change a state');
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-0000000000b2', true);
SELECT is((SELECT count(*)::int FROM secret_version_states), 0, 'account two reads none of the states of account one');
RESET ROLE;

-- The fleet writes the states of its own fleet (plan v7) ----------------------------------------------------------

SET LOCAL ROLE robotelos_control;
SELECT lives_ok(
  $$ INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state)
     VALUES ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000f3', 'prod', 'secret://mcp-bindings/x', '10000000-0000-0000-0000-000000000003', 'REQUESTED') $$,
  'the control plane records a requested revocation for fleet f3');
RESET ROLE;

SET LOCAL ROLE robotelos_fleet;
SELECT set_config('robotelos.fleet_id', '00000000-0000-0000-0000-0000000000f3', true);
SELECT results_eq($$ SELECT version_id::text, state FROM secret_version_states $$,
  $$ VALUES ('10000000-0000-0000-0000-000000000003'::text, 'REQUESTED'::text) $$,
  'fleet f3 reads the state of its own fleet and none of f1 or f2');
SELECT lives_ok(
  $$ INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state)
     VALUES ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000f3', 'prod', 'secret://mcp-bindings/x', '10000000-0000-0000-0000-000000000003', 'APPLIED')
     ON CONFLICT (account_id, fleet_id, environment, version_id) DO UPDATE SET state = EXCLUDED.state
     WHERE secret_version_states.state <> 'APPLIED' AND secret_version_states.state IS DISTINCT FROM EXCLUDED.state $$,
  'the fleet moves its REQUESTED state to APPLIED with the upsert of its report');
SELECT is((SELECT state FROM secret_version_states), 'APPLIED', 'the state of f3 is APPLIED');
SELECT lives_ok(
  $$ INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state)
     VALUES ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000f3', 'prod', 'secret://mcp-bindings/x', '10000000-0000-0000-0000-000000000003', 'UNRESOLVED')
     ON CONFLICT (account_id, fleet_id, environment, version_id) DO UPDATE SET state = EXCLUDED.state
     WHERE secret_version_states.state <> 'APPLIED' AND secret_version_states.state IS DISTINCT FROM EXCLUDED.state $$,
  'a late UNRESOLVED after APPLIED is a no-op, not an error');
SELECT is((SELECT state FROM secret_version_states), 'APPLIED', 'and the state stays APPLIED');
SELECT throws_ok(
  $$ INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state)
     VALUES ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000f3', 'prod', 'secret://mcp-bindings/x', '10000000-0000-0000-0000-0000000000ee', 'REQUESTED') $$,
  '42501', NULL, 'a fleet cannot write REQUESTED');
SELECT throws_ok(
  $$ INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state)
     VALUES ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000f1', 'dev', 'secret://models/m1', '10000000-0000-0000-0000-0000000000ee', 'APPLIED') $$,
  '42501', NULL, 'a fleet cannot write a state of another fleet');
SELECT lives_ok(
  $$ UPDATE secret_version_states SET state = 'APPLIED' WHERE fleet_id = '00000000-0000-0000-0000-0000000000f2' $$,
  'an update of another fleet''s state reaches no row');
SELECT throws_ok($$ UPDATE secret_version_states SET updated_at = now() $$, '42501', NULL, 'a fleet changes no column but the state');
SELECT throws_ok($$ DELETE FROM secret_version_states $$, '42501', NULL, 'a fleet cannot delete a state');
RESET ROLE;
SELECT is((SELECT state FROM secret_version_states WHERE fleet_id = '00000000-0000-0000-0000-0000000000f2'), 'UNRESOLVED',
  'the state of f2 was not changed by fleet f3');

-- f2 holds an UNRESOLVED state: its fleet may move it to APPLIED, never back to REQUESTED.
SET LOCAL ROLE robotelos_fleet;
SELECT set_config('robotelos.fleet_id', '00000000-0000-0000-0000-0000000000f2', true);
SELECT throws_ok($$ UPDATE secret_version_states SET state = 'REQUESTED' $$, '23514', NULL, 'a fleet cannot move UNRESOLVED back to REQUESTED');
SELECT lives_ok($$ UPDATE secret_version_states SET state = 'APPLIED' $$, 'the fleet moves its UNRESOLVED state to APPLIED');
SELECT is((SELECT state FROM secret_version_states), 'APPLIED', 'the state of f2 is APPLIED');
RESET ROLE;

-- A fleet no longer granted the account reads and writes none of its states.
DELETE FROM fleet_account_grants WHERE fleet_id = '00000000-0000-0000-0000-0000000000f3' AND account_id = '00000000-0000-0000-0000-0000000000b2';
SET LOCAL ROLE robotelos_fleet;
SELECT set_config('robotelos.fleet_id', '00000000-0000-0000-0000-0000000000f3', true);
SELECT is((SELECT count(*)::int FROM secret_version_states), 0, 'a fleet no longer granted the account reads none of its states');
SELECT throws_ok(
  $$ INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state)
     VALUES ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000f3', 'prod', 'secret://mcp-bindings/x', '10000000-0000-0000-0000-0000000000ef', 'UNRESOLVED') $$,
  '42501', NULL, 'and writes none');
RESET ROLE;
INSERT INTO fleet_account_grants (fleet_id, account_id) VALUES ('00000000-0000-0000-0000-0000000000f3', '00000000-0000-0000-0000-0000000000b2');

-- Observations and events of kind secret, fleet level only ------------------------------------------------------

INSERT INTO fleet_observation_sessions (fleet_id, epoch) VALUES ('00000000-0000-0000-0000-0000000000f1', 'e1');
SET LOCAL ROLE robotelos_fleet;
SELECT set_config('robotelos.fleet_id', '00000000-0000-0000-0000-0000000000f1', true);
SELECT lives_ok(
  $$ INSERT INTO fleet_observed_objects (fleet_id, kind, name, epoch, seq)
     VALUES ('00000000-0000-0000-0000-0000000000f1', 'secret', '10000000-0000-0000-0000-000000000001', 'e1', 1) $$,
  'a fleet records a secret observation');
SELECT throws_ok(
  $$ INSERT INTO fleet_observed_objects (fleet_id, kind, name, epoch, seq)
     VALUES ('00000000-0000-0000-0000-0000000000f1', 'secret', 'secret://models/m1', 'e1', 2) $$,
  '23514', NULL, 'a secret observation is not named by its slash-containing reference');
SELECT lives_ok(
  $$ INSERT INTO fleet_events (fleet_id, kind, message) VALUES
       ('00000000-0000-0000-0000-0000000000f1', 'secret.revoked', 'a revocation was applied'),
       ('00000000-0000-0000-0000-0000000000f1', 'secret.unresolved', 'a revocation could not be applied') $$,
  'a fleet records the events secret.revoked and secret.unresolved');
SELECT throws_ok(
  $$ INSERT INTO fleet_events (fleet_id, account_id, kind) VALUES
       ('00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000b1', 'secret.revoked') $$,
  '23514', NULL, 'a secret event carries fleet level data only, no account');
SELECT throws_ok(
  $$ INSERT INTO fleet_events (fleet_id, kind) VALUES ('00000000-0000-0000-0000-0000000000f1', 'secret.other') $$,
  '23514', NULL, 'other secret event kinds are still refused');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
