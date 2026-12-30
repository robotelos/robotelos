-- pgTAP: goals, facts and the engine core (migration 20261113130000).

BEGIN;

SELECT plan(18);

SELECT has_table('robotelos_goals');
SELECT has_table('robotelos_goal_events');
SELECT has_table('robotelos_facts');
SELECT has_table('robotelos_engine_runs');
SELECT has_table('robotelos_engine_operations');

SELECT col_is_pk('robotelos_goal_events', ARRAY['goal_id', 'seq'], 'a goal has one event per sequence number');
SELECT col_is_pk('robotelos_engine_operations', ARRAY['run_id', 'op_key'], 'an operation is named by its run and key: asking twice names the same one');
SELECT col_is_pk('robotelos_facts', ARRAY['account_id', 'scope_kind', 'scope_id', 'key'], 'a fact is the latest value in a scope');

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname IN ('robotelos_goals', 'robotelos_goal_events', 'robotelos_facts', 'robotelos_engine_runs', 'robotelos_engine_operations')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on every goal and engine table'
);
SELECT policies_are('robotelos_engine_runs', ARRAY['account_isolation', 'broker_read', 'engine_all', 'retention_read']);
SELECT policies_are('robotelos_goals', ARRAY['account_isolation', 'engine_all', 'retention_read']);
SELECT table_privs_are('robotelos_goals', 'robotelos_app', ARRAY['SELECT'], 'the application reads the goals of its own account and changes none');

SELECT throws_ok(
  $$ INSERT INTO robotelos_goals (goal_id, account_id, conversation_id, objective, criteria, status, revision, definition_revision)
     VALUES ('g1', 'a', 'c', 'x', '[]', 'DONE', 1, 1) $$,
  '23514', NULL, 'a goal status outside the lifecycle is refused'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_goals (goal_id, account_id, conversation_id, objective, criteria, status, revision, definition_revision)
     VALUES ('g1', 'a', 'c', 'x', '[]', 'ACTIVE', 1, 2) $$,
  '23514', NULL, 'the definition revision cannot exceed the revision'
);

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r1', 'a', 'c', '{}');
SELECT throws_ok(
  $$ UPDATE robotelos_engine_runs SET status = 'FAILED' WHERE run_id = 'r1' $$,
  '23514', NULL, 'a run pauses, it does not fail (ADR 0002)'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state)
     VALUES ('r1', 'm1', 'a', 'model', 'planner', '{}', 'd', 'k', 'SENT') $$,
  '23514', NULL, 'an operation state outside the ledger states is refused'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state)
     VALUES ('r1', 'm1', 'a', 'model', 'planner', '{}', 'd', 'k', 'AUTHORIZED') $$,
  'an operation can be committed as an intent'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state)
     VALUES ('r1', 'm1', 'a', 'model', 'planner', '{}', 'd', 'k', 'AUTHORIZED') $$,
  '23505', NULL, 'the same operation key cannot be created twice'
);

SELECT * FROM finish();

ROLLBACK;
