-- Usage rows name the environment of the process that made the call (ADR 0041). Rows written before this migration have none.
-- Forward-only and additive: the column defaults to empty, which the control plane shows as "unknown".

ALTER TABLE robotelos_usage_events ADD COLUMN IF NOT EXISTS environment text NOT NULL DEFAULT '';
ALTER TABLE robotelos_usage_events DROP CONSTRAINT IF EXISTS robotelos_usage_events_environment_valid;
ALTER TABLE robotelos_usage_events ADD CONSTRAINT robotelos_usage_events_environment_valid
    CHECK (environment IN ('', 'dev', 'stg', 'prod'));
