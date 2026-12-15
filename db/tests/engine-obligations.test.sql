-- pgTAP: an input wait is an obligation of one task, with a version and permitted responders
-- (docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md, section 2; migration 20261123100000).

BEGIN;

SELECT plan(14);

SELECT has_column('robotelos_engine_waits', 'version', 'a question has a version, raised when what is asked changes');
SELECT has_column('robotelos_engine_waits', 'responders', 'a question names who may answer');
SELECT has_column('robotelos_engine_waits', 'task_key', 'a question belongs to one task of the plan');
SELECT col_not_null('robotelos_engine_waits', 'task_key', 'a question without a task is the empty key, not null');

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r1', 'a', 'c', '{}');

SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at)
     VALUES ('w0', 'a', 'c', 'r1', 'INPUT', 'Legacy question', '{}', 1, now() + interval '30 minutes') $$,
  'a question without a task can still be opened'
);
SELECT is(
  (SELECT version FROM robotelos_engine_waits WHERE wait_id = 'w0'), 1,
  'a question starts at version 1'
);
SELECT is(
  (SELECT responders FROM robotelos_engine_waits WHERE wait_id = 'w0'), ARRAY[]::text[],
  'no named responder means nobody may answer (ADR 0050, decisions 3 and 7)'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at)
     VALUES ('w1', 'a', 'c', 'r1', 'INPUT', 'Another legacy', '{}', 1, now() + interval '30 minutes') $$,
  '23505', NULL, 'a second open question without a task in the conversation is still refused'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, task_key, responders)
     VALUES ('w2', 'a', 'c', 'r1', 'INPUT', 'Which model?', '{}', 1, now() + interval '30 minutes', 'm1', ARRAY['par_1']) $$,
  'a question of one task is open next to the question without a task'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, task_key)
     VALUES ('w3', 'a', 'c', 'r1', 'INPUT', 'Which day?', '{}', 1, now() + interval '30 minutes', 'm2') $$,
  'another task of the same conversation can wait for its own input at the same time'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, task_key)
     VALUES ('w4', 'a', 'c', 'r1', 'INPUT', 'Which model again?', '{}', 1, now() + interval '30 minutes', 'm1') $$,
  '23505', NULL, 'a task has at most one open question'
);
SELECT lives_ok(
  $$ UPDATE robotelos_engine_waits SET status = 'RESOLVED' WHERE wait_id = 'w2' $$,
  'a question of a task is closed when it is answered'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, task_key, version)
     VALUES ('w5', 'a', 'c', 'r1', 'INPUT', 'Which model, now with a new price?', '{}', 2, now() + interval '30 minutes', 'm1', 2) $$,
  'once closed, the task can ask again, at a higher version'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, task_key, version)
     VALUES ('w6', 'a', 'c', 'r1', 'INPUT', 'x', '{}', 1, now(), 'm9', 0) $$,
  '23514', NULL, 'a version starts at 1'
);

SELECT * FROM finish();

ROLLBACK;
