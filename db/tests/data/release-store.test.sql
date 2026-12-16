-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the data plane's release store (db/data/migrations, ADR 0013): compiled releases and
-- the active release pointers. This chain is its own database: it must hold no control plane
-- table, the writer role may only add releases and move pointers forward, and a release is
-- immutable and carries the digest of its own text.

BEGIN;

SELECT plan(53);

-- Structure ------------------------------------------------------------------

SELECT has_table(t) FROM unnest(ARRAY['compiled_releases', 'serving_releases']) AS t;

SELECT hasnt_table(t, 'the data database holds no control plane table ' || t)
  FROM unnest(ARRAY['agents', 'agent_releases', 'agent_rollouts', 'agent_rollout_revisions', 'accounts', 'outbox_events']) AS t;

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname IN ('compiled_releases', 'serving_releases')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on both tables'
);

SELECT table_privs_are('compiled_releases', 'robotelos_release_writer', ARRAY['INSERT', 'SELECT'], 'the writer adds and reads releases only');
SELECT table_privs_are('serving_releases', 'robotelos_release_writer', ARRAY['INSERT', 'SELECT', 'UPDATE'], 'the writer moves pointers and never deletes them');
SELECT table_privs_are('compiled_releases', 'robotelos_app', ARRAY['SELECT'], 'admission reads releases only');
SELECT table_privs_are('serving_releases', 'robotelos_app', ARRAY['SELECT'], 'admission reads pointers only');
SELECT table_privs_are('compiled_releases', 'robotelos_engine', ARRAY['SELECT'], 'the engine reads releases only');
SELECT table_privs_are('serving_releases', 'robotelos_engine', ARRAY['SELECT'], 'the engine reads pointers only');

-- The effective revision (ADR 0049): nullable columns, so an older writer keeps working, each pinned to a stored revision.
SELECT col_is_null('serving_releases', c, 'serving_releases.' || c || ' is optional')
  FROM unnest(ARRAY['effective_revision', 'candidate_effective_revision', 'revision_generation', 'revision_epoch']) AS c;
SELECT col_is_null('conversation_releases', 'effective_revision', 'conversation_releases.effective_revision is optional');
SELECT fk_ok('serving_releases', ARRAY['account_id', 'effective_revision'], 'effective_revisions', ARRAY['account_id', 'revision']);
SELECT fk_ok('serving_releases', ARRAY['account_id', 'candidate_effective_revision'], 'effective_revisions', ARRAY['account_id', 'revision']);
SELECT fk_ok('conversation_releases', ARRAY['account_id', 'effective_revision'], 'effective_revisions', ARRAY['account_id', 'revision']);

-- The writer: releases ---------------------------------------------------------

SET LOCAL ROLE robotelos_release_writer;

SELECT lives_ok(
  $$ INSERT INTO compiled_releases (account_id, release_id, digest, schema_version, artifact, agent_id)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000a1',
             'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1,
             '{"agent":"support","v":1}', '00000000-0000-0000-0000-0000000000c1') $$,
  'a release is stored with the digest of its own text'
);
SELECT throws_ok(
  $$ INSERT INTO compiled_releases (account_id, release_id, digest, schema_version, artifact, agent_id)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000a9',
             'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', 1,
             '{"agent":"support","v":1}', '00000000-0000-0000-0000-0000000000c1') $$,
  '23514', NULL, 'a release whose text does not hash to its digest is refused'
);
SELECT throws_ok(
  $$ INSERT INTO compiled_releases (account_id, release_id, digest, schema_version, artifact, agent_id)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000a8',
             'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 0,
             '{"agent":"support","v":1}', '00000000-0000-0000-0000-0000000000c1') $$,
  '23514', NULL, 'a release needs a schema version'
);
SELECT lives_ok(
  $$ INSERT INTO compiled_releases (account_id, release_id, digest, schema_version, artifact, agent_id)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000a1',
             'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1,
             '{"agent":"support","v":1}', '00000000-0000-0000-0000-0000000000c1')
     ON CONFLICT DO NOTHING $$,
  'storing the same release again is harmless'
);
SELECT lives_ok(
  $$ INSERT INTO compiled_releases (account_id, release_id, digest, schema_version, artifact, agent_id) VALUES
     ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000a2',
      'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', 1,
      '{"agent":"support","v":2}', '00000000-0000-0000-0000-0000000000c1'),
     ('00000000-0000-0000-0000-00000000bbb1', '00000000-0000-0000-0000-0000000000b1',
      'sha256:4cb5d437db92e4c00e9fd66268cfaee22f19f97accc2ac314436f62d2bcf1b72', 1,
      '{"agent":"other","v":1}', '00000000-0000-0000-0000-0000000000c2') $$,
  'releases of two accounts are stored'
);
SELECT throws_ok($$ UPDATE compiled_releases SET artifact = '{}' $$, '42501', NULL, 'the writer cannot change a release');
SELECT throws_ok($$ DELETE FROM compiled_releases $$, '42501', NULL, 'the writer cannot delete a release');

-- The writer: pointers ---------------------------------------------------------

SELECT lives_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'dev',
             '00000000-0000-0000-0000-0000000000a1',
             'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE') $$,
  'a pointer is set to a release that exists'
);
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'stg',
             '00000000-0000-0000-0000-0000000000ff',
             'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE') $$,
  '23503', NULL, 'a pointer cannot name a release the database does not hold'
);
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'stg',
             '00000000-0000-0000-0000-0000000000a1',
             'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', 1, 'ACTIVE') $$,
  '23503', NULL, 'a pointer is pinned by value: the digest must be the release''s own'
);
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'qa',
             '00000000-0000-0000-0000-0000000000a1',
             'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE') $$,
  '23514', NULL, 'the environment is one of dev, stg, prod'
);
SELECT lives_ok(
  $$ UPDATE serving_releases SET release_id = '00000000-0000-0000-0000-0000000000a2',
            digest = 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', generation = 2
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment = 'dev' $$,
  'a pointer moves forward to a higher generation'
);
SELECT throws_ok(
  $$ UPDATE serving_releases SET release_id = '00000000-0000-0000-0000-0000000000a1',
            digest = 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', generation = 1
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment = 'dev' $$,
  '55000', NULL, 'a reordered older message never moves a pointer back'
);
SELECT throws_ok(
  $$ UPDATE serving_releases SET release_id = '00000000-0000-0000-0000-0000000000a1',
            digest = 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c'
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment = 'dev' $$,
  '55000', NULL, 'another release at the same generation is refused'
);
SELECT lives_ok(
  $$ UPDATE serving_releases SET state = 'REVOKED'
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment = 'dev' $$,
  'a revocation keeps the generation it revokes'
);
SELECT throws_ok(
  $$ UPDATE serving_releases SET state = 'ACTIVE'
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment = 'dev' $$,
  '55000', NULL, 'a revoked pointer is not reactivated at the same generation'
);
SELECT lives_ok(
  $$ UPDATE serving_releases SET state = 'ACTIVE', generation = 3
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment = 'dev' $$,
  'a new deployment at a higher generation reactivates it'
);
SELECT throws_ok($$ DELETE FROM serving_releases $$, '42501', NULL, 'the writer cannot delete a pointer');
SELECT lives_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state)
     VALUES ('00000000-0000-0000-0000-00000000bbb1', '00000000-0000-0000-0000-0000000000c2', 'prod',
             '00000000-0000-0000-0000-0000000000b1',
             'sha256:4cb5d437db92e4c00e9fd66268cfaee22f19f97accc2ac314436f62d2bcf1b72', 1, 'ACTIVE') $$,
  'the writer sets the pointer of another account'
);
SELECT is((SELECT count(*)::int FROM serving_releases), 2, 'the writer works across accounts');
SELECT is((SELECT count(*)::int FROM compiled_releases), 3, 'and reads every account''s releases');

-- A release is immutable even for the owner ----------------------------------------

RESET ROLE;
SELECT throws_ok($$ UPDATE compiled_releases SET artifact = '{}' $$, '55000', NULL, 'a stored release cannot be changed, not even by the owner');
SELECT throws_ok($$ DELETE FROM compiled_releases $$, '55000', NULL, 'a stored release cannot be deleted, not even by the owner');

-- Readers are bound to their account -----------------------------------------------------

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);
SELECT is((SELECT count(*)::int FROM compiled_releases), 2, 'admission of account A sees only its releases');
SELECT is((SELECT count(*)::int FROM serving_releases), 1, 'and only its pointers');
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000bbb1', true);
SELECT is((SELECT count(*)::int FROM compiled_releases), 1, 'admission of account B sees only its release');
SELECT set_config('robotelos.account_id', '', true);
SELECT is((SELECT count(*)::int FROM compiled_releases), 0, 'without an account, admission sees nothing');
SELECT throws_ok(
  $$ INSERT INTO compiled_releases (account_id, release_id, digest, schema_version, artifact, agent_id)
     VALUES ('00000000-0000-0000-0000-00000000bbb1', '00000000-0000-0000-0000-0000000000b9',
             'sha256:4cb5d437db92e4c00e9fd66268cfaee22f19f97accc2ac314436f62d2bcf1b72', 1,
             '{"agent":"other","v":1}', '00000000-0000-0000-0000-0000000000c2') $$,
  '42501', NULL, 'admission cannot write a release'
);
RESET ROLE;

SET LOCAL ROLE robotelos_engine;
SELECT is((SELECT count(*)::int FROM compiled_releases), 3, 'the engine reads releases of every account');
SELECT throws_ok($$ UPDATE serving_releases SET state = 'REVOKED' $$, '42501', NULL, 'the engine cannot move a pointer');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
