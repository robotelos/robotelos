-- Rules of delivery per destination (epic #592, M6). A person's channel may be preferred over another (priority, lower first), may be quiet
-- for a window of the person's day (quiet_from to quiet_until in zone), and may take at most max_per_period notifications in
-- period_seconds. They are set when the destination is registered; the application role cannot change them afterwards (it may only revoke).
-- The decision is made when a notification is claimed, on the database clock: a notification that is not allowed now is held, not dropped.

CREATE OR REPLACE FUNCTION robotelos_valid_zone(z text) RETURNS boolean LANGUAGE sql STABLE AS
$$ SELECT EXISTS (SELECT 1 FROM pg_timezone_names WHERE name = z) $$;

ALTER TABLE robotelos_notification_destinations
    ADD COLUMN IF NOT EXISTS priority integer NOT NULL DEFAULT 0 CHECK (priority >= 0),
    ADD COLUMN IF NOT EXISTS quiet_from time,
    ADD COLUMN IF NOT EXISTS quiet_until time,
    ADD COLUMN IF NOT EXISTS zone text NOT NULL DEFAULT 'UTC',
    ADD COLUMN IF NOT EXISTS max_per_period integer CHECK (max_per_period IS NULL OR max_per_period >= 1),
    ADD COLUMN IF NOT EXISTS period_seconds integer CHECK (period_seconds IS NULL OR period_seconds BETWEEN 1 AND 604800);

-- The pairs and the zone. A CHECK has no IF NOT EXISTS: each is added once. The zone check reads the zones that the server knows now; a zone
-- that a later tzdata drops would fail a restore of such a row, so the zones in use should be stable names.
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'robotelos_destinations_quiet_pair') THEN
        ALTER TABLE robotelos_notification_destinations ADD CONSTRAINT robotelos_destinations_quiet_pair CHECK ((quiet_from IS NULL) = (quiet_until IS NULL));
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'robotelos_destinations_limit_pair') THEN
        ALTER TABLE robotelos_notification_destinations ADD CONSTRAINT robotelos_destinations_limit_pair CHECK ((max_per_period IS NULL) = (period_seconds IS NULL));
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'robotelos_destinations_zone') THEN
        ALTER TABLE robotelos_notification_destinations ADD CONSTRAINT robotelos_destinations_zone CHECK (robotelos_valid_zone(zone));
    END IF;
END $$;

-- When a notification first went to its channel. It never moves again, so that a row that stays UNKNOWN leaves a limit's period like any other.
ALTER TABLE robotelos_notifications ADD COLUMN IF NOT EXISTS dispatched_at timestamptz;
GRANT UPDATE (dispatched_at) ON robotelos_notifications TO robotelos_engine;

-- The notifications that count against a limit.
CREATE INDEX IF NOT EXISTS robotelos_notifications_sent_window ON robotelos_notifications (destination_id, dispatched_at)
    WHERE state IN ('SENT', 'DISPATCHING', 'UNKNOWN');
