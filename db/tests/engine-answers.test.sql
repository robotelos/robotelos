-- pgTAP: the person's answer to an input obligation is a command like the others (migration 20261123110000).

BEGIN;

SELECT plan(3);

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r1', 'a', 'c', '{}');

SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, subject, payload)
     VALUES ('cmd1', 'a', 'c', 'r1', 'ANSWER', 'w1', '{"obligation_id":"w1","version":1,"values":{"party_size":2}}') $$,
  'the person can answer an obligation'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind) VALUES ('cmd2', 'a', 'c', 'r1', 'APPROVE') $$,
  'the other kinds go on as before'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind) VALUES ('cmd3', 'a', 'c', 'r1', 'PAUSE') $$,
  '23514', NULL, 'a kind of command that does not exist is still refused'
);

SELECT * FROM finish();

ROLLBACK;
