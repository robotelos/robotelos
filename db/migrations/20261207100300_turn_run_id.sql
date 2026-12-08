-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The load run id of the command that queued an agent turn, so the turn span, which runs later in a
-- trace of its own, can carry it (issue #126, docs/architecture/observability.md). Only the validated
-- bare id is stored: empty when the command carried none, otherwise 1 to 128 characters
-- (protocol.MaxRunIDLen). It is never a metric attribute or a log field.
ALTER TABLE robotelos_agent_turns ADD COLUMN IF NOT EXISTS run_id text NOT NULL DEFAULT '';
