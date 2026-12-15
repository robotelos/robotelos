-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: a model operation can carry the tokens the provider reported for the call (issue #464). The column
-- is a JSON object or NULL, only on a model operation; a capability operation carries no usage. The
-- application role does not see or write it; the engine role writes it.

BEGIN;

SELECT plan(13);

SELECT has_column('robotelos_engine_operations', 'usage');
SELECT col_type_is('robotelos_engine_operations', 'usage', 'json');
SELECT col_is_null('robotelos_engine_operations', 'usage');

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r1', 'a', 'c', '{}');
SELECT lives_ok($$ INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state)
  VALUES ('r1', 'c/1/none', 'a', 'model', 'model', '{}', 'd', 'k0', 'SUCCEEDED') $$, 'a model operation without usage');
SELECT lives_ok($$ INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, usage)
  VALUES ('r1', 'c/1/object', 'a', 'model', 'model', '{}', 'd', 'k1', 'SUCCEEDED', '{"input_tokens": 12, "output_tokens": 3}') $$,
  'a model operation with a usage object');
SELECT throws_ok($$ INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, usage)
  VALUES ('r1', 'c/1/array', 'a', 'model', 'model', '{}', 'd', 'k2', 'SUCCEEDED', '[1, 2]') $$, '23514', NULL, 'no array');
SELECT throws_ok($$ INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, usage)
  VALUES ('r1', 'c/1/string', 'a', 'model', 'model', '{}', 'd', 'k3', 'SUCCEEDED', '"many"') $$, '23514', NULL, 'no string');
SELECT throws_ok($$ INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, usage)
  VALUES ('r1', 'c/1/capability', 'a', 'capability', 'test.ride', '{}', 'd', 'k4', 'SUCCEEDED', '{"input_tokens": 1}') $$,
  '23514', NULL, 'a capability operation carries no usage');
SELECT is(has_column_privilege('robotelos_app', 'robotelos_engine_operations', 'usage', 'SELECT'), false,
  'the application does not read the usage');
SELECT is(has_column_privilege('robotelos_app', 'robotelos_engine_operations', 'usage', 'INSERT'), false,
  'the application does not insert the usage');
SELECT is(has_column_privilege('robotelos_app', 'robotelos_engine_operations', 'usage', 'UPDATE'), false,
  'the application does not update the usage');
SELECT is(has_column_privilege('robotelos_engine', 'robotelos_engine_operations', 'usage', 'UPDATE'), true,
  'the engine can write the usage');
SELECT lives_ok($$ UPDATE robotelos_engine_operations SET usage = '{"input_tokens": 5}' WHERE op_key = 'c/1/none' $$,
  'usage can be written after the call');

SELECT * FROM finish();

ROLLBACK;
