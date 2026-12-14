-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The tokens the provider reported for a model call (issue #464). A JSON object on a model operation, or NULL:
-- not reported, or not yet written. A capability operation carries no usage. Additive, no default and no
-- backfill: an older row has no usage. The engine role writes it through its table grant; the application role
-- gets no grant on the column.
ALTER TABLE robotelos_engine_operations ADD COLUMN IF NOT EXISTS usage json
  CONSTRAINT robotelos_engine_operations_usage_check
  CHECK (usage IS NULL OR (kind = 'model' AND json_typeof(usage) = 'object'));

COMMENT ON COLUMN robotelos_engine_operations.usage IS
  'Tokens the provider reported for a model call, as a JSON object. NULL: not reported or not yet written.';
