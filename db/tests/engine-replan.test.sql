-- pgTAP: the plan of a run can be revised in the middle of the run (migration 20261119120000).

BEGIN;

SELECT plan(12);

SELECT has_column('robotelos_engine_runs', 'plan_revision', 'a run knows which revision of its plan it follows');
SELECT has_table('robotelos_engine_plan_revisions');
SELECT col_is_pk('robotelos_engine_plan_revisions', ARRAY['run_id', 'revision']);

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname = 'robotelos_engine_plan_revisions'
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on robotelos_engine_plan_revisions'
);
SELECT policies_are('robotelos_engine_plan_revisions', ARRAY['engine_all']);
SELECT table_privs_are('robotelos_engine_plan_revisions', 'robotelos_engine', ARRAY['SELECT', 'INSERT'], 'the engine keeps the plans it replaced, and never changes one');
SELECT table_privs_are('robotelos_engine_plan_revisions', 'robotelos_app', ARRAY[]::text[], 'the application does not see plans');

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r1', 'a', 'c', '{}');

SELECT is((SELECT plan_revision FROM robotelos_engine_runs WHERE run_id = 'r1'), 1, 'a run starts at the first revision');
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_plan_revisions (run_id, revision, account_id, plan, reason) VALUES ('r1', 1, 'a', '{"steps":[]}', 'the person changed it') $$,
  'the plan that was replaced is kept'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_plan_revisions (run_id, revision, account_id, plan, reason) VALUES ('r1', 1, 'a', '{}', 'again') $$,
  '23505', NULL, 'a revision is kept once'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason) VALUES ('cmd1', 'a', 'c', 'r1', 'REPLAN', 'I will walk') $$,
  'the person can ask for the plan to be changed'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind) VALUES ('cmd2', 'a', 'c', 'r1', 'PAUSE') $$,
  '23514', NULL, 'a kind of command that does not exist is still refused'
);

SELECT * FROM finish();

ROLLBACK;
