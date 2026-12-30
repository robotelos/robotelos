-- pgTAP: observations and the watch set of a run (migration 20261220100000).

BEGIN;

SELECT plan(9);

SELECT has_table('robotelos_observations');
SELECT col_is_pk('robotelos_observations', ARRAY['account_id', 'key'], 'one record per key and account');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname = 'robotelos_observations' AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced'
);
SELECT policies_are('robotelos_observations', ARRAY['account_isolation', 'engine_all']);
SELECT table_privs_are('robotelos_observations', 'robotelos_app', ARRAY['SELECT'], 'the application only reads: an ingress with the role of the engine writes');
SELECT throws_ok(
  $$ INSERT INTO robotelos_observations (account_id, key, version) VALUES ('acct_1', '', 1) $$,
  '23514', NULL, 'an empty key is refused'
);

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, plan)
VALUES ('run_1', 'acct_1', 'conv_1', '{}',
        '{"steps":[{"key":"a","watch":{"keys":["price/camera","permit/42"]}},{"key":"b"},{"key":"c","watch":{"until":"2030-01-01T00:00:00Z"}}]}');

SELECT is((SELECT watch_keys FROM robotelos_engine_runs WHERE run_id = 'run_1'), ARRAY['price/camera', 'permit/42'],
  'the watch set is every key that a step of the plan watches');

UPDATE robotelos_engine_runs SET plan = '{"steps":[{"key":"a"}]}' WHERE run_id = 'run_1';
SELECT is((SELECT watch_keys FROM robotelos_engine_runs WHERE run_id = 'run_1'), '{}'::text[], 'a new plan without keys has an empty watch set');

UPDATE robotelos_engine_runs SET plan = NULL WHERE run_id = 'run_1';
SELECT is((SELECT watch_keys FROM robotelos_engine_runs WHERE run_id = 'run_1'), '{}'::text[], 'a run without a plan has an empty watch set');

SELECT * FROM finish();
ROLLBACK;
