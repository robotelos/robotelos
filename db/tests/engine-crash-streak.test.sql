-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: the count of engines that died on a run (migration 20261223100000).

BEGIN;

SELECT plan(4);

SELECT has_column('robotelos_engine_runs', 'crash_streak');
SELECT col_not_null('robotelos_engine_runs', 'crash_streak');
SELECT col_default_is('robotelos_engine_runs', 'crash_streak', '0', 'a new run has killed no engine');
SELECT col_has_check('robotelos_engine_runs', 'crash_streak', 'the count is never negative');

SELECT * FROM finish();
ROLLBACK;
