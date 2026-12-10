-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: a question that could not be told (docs/architecture/design-lost-question.md, L1b; migration 20261210130000). The engine
-- sets untold_since when the report that asks gives up; the application clears it when the agent's reply asks the question, and records
-- the message that did so in untold_trigger. Both columns are nullable and have no default. The application changes them only in its
-- own account: the existing table grant and the account_isolation policy apply.

BEGIN;

SELECT plan(9);

SELECT has_column('robotelos_engine_waits', 'untold_since', 'a question records since when it was not told');
SELECT col_type_is('robotelos_engine_waits', 'untold_since', 'timestamp with time zone');
SELECT col_hasnt_default('robotelos_engine_waits', 'untold_since', 'a question is told unless the engine says it was not');
SELECT has_column('robotelos_engine_waits', 'untold_trigger', 'a question records the message whose reply told it');
SELECT col_type_is('robotelos_engine_waits', 'untold_trigger', 'text');
SELECT col_hasnt_default('robotelos_engine_waits', 'untold_trigger', 'no message told a question that nobody marked');

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r_a', 'a', 'c_a', '{}'), ('r_b', 'b', 'c_b', '{}');
INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, task_key, untold_since)
VALUES ('w_a', 'a', 'c_a', 'r_a', 'INPUT', 'x', '{}', 1, now() + interval '30 minutes', 's', now()),
       ('w_b', 'b', 'c_b', 'r_b', 'INPUT', 'x', '{}', 1, now() + interval '30 minutes', 's', now());

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', 'a', true);
SELECT lives_ok(
  $$ UPDATE robotelos_engine_waits SET untold_since = NULL, untold_trigger = 'evt_1' WHERE wait_id = 'w_a' $$,
  'the application marks a question of its own account as told'
);
UPDATE robotelos_engine_waits SET untold_since = NULL, untold_trigger = 'evt_x' WHERE wait_id = 'w_b';
RESET ROLE;
SELECT is(
  (SELECT untold_since IS NOT NULL AND untold_trigger IS NULL FROM robotelos_engine_waits WHERE wait_id = 'w_b'), true,
  'the question of another account stays untold: the update reached no row'
);
SELECT is(
  (SELECT untold_since IS NULL AND untold_trigger = 'evt_1' FROM robotelos_engine_waits WHERE wait_id = 'w_a'), true,
  'the own question is told, by the message recorded'
);

SELECT * FROM finish();

ROLLBACK;
