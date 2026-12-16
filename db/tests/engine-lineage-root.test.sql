-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: an engine run keeps the lineage root of its conversation, so a rollover shares one ledger, key and
-- lock (migration 20261210100000, docs/architecture/design-cancel-with-approval.md 3.6). The column is nullable
-- and has no default: a row of an older binary leaves it NULL, and readers take the conversation id then.

BEGIN;

SELECT plan(5);

SELECT has_column('robotelos_engine_runs', 'lineage_root');
SELECT col_type_is('robotelos_engine_runs', 'lineage_root', 'text');
SELECT col_is_null('robotelos_engine_runs', 'lineage_root', 'a row without a root stays valid');
SELECT col_hasnt_default('robotelos_engine_runs', 'lineage_root', 'nothing fills the root for a writer that does not know it');

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request) VALUES ('r_old', 'a', 'conv_b', '{}');
SELECT is(
  (SELECT COALESCE(lineage_root, conversation_id) FROM robotelos_engine_runs WHERE run_id = 'r_old'),
  'conv_b',
  'a row of an older binary resolves to its own conversation'
);

SELECT * FROM finish();

ROLLBACK;
