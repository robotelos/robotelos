-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The evidence of how an operation ended (issue #46, docs/architecture/design-planner-fallback-ordering.md). A
-- set of alternatives goes on to its next branch only after a refusal with evidence:
--   NOT_APPLIED        the provider said that nothing was done (with a FAILED state);
--   RESULT_UNREADABLE  the provider said that it was done and the result cannot be read (with an UNKNOWN state);
--   NULL or ''         no such evidence: a plain FAILED does not hand over to the next branch.
-- The set is closed. No rule ties a code to a state: a lookup after an abandonment can settle an unreadable
-- operation as SUCCEEDED, and its code stays. Additive, no backfill: an older row has no code, so an older plain
-- failure no longer hands over. The application role gets no grant on the column.
ALTER TABLE robotelos_engine_operations ADD COLUMN IF NOT EXISTS outcome_code text
  CONSTRAINT robotelos_engine_operations_outcome_code_check
  CHECK (outcome_code IN ('', 'NOT_APPLIED', 'RESULT_UNREADABLE'));
