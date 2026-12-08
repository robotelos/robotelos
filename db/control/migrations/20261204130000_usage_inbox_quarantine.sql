-- Quarantine of usage rows that the meter or the rating keeps refusing (ADR 0041, plan gap of milestone M2).
--
--   * rejections counts how often a row was refused for a reason a retry cannot cure: the meter rejected the event as invalid,
--     or no multiplier covers its model. A transport failure does not count; the meter being down must never quarantine rows.
--   * A row with ten rejections is quarantined: the forwarder no longer claims it, it stays in the inbox with its last error
--     for an operator, and robotelos.usage.quarantined counts it when it happens.

ALTER TABLE usage_inbox ADD COLUMN IF NOT EXISTS rejections integer NOT NULL DEFAULT 0 CHECK (rejections >= 0);

-- The quarantined rows an operator looks at.
CREATE INDEX IF NOT EXISTS usage_inbox_quarantined ON usage_inbox (received_at) WHERE forwarded_at IS NULL AND rejections >= 10;
