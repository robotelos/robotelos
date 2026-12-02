-- A run keeps the W3C trace context of the request that made it (docs/architecture/observability.md).
--
-- The engine works later and perhaps in another process, so its work is a trace of its own that
-- is linked to the request, as an agent turn is (migration 20261113120600). Empty when the request
-- carried none. A W3C traceparent is 55 characters.

ALTER TABLE robotelos_engine_runs ADD COLUMN IF NOT EXISTS traceparent text NOT NULL DEFAULT '';
