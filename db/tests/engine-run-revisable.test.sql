-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: a paused run says whether it stopped for a business reason that a revised plan could take up
-- (robotelos/robotelos#293, migration 20261210162301). Only a PAUSED run can carry the mark, every run
-- starts without it, the application can read it and only the engine writes it.

BEGIN;

SELECT plan(9);

SELECT has_column('robotelos_engine_runs', 'revisable');
SELECT col_type_is('robotelos_engine_runs', 'revisable', 'boolean');
SELECT col_not_null('robotelos_engine_runs', 'revisable');
SELECT col_default_is('robotelos_engine_runs', 'revisable', 'false');

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, status) VALUES ('r1', 'a', 'c', '{}', 'RUNNING');
SELECT throws_ok($$ UPDATE robotelos_engine_runs SET revisable = true WHERE run_id = 'r1' $$, '23514', NULL,
  'a running run cannot be marked revisable');
SELECT lives_ok($$ UPDATE robotelos_engine_runs SET status = 'PAUSED', revisable = true WHERE run_id = 'r1' $$,
  'a paused run can be marked revisable');
SELECT throws_ok($$ UPDATE robotelos_engine_runs SET status = 'RUNNING' WHERE run_id = 'r1' $$, '23514', NULL,
  'a run cannot leave PAUSED with the mark still set');
SELECT is(has_column_privilege('robotelos_app', 'robotelos_engine_runs', 'revisable', 'SELECT'), true,
  'the application can read the mark');
SELECT is(has_column_privilege('robotelos_app', 'robotelos_engine_runs', 'revisable', 'UPDATE'), false,
  'the application cannot change the mark');

SELECT * FROM finish();

ROLLBACK;
