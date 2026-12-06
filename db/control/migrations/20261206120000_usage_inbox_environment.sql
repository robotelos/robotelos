-- The usage inbox keeps the environment a fleet reports for each row (ADR 0038). The fleet is already there (fleet_id).
-- Forward-only and additive: rows reported before this migration have none, shown as "unknown".

ALTER TABLE usage_inbox ADD COLUMN IF NOT EXISTS environment text NOT NULL DEFAULT '';
ALTER TABLE usage_inbox DROP CONSTRAINT IF EXISTS usage_inbox_environment_valid;
ALTER TABLE usage_inbox ADD CONSTRAINT usage_inbox_environment_valid CHECK (environment IN ('', 'dev', 'stg', 'prod'));
