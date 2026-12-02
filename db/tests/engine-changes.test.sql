-- pgTAP: the person's change of values of a plan that has not started is a command like the others (migration 20261123120000).

BEGIN;

SELECT plan(3);

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r1', 'a', 'c', '{}');

SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, payload)
     VALUES ('cmd1', 'a', 'c', 'r1', 'CHANGE', '{"changes":{"taxi.time":"18:15"}}') $$,
  'the person can change values of the plan'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, subject, payload)
     VALUES ('cmd2', 'a', 'c', 'r1', 'ANSWER', 'w1', '{}') $$,
  'the other kinds go on as before'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind) VALUES ('cmd3', 'a', 'c', 'r1', 'PAUSE') $$,
  '23514', NULL, 'a kind of command that does not exist is still refused'
);

SELECT * FROM finish();

ROLLBACK;
