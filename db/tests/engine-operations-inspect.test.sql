-- pgTAP: the application can count the operations of its own account and read nothing else of
-- them (migration 20261119140000).

BEGIN;

SELECT plan(6);

SELECT is(
  (SELECT string_agg(attname::text, ',' ORDER BY attname::text COLLATE "C") FROM pg_attribute
    WHERE attrelid = 'robotelos_engine_operations'::regclass AND attnum > 0 AND NOT attisdropped
      AND has_column_privilege('robotelos_app', attrelid, attnum, 'SELECT')),
  'account_id,capability,kind,op_key,run_id,state',
  'the application sees which capability was used and how it ended, and no input, result or error'
);
SELECT is(
  has_table_privilege('robotelos_app', 'robotelos_engine_operations', 'INSERT, UPDATE, DELETE'), false,
  'and it cannot change an operation'
);
SELECT policies_are('robotelos_engine_operations', ARRAY['account_isolation', 'engine_all', 'retention_read']);

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r1', 'a', 'c', '{}'), ('r2', 'b', 'c', '{}');
INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state) VALUES
  ('r1', 'c/1/ride', 'a', 'capability', 'test.ride', '{}', 'd', 'k1', 'SUCCEEDED'),
  ('r2', 'c/1/ride', 'b', 'capability', 'test.ride', '{}', 'd', 'k2', 'SUCCEEDED');

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', 'a', true);
SELECT is((SELECT count(*)::int FROM robotelos_engine_operations), 1, 'the application counts the operations of its own account');
SELECT is((SELECT count(*)::int FROM robotelos_engine_operations WHERE account_id = 'b'), 0, 'and not those of another');
SELECT throws_ok($$ SELECT input FROM robotelos_engine_operations $$, '42501', NULL, 'reading an input is refused');
RESET ROLE;

SELECT * FROM finish();

ROLLBACK;
