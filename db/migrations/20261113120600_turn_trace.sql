-- The trace context of the command that queued an agent turn, so the worker's
-- trace can link back to it (observability, docs/architecture/observability.md).
-- Empty when the command carried none. A W3C traceparent is 55 characters.

ALTER TABLE robotelos_agent_turns ADD COLUMN IF NOT EXISTS traceparent text NOT NULL DEFAULT '';
