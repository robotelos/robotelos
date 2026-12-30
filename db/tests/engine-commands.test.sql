-- pgTAP: commands to a run, the first being to abandon it (migration 20261118130000).

BEGIN;

SELECT plan(15);

SELECT has_table('robotelos_engine_commands');
SELECT col_is_pk('robotelos_engine_commands', ARRAY['command_id']);

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname = 'robotelos_engine_commands'
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on robotelos_engine_commands'
);
SELECT policies_are('robotelos_engine_commands', ARRAY['account_isolation', 'engine_all', 'retention_abandon', 'retention_read']);
SELECT table_privs_are('robotelos_engine_commands', 'robotelos_app', ARRAY['SELECT', 'INSERT'], 'the application asks; it never changes a command');
SELECT table_privs_are('robotelos_engine_commands', 'robotelos_engine', ARRAY['SELECT', 'INSERT', 'UPDATE'], 'the engine decides and records how a command ended, and asks to stop work whose arrangement was undone');

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r1', 'a', 'c', '{}');

SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason)
     VALUES ('cmd1', 'a', 'c', 'r1', 'ABANDON', 'never mind') $$,
  'a command can be asked'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason)
     VALUES ('cmd1', 'a', 'c', 'r1', 'ABANDON', 'again') $$,
  '23505', NULL, 'the same command id cannot be asked twice: a delivery that is repeated names the same command'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind) VALUES ('cmd2', 'a', 'c', 'r1', 'PAUSE') $$,
  '23514', NULL, 'a kind of command that does not exist yet is refused'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind) VALUES ('cmd3', 'a', 'c', 'r1', 'SUSPEND'), ('cmd4', 'a', 'c', 'r1', 'RESUME') $$,
  'a command to wait and a command to go on are accepted (migration 20261123130000)'
);
SELECT is(
  (SELECT status FROM robotelos_engine_commands WHERE command_id = 'cmd1'), 'PENDING', 'a command starts pending'
);
SELECT lives_ok(
  $$ UPDATE robotelos_engine_commands SET status = 'APPLIED', outcome = 'ABANDONED' WHERE command_id = 'cmd1' $$,
  'the engine closes a command'
);
SELECT throws_ok(
  $$ UPDATE robotelos_engine_commands SET status = 'DONE' WHERE command_id = 'cmd1' $$,
  '23514', NULL, 'a status outside the lifecycle is refused'
);
SELECT lives_ok(
  $$ UPDATE robotelos_engine_runs SET status = 'CANCELLED' WHERE run_id = 'r1' $$,
  'a run can end as cancelled'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state)
     VALUES ('r1', 'c/x', 'a', 'capability', 'restaurant.reserve', '{}', 'd', 'k', 'CANCELLED') $$,
  'an operation that was never sent can be cancelled'
);

SELECT * FROM finish();

ROLLBACK;
