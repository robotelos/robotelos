-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: compaction of watch readings (migration 20261223120000).

BEGIN;

SELECT plan(7);

SELECT has_function('robotelos_compact_watch', ARRAY['text', 'text', 'integer', 'text']);
SELECT is_definer('robotelos_compact_watch', ARRAY['text', 'text', 'integer', 'text'], 'the engine compacts through the function, it has no DELETE');
SELECT function_privs_are('robotelos_compact_watch', ARRAY['text', 'text', 'integer', 'text'], 'robotelos_app', ARRAY[]::text[], 'the application cannot compact');
SELECT table_privs_are('robotelos_engine_operations', 'robotelos_engine', ARRAY['SELECT', 'INSERT', 'UPDATE'], 'the engine has no DELETE on the ledger');

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('run_1', 'acct_1', 'conv_1', '{}');
INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state)
SELECT 'run_1', 'c/abc_def/watch#' || c, 'acct_1', 'capability', 'shop.price.get', '{}', 'sha256:x', 'k' || c,
       CASE WHEN c = 3 THEN 'UNKNOWN' ELSE 'SUCCEEDED' END
  FROM generate_series(1, 8) c;
INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state)
VALUES ('run_1', 'c/abcXdef/watch#1', 'acct_1', 'capability', 'shop.price.get', '{}', 'sha256:x', 'other', 'SUCCEEDED'),
       ('run_1', 'c/abc_def/watch', 'acct_1', 'capability', 'shop.price.get', '{}', 'sha256:x', 'plain', 'SUCCEEDED');

SELECT is(robotelos_compact_watch('run_1', 'c/abc_def/watch', 6, 'c/abc_def/watch#1'), 3, 'cycles 2, 4 and 5 go: the baseline, a reading in doubt and the tail stay');
SELECT bag_eq(
  $$ SELECT op_key FROM robotelos_engine_operations WHERE run_id = 'run_1' $$,
  $$ VALUES ('c/abc_def/watch#1'), ('c/abc_def/watch#3'), ('c/abc_def/watch#6'), ('c/abc_def/watch#7'), ('c/abc_def/watch#8'),
            ('c/abcXdef/watch#1'), ('c/abc_def/watch') $$,
  'a key that only matches as a pattern, and the step''s own key, stay'
);
SELECT is(robotelos_compact_watch('run_2', 'c/abc_def/watch', 6, NULL), 0, 'another run loses nothing');

SELECT * FROM finish();
ROLLBACK;
