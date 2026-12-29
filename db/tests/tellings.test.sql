-- pgTAP: what a person is told when a thing begins (migration 20270119110000).

BEGIN;

SELECT plan(11);

SELECT has_table('robotelos_tellings');
SELECT col_is_pk('robotelos_tellings', ARRAY['telling_id'], 'one thing is told once: its identity is the key');
SELECT has_index('robotelos_tellings', 'robotelos_tellings_due', 'due tellings are found by their time');

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname = 'robotelos_tellings'
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on robotelos_tellings'
);
SELECT policies_are('robotelos_tellings', ARRAY['account_isolation', 'engine_all']);
SELECT table_privs_are('robotelos_tellings', 'robotelos_engine', ARRAY['SELECT', 'INSERT'], 'the engine records and reads tellings; it deletes none and changes only the decision');
SELECT column_privs_are('robotelos_tellings', 'decision', 'robotelos_engine', ARRAY['SELECT', 'INSERT', 'UPDATE'], 'the engine decides a telling');
SELECT table_privs_are('robotelos_tellings', 'robotelos_app', ARRAY['SELECT'], 'the application only reads the tellings of its own account');

SELECT lives_ok(
  $$ INSERT INTO robotelos_tellings (telling_id, account_id, owner_id, run_id, op_key, due_at)
     VALUES ('thing_00000000000000000000000000000001', 'acct_1', 'user_1', 'run_1', 'c/remind', '2027-01-18 08:00:00+00') $$,
  'a telling can be written'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_tellings (telling_id, account_id, owner_id, run_id, op_key, due_at)
     VALUES ('thing_00000000000000000000000000000001', 'acct_1', 'user_1', 'run_2', 'c/remind', '2027-01-18 09:00:00+00') $$,
  '23505', NULL, 'the same thing has no second telling'
);
SELECT throws_ok(
  $$ UPDATE robotelos_tellings SET decision = 'TOLD' WHERE telling_id = 'thing_00000000000000000000000000000001' $$,
  '23514', NULL, 'a decision has the time it was made'
);

SELECT * FROM finish();
ROLLBACK;
