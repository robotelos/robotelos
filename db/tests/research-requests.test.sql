-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the requests of research (migration 20270102100000).

BEGIN;

SELECT plan(12);

SELECT has_table('robotelos_research_requests');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname = 'robotelos_research_requests' AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced'
);
SELECT table_privs_are('robotelos_research_requests', 'robotelos_app', ARRAY['SELECT'], 'the application only reads the requests');
SELECT table_privs_are('robotelos_research_requests', 'robotelos_engine', ARRAY['SELECT', 'INSERT'], 'the engine has no DELETE and no UPDATE of whole rows');
SELECT policies_are('robotelos_research_requests', ARRAY['engine_all', 'account_isolation']);
SELECT column_privs_are('robotelos_research_requests', 'outcome', 'robotelos_engine', ARRAY['SELECT', 'INSERT', 'UPDATE'], 'the engine writes what became of a request');
SELECT column_privs_are('robotelos_research_requests', 'account_id', 'robotelos_engine', ARRAY['SELECT', 'INSERT'], 'the engine cannot give a request to another account');

INSERT INTO robotelos_research_requests (run_id, op_key, attempt, account_id, capability, source) VALUES
  ('run_1', 'c/s', 1, 'acct_1', 'web.search', 'x'), ('run_2', 'c/s', 1, 'acct_2', 'web.search', 'x');
SELECT throws_ok(
  $$ INSERT INTO robotelos_research_requests (run_id, op_key, attempt, account_id, capability, source) VALUES ('run_1', 'c/s', 1, 'acct_1', 'web.search', 'x') $$,
  '23505', NULL, 'an attempt is counted once'
);
SELECT throws_ok(
  $$ UPDATE robotelos_research_requests SET outcome = 'maybe' WHERE run_id = 'run_1' $$,
  '23514', NULL, 'the outcome is one of a closed set'
);

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', 'acct_1', true);
SELECT results_eq('SELECT run_id FROM robotelos_research_requests', ARRAY['run_1'], 'an account reads its own requests');
SELECT throws_ok(
  $$ INSERT INTO robotelos_research_requests (run_id, op_key, attempt, account_id, capability, source) VALUES ('run_3', 'c/s', 1, 'acct_1', 'web.search', 'x') $$,
  '42501', NULL, 'the application writes no request'
);
SELECT set_config('robotelos.account_id', '', true);
SELECT is_empty('SELECT run_id FROM robotelos_research_requests', 'without an account nothing is read');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
