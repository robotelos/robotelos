-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the candidate of an active release (canary and blue/green, slice 1). A pointer names a
-- stable release and, optionally, a candidate that serves a share of conversations that match a
-- selector. The pair changes together or not at all, the candidate is a release this database
-- holds, and the pointer still only moves forward.

BEGIN;

SELECT plan(27);

SELECT has_column('serving_releases', c) FROM unnest(ARRAY['candidate_release_id', 'candidate_digest', 'candidate_percent', 'candidate_match']) AS c;

SET LOCAL ROLE robotelos_release_writer;

SELECT lives_ok(
  $$ INSERT INTO compiled_releases (account_id, release_id, digest, schema_version, artifact, agent_id) VALUES
     ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000a1',
      'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, '{"agent":"support","v":1}', '00000000-0000-0000-0000-0000000000c1'),
     ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000a2',
      'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', 1, '{"agent":"support","v":2}', '00000000-0000-0000-0000-0000000000c1') $$,
  'two releases of one agent are stored');

-- A pointer with a candidate ----------------------------------------------------------------

SELECT lives_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
                                  candidate_release_id, candidate_digest, candidate_percent, candidate_match)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000a2', 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', 10, 'channel=preview') $$,
  'a pointer names a stable release and a candidate with a share and a match');
SELECT lives_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
                                  candidate_release_id, candidate_digest, candidate_percent, candidate_match)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c1', 'stg',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000a2', 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', 0, '') $$,
  'a candidate at zero percent with no match is allowed: it is staged and serves nobody');

-- The candidate columns come together ---------------------------------------------------------

SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state, candidate_release_id)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c2', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000a2') $$,
  '23514', NULL, 'a candidate without its digest, share and match is refused');
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state, candidate_percent)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c2', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE', 50) $$,
  '23514', NULL, 'a share without a candidate is refused');
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
                                  candidate_release_id, candidate_digest, candidate_percent, candidate_match)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c2', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000a2', 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', 10, NULL) $$,
  '23514', NULL, 'a candidate without a match (not even an empty one) is refused');

-- What a candidate may be ---------------------------------------------------------------------

SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
                                  candidate_release_id, candidate_digest, candidate_percent, candidate_match)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c2', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 10, '') $$,
  '23514', NULL, 'the candidate differs from the stable release');
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
                                  candidate_release_id, candidate_digest, candidate_percent, candidate_match)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c2', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000a2', 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', 101, '') $$,
  '23514', NULL, 'a share above 100 percent is refused');
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
                                  candidate_release_id, candidate_digest, candidate_percent, candidate_match)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c2', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000a2', 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', -1, '') $$,
  '23514', NULL, 'a negative share is refused');
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
                                  candidate_release_id, candidate_digest, candidate_percent, candidate_match)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c2', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000a2', 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', 10, repeat('a', 2049)) $$,
  '23514', NULL, 'a match longer than 2048 characters is refused');
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
                                  candidate_release_id, candidate_digest, candidate_percent, candidate_match)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c2', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000ee', 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6', 10, '') $$,
  '23503', NULL, 'a candidate must be a release this database holds');
SELECT throws_ok(
  $$ INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
                                  candidate_release_id, candidate_digest, candidate_percent, candidate_match)
     VALUES ('00000000-0000-0000-0000-00000000aaa1', '00000000-0000-0000-0000-0000000000c2', 'dev',
             '00000000-0000-0000-0000-0000000000a1', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 1, 'ACTIVE',
             '00000000-0000-0000-0000-0000000000a2', 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c', 10, '') $$,
  '23503', NULL, 'a candidate is pinned by value: its digest must be the release''s own');

-- The pair moves forward together ---------------------------------------------------------------

SELECT throws_ok(
  $$ UPDATE serving_releases SET candidate_percent = 50
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment = 'dev' $$,
  '55000', NULL, 'the share of a candidate does not change at the generation it was set');
SELECT lives_ok(
  $$ UPDATE serving_releases SET candidate_percent = 50, generation = 2
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment = 'dev' $$,
  'the share rises with a higher generation');
SELECT throws_ok(
  $$ UPDATE serving_releases SET candidate_percent = 5, generation = 1
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment = 'dev' $$,
  '55000', NULL, 'an older generation never lowers the share again');
SELECT lives_ok(
  $$ UPDATE serving_releases SET release_id = '00000000-0000-0000-0000-0000000000a2', digest = 'sha256:bd410271a6721c9bd0d81cbf664439803a6e26958a1fe2e801d57a749e1e95b6',
            candidate_release_id = NULL, candidate_digest = NULL, candidate_percent = NULL, candidate_match = NULL, generation = 3
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment = 'dev' $$,
  'the flip: the candidate becomes the stable release and the candidate is cleared, in one generation');
SELECT is(
  (SELECT release_id::text FROM serving_releases WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment = 'dev'),
  '00000000-0000-0000-0000-0000000000a2', 'after the flip the stable release is the former candidate');

-- Revoking ---------------------------------------------------------------------------------------

SELECT throws_ok(
  $$ UPDATE serving_releases SET state = 'REVOKED'
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment = 'stg' $$,
  '23514', NULL, 'a revoked pointer serves nothing, so it cannot keep a candidate');
SELECT lives_ok(
  $$ UPDATE serving_releases SET state = 'REVOKED', candidate_release_id = NULL, candidate_digest = NULL, candidate_percent = NULL, candidate_match = NULL
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment = 'stg' $$,
  'a revocation clears the candidate at the generation it revokes');
SELECT throws_ok(
  $$ UPDATE serving_releases SET candidate_release_id = '00000000-0000-0000-0000-0000000000a1', candidate_digest = 'sha256:ec88b90cb2d13c6438a3a1e19883bdcb940fe65d3a3122a84302d690f919d89c',
            candidate_percent = 5, candidate_match = ''
      WHERE account_id = '00000000-0000-0000-0000-00000000aaa1' AND environment = 'stg' $$,
  '55000', NULL, 'a candidate cannot be added to a revoked pointer');

-- Admission --------------------------------------------------------------------------------------

RESET ROLE;
SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', '00000000-0000-0000-0000-00000000aaa1', true);
SELECT is((SELECT count(*)::int FROM serving_releases), 2, 'admission reads the pointers of its account, with their candidate columns');
SELECT lives_ok($$ SELECT candidate_release_id, candidate_percent, candidate_match FROM serving_releases $$, 'admission can read the candidate');
SELECT throws_ok($$ UPDATE serving_releases SET candidate_percent = 100 $$, '42501', NULL, 'admission cannot change a candidate');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
