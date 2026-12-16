-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the effective revision of a release and its connections in the data database (ADR 0049, part 2, slice S1).
-- A revision document is stored once, immutable, under the hash of its own text and the account it names. A pointer
-- carries the revision of each slot together with the generation and epoch it was written for, so a reader uses it
-- only while revision_generation = generation and revision_epoch = control_epoch. An older writer that moves the
-- pointer without a revision therefore leaves no usable one behind. At the generation a pointer holds, the revision
-- columns may be filled once and nothing else may change. A stamp names only the position the pointer holds after the
-- write, with stored documents of its releases, agent and environment. The first usable revision of an agent and
-- environment is marked, once, by the database itself.

BEGIN;

SELECT plan(112);

-- Structure ------------------------------------------------------------------

SELECT has_table(t) FROM unnest(ARRAY['effective_revisions', 'effective_revision_marks']) AS t;

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname IN ('effective_revisions', 'effective_revision_marks')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on both tables'
);

SELECT table_privs_are('effective_revisions', 'robotelos_release_writer', ARRAY['INSERT', 'SELECT'], 'the writer adds and reads revisions only');
SELECT table_privs_are('effective_revisions', 'robotelos_app', ARRAY['SELECT'], 'admission reads revisions only');
SELECT table_privs_are('effective_revisions', 'robotelos_engine', ARRAY['SELECT'], 'the engine reads revisions only');
SELECT table_privs_are('effective_revision_marks', 'robotelos_release_writer', ARRAY['INSERT', 'SELECT'], 'the writer adds and reads marks only');
SELECT table_privs_are('effective_revision_marks', 'robotelos_app', ARRAY[]::text[], 'admission has no right on the marks');
SELECT table_privs_are('effective_revision_marks', 'robotelos_engine', ARRAY[]::text[], 'the engine has no right on the marks');
SELECT is(
  (SELECT qual FROM pg_policies WHERE tablename = 'effective_revisions' AND policyname = 'engine_read' AND schemaname = current_schema()),
  '(account_id = robotelos_account_id())', 'the engine reads the revisions of the account on its transaction only');

-- Revision documents ------------------------------------------------------------

SET LOCAL ROLE robotelos_release_writer;

INSERT INTO compiled_releases (account_id, release_id, digest, schema_version, artifact, agent_id) VALUES
  ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000a1',
   'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, '{"agent":"support","v":1}', '00000000-0000-0000-0000-0000000000c1'),
  ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000a2',
   'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', 1, '{"agent":"support","v":2}', '00000000-0000-0000-0000-0000000000c1'),
  ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000a3',
   'sha256:ff5da09861eb7f85a0a9d0b22734d9b74be0a5e13df41b96b42786478e7e724a', 1, '{"agent":"support","v":3}', '00000000-0000-0000-0000-0000000000c1'),
  ('00000000-0000-0000-0000-00000000bbb1', '00000000-0000-0000-0000-0000000000b1',
   'sha256:4cb5d437db92e4c00e9fd66268cfaee22f19f97accc2ac314436f62d2bcf1b72', 1, '{"agent":"other","v":1}', '00000000-0000-0000-0000-0000000000c2');

SELECT lives_ok(
  $$ INSERT INTO effective_revisions (account_id, revision, document) VALUES
     ('00000000-0000-0000-0000-00000000aaa1', 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
      '{"schema":1,"account":"00000000-0000-0000-0000-00000000aaa1","agent":"00000000-0000-0000-0000-0000000000c1","environment":"dev","releaseDigest":"sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c","connections":[]}') $$,
  'a revision is stored with the hash of its own document');
SELECT lives_ok(
  $$ INSERT INTO effective_revisions (account_id, revision, document) VALUES
     ('00000000-0000-0000-0000-00000000aaa1', 'sha256:30adabdf9f60c9355916c9534a408249d964396124b000f573cd432f65ef8d64',
      '{"schema":1,"account":"00000000-0000-0000-0000-00000000aaa1","agent":"00000000-0000-0000-0000-0000000000c1","environment":"dev","releaseDigest":"sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c","connections":[{"server":"s1","serverVersion":"v1","bindingVersion":"b1","transport":"http","authType":"none","url":"https://mcp.example/a","secretRef":""}]}'),
     ('00000000-0000-0000-0000-00000000aaa1', 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
      '{"schema":1,"account":"00000000-0000-0000-0000-00000000aaa1","agent":"00000000-0000-0000-0000-0000000000c1","environment":"dev","releaseDigest":"sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6","connections":[]}'),
     ('00000000-0000-0000-0000-00000000aaa1', 'sha256:b8e54aa0396f1fffe9fc300874959dc6ad06089e07fb5cd5e237eb5f59cc3353',
      '{"schema":1,"account":"00000000-0000-0000-0000-00000000aaa1","agent":"00000000-0000-0000-0000-0000000000c1","environment":"dev","releaseDigest":"sha256:ff5da09861eb7f85a0a9d0b22734d9b74be0a5e13df41b96b42786478e7e724a","connections":[]}'),
     ('00000000-0000-0000-0000-00000000aaa1', 'sha256:a11fcea79b6118fa75c7f6b993598c67b770f480dd7e4ac643d258ca9d556b14',
      '{"schema":1,"account":"00000000-0000-0000-0000-00000000aaa1","agent":"00000000-0000-0000-0000-0000000000c1","environment":"stg","releaseDigest":"sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c","connections":[]}'),
     ('00000000-0000-0000-0000-00000000aaa1', 'sha256:87d8e6e03832b1711e7de8c48b2138f5a416cdc7101214074c9aa2d071232c50',
      '{"schema":1,"account":"00000000-0000-0000-0000-00000000aaa1","agent":"00000000-0000-0000-0000-0000000000c9","environment":"dev","releaseDigest":"sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c","connections":[]}'),
     ('00000000-0000-0000-0000-00000000bbb1', 'sha256:e3c649732fe2687b2d1a7dcb8b05906be0a97b4f80a12492ffa0091b491ca193',
      '{"schema":1,"account":"00000000-0000-0000-0000-00000000bbb1","agent":"00000000-0000-0000-0000-0000000000c2","environment":"prod","releaseDigest":"sha256:4cb5d437db92e4c00e9fd66268cfaee22f19f97accc2ac314436f62d2bcf1b72","connections":[]}') $$,
  'revisions of two accounts are stored');
SELECT lives_ok(
  $$ INSERT INTO effective_revisions (account_id, revision, document) VALUES
     ('00000000-0000-0000-0000-00000000aaa1', 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
      '{"schema":1,"account":"00000000-0000-0000-0000-00000000aaa1","agent":"00000000-0000-0000-0000-0000000000c1","environment":"dev","releaseDigest":"sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c","connections":[]}')
     ON CONFLICT DO NOTHING $$,
  'storing the same revision again is harmless');
SELECT throws_ok(
  $$ INSERT INTO effective_revisions (account_id, revision, document) VALUES
     ('00000000-0000-0000-0000-00000000aaa1', 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
      '{"schema":1,"account":"00000000-0000-0000-0000-00000000aaa1","agent":"00000000-0000-0000-0000-0000000000c1","environment":"stg","releaseDigest":"sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6","connections":[]}') $$,
  '23514', NULL, 'a document that does not hash to its revision is refused');
SELECT throws_ok(
  $$ INSERT INTO effective_revisions (account_id, revision, document) VALUES
     ('00000000-0000-0000-0000-00000000aaa1', 'sha256:e3c649732fe2687b2d1a7dcb8b05906be0a97b4f80a12492ffa0091b491ca193',
      '{"schema":1,"account":"00000000-0000-0000-0000-00000000bbb1","agent":"00000000-0000-0000-0000-0000000000c2","environment":"prod","releaseDigest":"sha256:4cb5d437db92e4c00e9fd66268cfaee22f19f97accc2ac314436f62d2bcf1b72","connections":[]}') $$,
  '23514', NULL, 'a document that names another account is refused');
SELECT throws_ok(
  $$ INSERT INTO effective_revisions (account_id, revision, document) VALUES
     ('00000000-0000-0000-0000-00000000aaa1', 'sha256:2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881', 'x') $$,
  '23514', NULL, 'a document that is not JSON is refused');
SELECT throws_ok(
  $$ INSERT INTO effective_revisions (account_id, revision, document) VALUES
     ('00000000-0000-0000-0000-00000000aaa1', 'sha256:dd2caa6518e02642ad62565ca3fceb1b4849ad09e619fb40c0f7c0f781434ce6', '{"schema":1,"account":"not-a-uuid"}') $$,
  '23514', NULL, 'a document whose account is not an id is refused');
SELECT throws_ok($$ UPDATE effective_revisions SET document = '{}' $$, '42501', NULL, 'the writer cannot change a revision');
SELECT throws_ok($$ DELETE FROM effective_revisions $$, '42501', NULL, 'the writer cannot delete a revision');
SELECT is((SELECT count(*)::int FROM effective_revisions), 7, 'the writer reads the revisions of every account');

RESET ROLE;
SELECT throws_ok($$ UPDATE effective_revisions SET document = '{}' $$, '55000', NULL, 'a revision cannot be changed, not even by the owner');
SELECT throws_ok($$ DELETE FROM effective_revisions $$, '55000', NULL, 'a revision cannot be deleted, not even by the owner');
SELECT throws_ok($$ TRUNCATE effective_revisions CASCADE $$, '55000', NULL, 'a revision cannot be truncated, not even by the owner');

-- Readers are bound to their account ------------------------------------------------

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);
SELECT is((SELECT count(*)::int FROM effective_revisions), 6, 'admission of account A sees only its revisions');
SELECT throws_ok(
  $$ INSERT INTO effective_revisions (account_id, revision, document) VALUES
     ('00000000-0000-0000-0000-00000000aaa1', 'sha256:2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881', 'x') $$,
  '42501', NULL, 'admission cannot write a revision');
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000bbb1', true);
SELECT is((SELECT count(*)::int FROM effective_revisions), 1, 'admission of account B sees only its revision');
SELECT set_config('robotelos.account_id', '', true);
SELECT is((SELECT count(*)::int FROM effective_revisions), 0, 'without an account, admission sees no revision');
SELECT throws_ok($$ SELECT count(*) FROM effective_revision_marks $$, '42501', NULL, 'admission cannot read the marks');
RESET ROLE;

SET LOCAL ROLE robotelos_engine;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);
SELECT is((SELECT count(*)::int FROM effective_revisions), 6, 'the engine on account A sees only its revisions');
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000bbb1', true);
SELECT is((SELECT count(*)::int FROM effective_revisions), 1, 'the engine on account B sees only its revision');
SELECT set_config('robotelos.account_id', '', true);
SELECT is((SELECT count(*)::int FROM effective_revisions), 0, 'the engine without an account sees no revision');
SELECT throws_ok(
  $$ INSERT INTO effective_revisions (account_id, revision, document) VALUES
     ('00000000-0000-0000-0000-00000000aaa1', 'sha256:2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881', 'x') $$,
  '42501', NULL, 'the engine cannot write a revision');
SELECT throws_ok($$ SELECT count(*) FROM effective_revision_marks $$, '42501', NULL, 'the engine cannot read the marks');
RESET ROLE;

-- References hold -----------------------------------------------------------------------

SET LOCAL ROLE robotelos_release_writer;
-- Without a stamp, so the foreign key is what refuses them (a stamped write is refused earlier, see below).
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state, control_epoch,
                                   effective_revision)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'prod',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000e1',
             'sha256:0000000000000000000000000000000000000000000000000000000000000000') $$,
  '23503', NULL, 'a pointer cannot name a revision the database does not hold');
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state, control_epoch,
                                   effective_revision)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'prod',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000e1',
             'sha256:e3c649732fe2687b2d1a7dcb8b05906be0a97b4f80a12492ffa0091b491ca193') $$,
  '23503', NULL, 'a pointer cannot name the revision of another account');
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state, control_epoch,
                                   candidate_release_id, candidate_digest, candidate_percent, candidate_match,
                                   effective_revision, candidate_effective_revision)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'prod',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000e1',
             '00000000-0000-0000-0000-0000000000a2', 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', 10, '',
             'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
             'sha256:0000000000000000000000000000000000000000000000000000000000000000') $$,
  '23503', NULL, 'a pointer cannot name a candidate revision the database does not hold');
SELECT throws_ok(
  $$ INSERT INTO effective_revision_marks (account_id, agent_id, environment, first_revision)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c9', 'dev',
             'sha256:0000000000000000000000000000000000000000000000000000000000000000') $$,
  '23503', NULL, 'a mark names a stored revision');
RESET ROLE;

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);
SELECT throws_ok(
  $$ INSERT INTO conversation_releases (account_id, conversation_id, agent_id, environment, release_id, digest, generation, variant, effective_revision)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'conv-x', '00000000-0000-0000-0000-0000000000c1', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'stable',
             'sha256:0000000000000000000000000000000000000000000000000000000000000000') $$,
  '23503', NULL, 'a conversation pin cannot name a revision the database does not hold');
SELECT lives_ok(
  $$ INSERT INTO conversation_releases (account_id, conversation_id, agent_id, environment, release_id, digest, generation, variant, effective_revision)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'conv-1', '00000000-0000-0000-0000-0000000000c1', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'stable',
             'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc') $$,
  'a conversation pin carries a stored revision');
SELECT lives_ok(
  $$ INSERT INTO conversation_releases (account_id, conversation_id, agent_id, environment, release_id, digest, generation, variant)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', 'conv-2', '00000000-0000-0000-0000-0000000000c1', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'stable') $$,
  'a conversation pin without a revision is still written');
RESET ROLE;

-- Filling the revision of a pointer ------------------------------------------------------
-- The pointer of A/c1/dev starts as an older writer leaves it: stable a1, candidate a2, epoch e1, no revision.

SET LOCAL ROLE robotelos_release_writer;
INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state, control_epoch,
                              candidate_release_id, candidate_digest, candidate_percent, candidate_match)
VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'dev',
        '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
        '00000000-0000-0000-0000-0000000000e1',
        '00000000-0000-0000-0000-0000000000a2', 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', 10, '');

-- Each refused variant sets the full, valid fill plus one forbidden change.
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            candidate_effective_revision = 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
            revision_generation = 2, revision_epoch = control_epoch
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a fill names the generation the pointer holds');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            candidate_effective_revision = 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
            revision_generation = generation, revision_epoch = '00000000-0000-0000-0000-0000000000e2'
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a fill names the epoch the pointer holds');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            candidate_effective_revision = 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
            revision_generation = generation, revision_epoch = control_epoch, control_epoch = NULL
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a fill cannot clear the epoch');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            candidate_effective_revision = 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
            revision_generation = generation, revision_epoch = control_epoch,
            release_id = '00000000-0000-0000-0000-0000000000a3', digest = 'sha256:ff5da09861eb7f85a0a9d0b22734d9b74be0a5e13df41b96b42786478e7e724a'
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a fill cannot change the release');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            candidate_effective_revision = 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
            revision_generation = generation, revision_epoch = control_epoch,
            digest = 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6'
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a fill cannot change the digest');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            candidate_effective_revision = 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
            revision_generation = generation, revision_epoch = control_epoch, candidate_percent = 20
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a fill cannot change the candidate share');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            candidate_effective_revision = 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
            revision_generation = generation, revision_epoch = control_epoch, candidate_match = 'tier=gold'
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a fill cannot change the candidate selector');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            revision_generation = generation, revision_epoch = control_epoch,
            candidate_release_id = NULL, candidate_digest = NULL, candidate_percent = NULL, candidate_match = NULL
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a fill cannot drop the candidate');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            candidate_effective_revision = 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
            revision_generation = generation, revision_epoch = control_epoch, allowed_subject = 'someone'
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a fill cannot change the allowed subject');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            candidate_effective_revision = 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
            revision_generation = generation, revision_epoch = control_epoch,
            state = 'REVOKED', candidate_release_id = NULL, candidate_digest = NULL, candidate_percent = NULL, candidate_match = NULL
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a revoke cannot carry a revision');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            revision_generation = generation, revision_epoch = control_epoch
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a fill of a pointer with a candidate carries the revision of both slots');
SELECT throws_ok(
  $$ UPDATE serving_releases SET candidate_effective_revision = 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
            revision_generation = generation, revision_epoch = control_epoch
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a fill carries the revision of the stable slot');
SELECT is((SELECT count(*)::int FROM effective_revision_marks), 0, 'no refused fill left a mark');

SELECT lives_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            candidate_effective_revision = 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
            revision_generation = generation, revision_epoch = control_epoch
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  'the revisions of a pointer are filled at the generation and epoch it holds');
SELECT is(
  (SELECT first_revision FROM effective_revision_marks
    WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c1' AND environment = 'dev'),
  'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc', 'the first usable revision is marked by the database');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:30adabdf9f60c9355916c9534a408249d964396124b000f573cd432f65ef8d64'
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a usable revision is not replaced at the same generation');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = effective_revision, revision_generation = generation
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a fill happens once');
SELECT throws_ok(
  $$ UPDATE serving_releases SET state = 'REVOKED', effective_revision = NULL,
            candidate_release_id = NULL, candidate_digest = NULL, candidate_percent = NULL, candidate_match = NULL
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a revoke leaves the revisions as they are');
SELECT lives_ok(
  $$ UPDATE serving_releases SET state = 'REVOKED',
            candidate_release_id = NULL, candidate_digest = NULL, candidate_percent = NULL, candidate_match = NULL
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' AND state = 'ACTIVE' $$,
  'an unload revokes a pointer that carries revisions');
SELECT is(
  (SELECT effective_revision FROM serving_releases WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1'),
  'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc', 'the revoke kept the revision');

-- An older writer moves the pointer without a revision: the revision it leaves is stale --------------

SELECT lives_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
                                   candidate_release_id, candidate_digest, candidate_percent, candidate_match, control_epoch, allowed_subject)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'dev',
             '00000000-0000-0000-0000-0000000000a3', 'sha256:ff5da09861eb7f85a0a9d0b22734d9b74be0a5e13df41b96b42786478e7e724a', 2, 'ACTIVE',
             NULL, NULL, NULL, NULL, '00000000-0000-0000-0000-0000000000e1', '')
     ON CONFLICT (account_id, agent_id, environment) DO UPDATE
        SET release_id = EXCLUDED.release_id, digest = EXCLUDED.digest, generation = EXCLUDED.generation, state = 'ACTIVE',
            allowed_subject = EXCLUDED.allowed_subject,
            candidate_release_id = EXCLUDED.candidate_release_id, candidate_digest = EXCLUDED.candidate_digest,
            candidate_percent = EXCLUDED.candidate_percent, candidate_match = EXCLUDED.candidate_match,
            control_epoch = COALESCE(EXCLUDED.control_epoch, serving_releases.control_epoch)
      WHERE serving_releases.generation < EXCLUDED.generation
         OR (EXCLUDED.control_epoch IS NOT NULL AND EXCLUDED.control_epoch IS DISTINCT FROM serving_releases.control_epoch) $$,
  'an older writer reactivates the pointer at a higher generation without a revision');
SELECT is(
  (SELECT count(*)::int FROM serving_releases
    WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' AND state = 'ACTIVE'
      AND effective_revision IS NOT NULL AND revision_generation = generation AND revision_epoch = control_epoch),
  0, 'the revision of the unloaded generation is stale: a reader finds no usable revision');
SELECT lives_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:b8e54aa0396f1fffe9fc300874959dc6ad06089e07fb5cd5e237eb5f59cc3353',
            candidate_effective_revision = NULL, revision_generation = generation, revision_epoch = control_epoch
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  'a stale revision is filled again at the new generation');
SELECT lives_ok(
  $$ UPDATE serving_releases SET control_epoch = '00000000-0000-0000-0000-0000000000e2', generation = 1
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  'a new epoch moves the pointer to a lower generation as before');
SELECT is(
  (SELECT count(*)::int FROM serving_releases
    WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1'
      AND effective_revision IS NOT NULL AND revision_generation = generation AND revision_epoch = control_epoch),
  0, 'a revision of the old epoch is not usable in the new one');
SELECT lives_ok(
  $$ UPDATE serving_releases SET revision_generation = generation, revision_epoch = control_epoch
      WHERE environment = 'dev' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  'a revision of the old epoch is filled again in the new one');
SELECT is(
  (SELECT array_agg(first_revision) FROM effective_revision_marks
    WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c1' AND environment = 'dev'),
  ARRAY['sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc'],
  'the mark is set once and survives the unload, the overwrite and the new epoch');

-- A pointer without an epoch, and a revoked one, are never filled ------------------------------------

INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state)
VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'stg',
        '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            revision_generation = generation, revision_epoch = control_epoch
      WHERE environment = 'stg' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a pointer without an epoch is not filled');
INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state, control_epoch)
VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'prod',
        '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'REVOKED',
        '00000000-0000-0000-0000-0000000000e1');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            revision_generation = generation, revision_epoch = control_epoch
      WHERE environment = 'prod' AND account_id = '00000000-0000-0000-0000-00000000aaa1' $$,
  '55000', NULL, 'a revoked pointer is not filled');
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
                                   effective_revision, revision_generation, revision_epoch)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c3', 'stg',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc', 1, NULL) $$,
  '23514', NULL, 'a pointer without an epoch holds no stamp, not even a half one');
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
                                   effective_revision, revision_generation, revision_epoch)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c3', 'stg',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc', 1, '00000000-0000-0000-0000-0000000000e1') $$,
  '23514', NULL, 'a pointer without an epoch holds no stamp of an epoch');
SELECT is(
  (SELECT count(*)::int FROM effective_revision_marks WHERE environment IN ('stg', 'prod')), 0,
  'a revision without an epoch, or not filled, is never marked');

-- A new writer sets the revision with the pointer -------------------------------------------------

SELECT lives_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state, control_epoch,
                                   effective_revision, revision_generation, revision_epoch)
     VALUES ('00000000-0000-0000-0000-00000000bbb1', '00000000-0000-0000-0000-0000000000c2', 'prod',
             '00000000-0000-0000-0000-0000000000b1', 'sha256:4cb5d437db92e4c00e9fd66268cfaee22f19f97accc2ac314436f62d2bcf1b72', 1, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000e1',
             'sha256:e3c649732fe2687b2d1a7dcb8b05906be0a97b4f80a12492ffa0091b491ca193', 1, '00000000-0000-0000-0000-0000000000e1') $$,
  'a pointer is written with its revision');
SELECT is(
  (SELECT first_revision FROM effective_revision_marks WHERE account_id = '00000000-0000-0000-0000-00000000bbb1'),
  'sha256:e3c649732fe2687b2d1a7dcb8b05906be0a97b4f80a12492ffa0091b491ca193', 'a pointer written with a usable revision is marked');

-- A stamp names the position the pointer holds after the write ------------------------------------------
-- A stamp ahead (a generation or an epoch the pointer does not hold yet) would become usable as soon as a writer that
-- does not touch the revision columns moves the pointer there, with another release. The pointer A/c9/dev shows it.

SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state, control_epoch,
                                   effective_revision, revision_generation, revision_epoch)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c9', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 5, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000e1',
             'sha256:87d8e6e03832b1711e7de8c48b2138f5a416cdc7101214074c9aa2d071232c50', 6, '00000000-0000-0000-0000-0000000000e1') $$,
  '23514', NULL, 'a writer cannot stamp a generation ahead of the one it writes');
SELECT lives_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
                                   candidate_release_id, candidate_digest, candidate_percent, candidate_match, control_epoch, allowed_subject)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c9', 'dev',
             '00000000-0000-0000-0000-0000000000a3', 'sha256:ff5da09861eb7f85a0a9d0b22734d9b74be0a5e13df41b96b42786478e7e724a', 6, 'ACTIVE',
             NULL, NULL, NULL, NULL, '00000000-0000-0000-0000-0000000000e1', '')
     ON CONFLICT (account_id, agent_id, environment) DO UPDATE
        SET release_id = EXCLUDED.release_id, digest = EXCLUDED.digest, generation = EXCLUDED.generation, state = 'ACTIVE',
            allowed_subject = EXCLUDED.allowed_subject,
            candidate_release_id = EXCLUDED.candidate_release_id, candidate_digest = EXCLUDED.candidate_digest,
            candidate_percent = EXCLUDED.candidate_percent, candidate_match = EXCLUDED.candidate_match,
            control_epoch = COALESCE(EXCLUDED.control_epoch, serving_releases.control_epoch)
      WHERE serving_releases.generation < EXCLUDED.generation
         OR (EXCLUDED.control_epoch IS NOT NULL AND EXCLUDED.control_epoch IS DISTINCT FROM serving_releases.control_epoch) $$,
  'an older writer moves the pointer to the next generation with another release');
SELECT is(
  (SELECT count(*)::int FROM serving_releases
    WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev'
      AND effective_revision IS NOT NULL AND revision_generation = generation AND revision_epoch = control_epoch),
  0, 'the revision of the earlier release is not usable at the generation it would have been stamped ahead for');
SELECT throws_ok(
  $$ UPDATE serving_releases SET generation = 7,
            release_id = '00000000-0000-0000-0000-0000000000a1', digest = 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c',
            effective_revision = 'sha256:87d8e6e03832b1711e7de8c48b2138f5a416cdc7101214074c9aa2d071232c50',
            revision_generation = 8, revision_epoch = control_epoch
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  '23514', NULL, 'a move to a higher generation cannot stamp a generation ahead of it');
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state, control_epoch)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c9', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 7, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000e1')
     ON CONFLICT (account_id, agent_id, environment) DO UPDATE
        SET release_id = EXCLUDED.release_id, digest = EXCLUDED.digest, generation = EXCLUDED.generation,
            effective_revision = 'sha256:87d8e6e03832b1711e7de8c48b2138f5a416cdc7101214074c9aa2d071232c50',
            revision_generation = EXCLUDED.generation + 1, revision_epoch = EXCLUDED.control_epoch
      WHERE serving_releases.generation < EXCLUDED.generation $$,
  '23514', NULL, 'an upsert cannot stamp a generation ahead of the one it writes');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:87d8e6e03832b1711e7de8c48b2138f5a416cdc7101214074c9aa2d071232c50',
            revision_generation = generation + 1, revision_epoch = control_epoch
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  '55000', NULL, 'a fill cannot stamp a generation ahead of the one the pointer holds');
SELECT throws_ok(
  $$ UPDATE serving_releases SET generation = 7,
            effective_revision = 'sha256:87d8e6e03832b1711e7de8c48b2138f5a416cdc7101214074c9aa2d071232c50',
            revision_generation = 7, revision_epoch = control_epoch
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  '23514', NULL, 'a stamped revision names the release the pointer holds');
SELECT throws_ok(
  $$ UPDATE serving_releases SET generation = 7,
            release_id = '00000000-0000-0000-0000-0000000000a1', digest = 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c',
            effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            revision_generation = 7, revision_epoch = control_epoch
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  '23514', NULL, 'a stamped revision names the agent of the pointer');
SELECT lives_ok(
  $$ UPDATE serving_releases SET generation = 7,
            release_id = '00000000-0000-0000-0000-0000000000a1', digest = 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c',
            effective_revision = 'sha256:87d8e6e03832b1711e7de8c48b2138f5a416cdc7101214074c9aa2d071232c50',
            revision_generation = 7, revision_epoch = control_epoch
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  'a move to a higher generation stamps the generation it writes');
SELECT lives_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
                                   candidate_release_id, candidate_digest, candidate_percent, candidate_match, control_epoch, allowed_subject)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c9', 'dev',
             '00000000-0000-0000-0000-0000000000a3', 'sha256:ff5da09861eb7f85a0a9d0b22734d9b74be0a5e13df41b96b42786478e7e724a', 8, 'ACTIVE',
             NULL, NULL, NULL, NULL, '00000000-0000-0000-0000-0000000000e1', '')
     ON CONFLICT (account_id, agent_id, environment) DO UPDATE
        SET release_id = EXCLUDED.release_id, digest = EXCLUDED.digest, generation = EXCLUDED.generation, state = 'ACTIVE',
            allowed_subject = EXCLUDED.allowed_subject,
            candidate_release_id = EXCLUDED.candidate_release_id, candidate_digest = EXCLUDED.candidate_digest,
            candidate_percent = EXCLUDED.candidate_percent, candidate_match = EXCLUDED.candidate_match,
            control_epoch = COALESCE(EXCLUDED.control_epoch, serving_releases.control_epoch)
      WHERE serving_releases.generation < EXCLUDED.generation
         OR (EXCLUDED.control_epoch IS NOT NULL AND EXCLUDED.control_epoch IS DISTINCT FROM serving_releases.control_epoch) $$,
  'an older writer still moves a stamped pointer and leaves the stamp behind');
SELECT is(
  (SELECT count(*)::int FROM serving_releases
    WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev'
      AND effective_revision IS NOT NULL AND revision_generation = generation AND revision_epoch = control_epoch),
  0, 'a stamp left behind is not usable');
SELECT lives_ok(
  $$ UPDATE serving_releases SET generation = 9,
            release_id = '00000000-0000-0000-0000-0000000000a1', digest = 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c',
            revision_generation = 9, revision_epoch = control_epoch
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  'a revision is stamped again at a higher generation');
SELECT throws_ok(
  $$ UPDATE serving_releases SET control_epoch = '00000000-0000-0000-0000-0000000000e2', generation = 1,
            revision_epoch = '00000000-0000-0000-0000-0000000000e2'
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  '23514', NULL, 'a new epoch cannot keep the generation of the old stamp with the new epoch');
SELECT throws_ok(
  $$ UPDATE serving_releases SET control_epoch = '00000000-0000-0000-0000-0000000000e2', generation = 1,
            revision_generation = 2, revision_epoch = '00000000-0000-0000-0000-0000000000e2'
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  '23514', NULL, 'a new epoch cannot stamp a generation ahead of the one it writes');
SELECT throws_ok(
  $$ UPDATE serving_releases SET generation = 10, effective_revision = NULL
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  '23514', NULL, 'a pointer without a revision keeps no stamp');
SELECT throws_ok(
  $$ UPDATE serving_releases SET generation = 10, effective_revision = NULL, revision_generation = 10
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  '23514', NULL, 'a stamp needs a revision');
SELECT throws_ok(
  $$ UPDATE serving_releases SET generation = 10, revision_epoch = NULL
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  '23514', NULL, 'the two stamps are set and cleared together');
SELECT lives_ok(
  $$ UPDATE serving_releases SET control_epoch = '00000000-0000-0000-0000-0000000000e2'
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  'a new epoch keeps the generation');
SELECT lives_ok(
  $$ UPDATE serving_releases SET control_epoch = '00000000-0000-0000-0000-0000000000e1'
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  'the pointer returns to the old epoch at the same generation');
SELECT is(
  (SELECT count(*)::int FROM serving_releases
    WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev'
      AND effective_revision IS NOT NULL AND revision_generation = generation AND revision_epoch = control_epoch),
  0, 'a round trip of the epoch does not revive the old stamp');
SELECT lives_ok(
  $$ UPDATE serving_releases SET revision_generation = generation, revision_epoch = control_epoch
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  'after the round trip the revision is filled again');
SELECT lives_ok(
  $$ UPDATE serving_releases SET generation = 10, effective_revision = NULL, candidate_effective_revision = NULL,
            revision_generation = NULL, revision_epoch = NULL
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c9' AND environment = 'dev' $$,
  'a move to a higher generation may clear the revision with its stamp');

-- The candidate slot, on A/c1/dev at a higher generation (it holds a3 without a candidate, stamped, in epoch e2).

SELECT throws_ok(
  $$ UPDATE serving_releases SET generation = 2,
            release_id = '00000000-0000-0000-0000-0000000000a1', digest = 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c',
            candidate_release_id = '00000000-0000-0000-0000-0000000000a2', candidate_digest = 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6',
            candidate_percent = 10, candidate_match = '',
            effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc', candidate_effective_revision = NULL,
            revision_generation = 2, revision_epoch = control_epoch
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c1' AND environment = 'dev' $$,
  '23514', NULL, 'a stamped pointer with a candidate carries the candidate revision');
SELECT throws_ok(
  $$ UPDATE serving_releases SET generation = 2,
            release_id = '00000000-0000-0000-0000-0000000000a1', digest = 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c',
            effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            candidate_effective_revision = 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
            revision_generation = 2, revision_epoch = control_epoch
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c1' AND environment = 'dev' $$,
  '23514', NULL, 'a stamped pointer without a candidate carries no candidate revision');
SELECT throws_ok(
  $$ UPDATE serving_releases SET generation = 2,
            release_id = '00000000-0000-0000-0000-0000000000a1', digest = 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c',
            candidate_release_id = '00000000-0000-0000-0000-0000000000a2', candidate_digest = 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6',
            candidate_percent = 10, candidate_match = '',
            effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            candidate_effective_revision = 'sha256:b8e54aa0396f1fffe9fc300874959dc6ad06089e07fb5cd5e237eb5f59cc3353',
            revision_generation = 2, revision_epoch = control_epoch
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c1' AND environment = 'dev' $$,
  '23514', NULL, 'a stamped candidate revision names the candidate release');
SELECT throws_ok(
  $$ UPDATE serving_releases SET generation = 2,
            release_id = '00000000-0000-0000-0000-0000000000a1', digest = 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c',
            effective_revision = 'sha256:0000000000000000000000000000000000000000000000000000000000000000',
            revision_generation = 2, revision_epoch = control_epoch
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c1' AND environment = 'dev' $$,
  '23514', NULL, 'a stamp needs the stored revision document');
SELECT lives_ok(
  $$ UPDATE serving_releases SET generation = 2,
            release_id = '00000000-0000-0000-0000-0000000000a1', digest = 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c',
            candidate_release_id = '00000000-0000-0000-0000-0000000000a2', candidate_digest = 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6',
            candidate_percent = 10, candidate_match = '',
            effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            candidate_effective_revision = 'sha256:a8a7c286facd3d38d4f4f77e665daae28812e5ff5ef69433166b3c67d1ddf68f',
            revision_generation = 2, revision_epoch = control_epoch
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c1' AND environment = 'dev' $$,
  'a move to a higher generation stamps both slots');
SELECT throws_ok(
  $$ UPDATE serving_releases SET generation = 3, effective_revision = NULL, revision_generation = NULL, revision_epoch = NULL
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c1' AND environment = 'dev' $$,
  '23514', NULL, 'a pointer without a revision keeps no candidate revision');

-- The environment, on A/c1/stg once it has an epoch.

SELECT lives_ok(
  $$ UPDATE serving_releases SET control_epoch = '00000000-0000-0000-0000-0000000000e1'
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c1' AND environment = 'stg' $$,
  'a pointer without an epoch gets one');
SELECT throws_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:883d90d198297a8b52938cbdd93e8495aa05d0009ddf3b2f0192bd9b45ac47cc',
            revision_generation = generation, revision_epoch = control_epoch
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c1' AND environment = 'stg' $$,
  '23514', NULL, 'a stamped revision names the environment of the pointer');
SELECT lives_ok(
  $$ UPDATE serving_releases SET effective_revision = 'sha256:a11fcea79b6118fa75c7f6b993598c67b770f480dd7e4ac643d258ca9d556b14',
            revision_generation = generation, revision_epoch = control_epoch
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND agent_id = '00000000-0000-0000-0000-0000000000c1' AND environment = 'stg' $$,
  'the revision of its own environment is stamped');

-- The marks: insert only -------------------------------------------------------------------------------

SELECT lives_ok(
  $$ INSERT INTO effective_revision_marks (account_id, agent_id, environment, first_revision)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c9', 'prod',
             'sha256:30adabdf9f60c9355916c9534a408249d964396124b000f573cd432f65ef8d64') $$,
  'the writer can add a mark');
SELECT is((SELECT count(*)::int FROM effective_revision_marks), 5, 'the writer reads the marks of every account');
SELECT throws_ok($$ UPDATE effective_revision_marks SET first_revision = first_revision $$, '42501', NULL, 'the writer cannot change a mark');
SELECT throws_ok($$ DELETE FROM effective_revision_marks $$, '42501', NULL, 'the writer cannot delete a mark');
RESET ROLE;
SELECT throws_ok($$ UPDATE effective_revision_marks SET first_revision = first_revision $$, '55000', NULL, 'a mark cannot be changed, not even by the owner');
SELECT throws_ok($$ DELETE FROM effective_revision_marks $$, '55000', NULL, 'a mark cannot be deleted, not even by the owner');
SELECT throws_ok($$ TRUNCATE effective_revision_marks $$, '55000', NULL, 'the marks cannot be truncated, not even by the owner');

SELECT * FROM finish();
ROLLBACK;
