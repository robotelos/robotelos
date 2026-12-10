-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: an operation can carry the evidence of how it ended (issue #46, migration 20261210120000):
-- NOT_APPLIED (the provider said nothing was done), RESULT_UNREADABLE (the provider said it was done,
-- the result cannot be read), or nothing. No other code is stored, and the application does not see it.

BEGIN;

SELECT plan(9);

SELECT has_column('robotelos_engine_operations', 'outcome_code');
SELECT col_type_is('robotelos_engine_operations', 'outcome_code', 'text');
SELECT col_is_null('robotelos_engine_operations', 'outcome_code');

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r1', 'a', 'c', '{}');
SELECT lives_ok($$ INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state)
  VALUES ('r1', 'c/1/none', 'a', 'capability', 'test.ride', '{}', 'd', 'k0', 'FAILED') $$, 'an operation without a code');
SELECT lives_ok($$ INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, outcome_code)
  VALUES ('r1', 'c/1/refused', 'a', 'capability', 'test.ride', '{}', 'd', 'k1', 'FAILED', 'NOT_APPLIED') $$, 'a refusal with evidence');
SELECT lives_ok($$ INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, outcome_code)
  VALUES ('r1', 'c/1/unreadable', 'a', 'capability', 'test.ride', '{}', 'd', 'k2', 'UNKNOWN', 'RESULT_UNREADABLE') $$, 'an applied result that cannot be read');
SELECT lives_ok($$ UPDATE robotelos_engine_operations SET state = 'SUCCEEDED' WHERE op_key = 'c/1/unreadable' $$,
  'no rule ties the code to the state: a later lookup can settle it and the code stays');
SELECT throws_ok($$ INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, outcome_code)
  VALUES ('r1', 'c/1/other', 'a', 'capability', 'test.ride', '{}', 'd', 'k3', 'FAILED', 'TIMEOUT') $$, '23514', NULL, 'no other code');
SELECT is(has_column_privilege('robotelos_app', 'robotelos_engine_operations', 'outcome_code', 'SELECT'), false,
  'the application does not read the code');

SELECT * FROM finish();

ROLLBACK;
