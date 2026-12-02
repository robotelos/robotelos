-- pgTAP: a change of facts can be recorded as a command to a run (migration 20261119150000).

BEGIN;

SELECT plan(6);

SELECT has_column('robotelos_engine_commands', 'payload', 'a command carries structured data');
INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r1', 'a', 'c', '{}');

SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, payload)
     VALUES ('cmd1', 'a', 'c', 'r1', 'FACT_CHANGED', '{"fact":"table.status","from":"confirmed","to":"cancelled"}') $$,
  'a trusted source can record that a fact changed'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason) VALUES ('cmd2', 'a', 'c', 'r1', 'REPLAN', 'I will walk') $$,
  'the other kinds go on as before'
);
SELECT is((SELECT payload::text FROM robotelos_engine_commands WHERE command_id = 'cmd2'), '{}', 'and has none unless it is given');
SELECT is((SELECT payload ->> 'fact' FROM robotelos_engine_commands WHERE command_id = 'cmd1'), 'table.status', 'the fact is kept as it was given');
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind) VALUES ('cmd3', 'a', 'c', 'r1', 'PAUSE') $$,
  '23514', NULL, 'a kind of command that does not exist is still refused'
);

SELECT * FROM finish();

ROLLBACK;
