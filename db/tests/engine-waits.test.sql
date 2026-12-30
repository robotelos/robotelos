-- pgTAP: waits of a run, the first being a question to the person (migration 20261118120000).

BEGIN;

SELECT plan(15);

SELECT has_table('robotelos_engine_waits');
SELECT col_is_pk('robotelos_engine_waits', ARRAY['wait_id']);
SELECT has_index('robotelos_engine_waits', 'robotelos_engine_waits_one_open_input', 'a run has at most one open question per step');

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname = 'robotelos_engine_waits'
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on robotelos_engine_waits'
);
SELECT policies_are('robotelos_engine_waits', ARRAY['account_isolation', 'engine_all']);
SELECT table_privs_are('robotelos_engine_waits', 'robotelos_engine', ARRAY['SELECT', 'INSERT', 'UPDATE'], 'the engine opens and closes waits');
SELECT table_privs_are('robotelos_engine_waits', 'robotelos_app', ARRAY['SELECT', 'UPDATE'], 'the application reads the open question and closes it when the person answers');

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r1', 'a', 'c', '{}');
INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r2', 'a', 'c', '{}');

SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at)
     VALUES ('w1', 'a', 'c', 'r1', 'INPUT', 'Remind me to call mom', '{"ask":[]}', 1, now() + interval '30 minutes') $$,
  'a question can be opened'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at)
     VALUES ('w2', 'a', 'c', 'r1', 'INPUT', 'Another', '{}', 1, now() + interval '30 minutes') $$,
  '23505', NULL, 'a second open question of the same step of the same run is refused'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at)
     VALUES ('w2b', 'a', 'c', 'r2', 'INPUT', 'Another goal', '{}', 1, now() + interval '30 minutes') $$,
  'another goal of the same conversation keeps its own open question'
);
SELECT lives_ok(
  $$ UPDATE robotelos_engine_waits SET status = 'RESOLVED' WHERE wait_id = 'w1' $$,
  'a question is closed when it is answered'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at)
     VALUES ('w3', 'a', 'c', 'r1', 'INPUT', 'Next', '{}', 2, now() + interval '30 minutes') $$,
  'once the first is closed, the next question can be opened'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at)
     VALUES ('w4', 'a', 'c2', 'r1', 'NO_SUCH_KIND', 'x', '{}', 1, now()) $$,
  '23514', NULL, 'a kind of wait that does not exist yet is refused'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at)
     VALUES ('w5', 'a', 'c3', 'r1', 'INPUT', 'x', '{}', 0, now()) $$,
  '23514', NULL, 'a question is asked at least once'
);
SELECT throws_ok(
  $$ UPDATE robotelos_engine_waits SET status = 'DONE' WHERE wait_id = 'w3' $$,
  '23514', NULL, 'a status outside the lifecycle is refused'
);

SELECT * FROM finish();

ROLLBACK;
