-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The lineage root of a run's conversation (issue #300, docs/architecture/design-cancel-with-approval.md 3.6): the
-- conversation segments linked by a rollover (Predecessor, Successor) share one supersede ledger, one idempotency
-- key space and one supersede lock, scoped by this root. The engine writes it when it submits a run. There is no
-- backfill: a NULL row (an older binary, a row from before this migration) is read as COALESCE(lineage_root,
-- conversation_id), so its root is its own conversation and every stored key stays as it is.
ALTER TABLE robotelos_engine_runs ADD COLUMN IF NOT EXISTS lineage_root text;
