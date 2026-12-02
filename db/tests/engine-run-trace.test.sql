-- pgTAP: a run keeps the trace context of the request that made it (migration 20261118150000).

BEGIN;

SELECT plan(4);

SELECT has_column('robotelos_engine_runs', 'traceparent');
SELECT col_not_null('robotelos_engine_runs', 'traceparent');
SELECT col_default_is('robotelos_engine_runs', 'traceparent', '', 'a request without trace context leaves it empty');

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r1', 'a', 'c', '{}');
SELECT is((SELECT traceparent FROM robotelos_engine_runs WHERE run_id = 'r1'), '', 'an old run has none');

SELECT * FROM finish();

ROLLBACK;
