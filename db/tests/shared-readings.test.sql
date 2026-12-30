-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: shared readings of watches (migration 20261223110000).

BEGIN;

SELECT plan(5);

SELECT has_column('robotelos_engine_operations', 'share_lead');
SELECT has_column('robotelos_engine_operations', 'shared_from');
SELECT col_default_is('robotelos_engine_operations', 'share_lead', 'false', 'a reading leads nothing until it says so');
SELECT has_index('robotelos_engine_operations', 'robotelos_engine_operations_shared', 'the readings that may be copied are found by capability and input');
SELECT col_has_check('robotelos_engine_operations', ARRAY['share_lead', 'shared_from'], 'a copy is never a lead, so a copy is never copied');

SELECT * FROM finish();
ROLLBACK;
