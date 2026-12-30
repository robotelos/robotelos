-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: resolved TIMER waits are compacted (migration 20261224100000).

BEGIN;

SELECT plan(5);

SELECT is_definer('robotelos_compact_timers', ARRAY['text'], 'the engine compacts through the function, it has no DELETE');
SELECT function_privs_are('robotelos_compact_timers', ARRAY['text'], 'robotelos_app', ARRAY[]::text[], 'the application cannot compact');
SELECT function_privs_are('robotelos_compact_timers', ARRAY['text'], 'robotelos_engine', ARRAY['EXECUTE'], 'the engine can');

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('run_1', 'acct_1', 'conv_1', '{}');
INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, status, request, payload, asked, expires_at)
VALUES ('w1', 'acct_1', 'conv_1', 'run_1', 'TIMER', 'RESOLVED', '', '{}', 1, now()),
       ('w2', 'acct_1', 'conv_1', 'run_1', 'TIMER', 'OPEN', '', '{}', 1, now()),
       ('w3', 'acct_1', 'conv_1', 'run_1', 'APPROVAL', 'RESOLVED', '', '{}', 1, now());

SELECT is(robotelos_compact_timers('run_1'), 1, 'only the resolved timer goes');
SELECT bag_eq($$ SELECT wait_id FROM robotelos_engine_waits WHERE run_id = 'run_1' $$, $$ VALUES ('w2'), ('w3') $$, 'an open timer and an approval stay');

SELECT * FROM finish();
ROLLBACK;
