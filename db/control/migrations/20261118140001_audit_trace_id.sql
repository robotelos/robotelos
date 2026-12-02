-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Every audit entry names the trace of the request that caused it, so that "who changed this, and
-- what else happened in that request" is one lookup in the trace backend. The column is empty when
-- the request was not part of a trace.
ALTER TABLE audit_events ADD COLUMN IF NOT EXISTS trace_id text;
CREATE INDEX IF NOT EXISTS idx_audit_events_trace ON audit_events (trace_id) WHERE trace_id IS NOT NULL;
