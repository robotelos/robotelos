-- Notifications of a message that nobody was connected to read (epic #592, FR-130, QR-042).
--
--   * A destination is where one person may be reached outside the client: a channel (a messaging
--     service, a push service), an address at it, and the person's opt-in. Revoking sets revoked_at;
--     the row is kept as the record of what was agreed. The address is an external identifier and
--     never leaves this table for the event journal.
--   * A notification is the intent to tell one destination about one message. It is stored before
--     anything is sent (state PENDING), and again before each send (DISPATCHING), so a process that
--     dies in the middle leaves a row that says a send may have happened. UNKNOWN is that state once
--     the outcome is not proven: it is resolved by the channel's own evidence, never by sending again
--     without it. The pair (event_id, destination_id) is unique, so a repeated plan stores one intent
--     and the channel is given one stable key.
--   * No column holds the text of the message: a notification names a message and cannot show it.
--
-- The engine role reads and changes both tables for every account. The application role reads the
-- rows of its own account and manages the destinations of its own account.

CREATE TABLE IF NOT EXISTS robotelos_notification_destinations (
    destination_id text PRIMARY KEY,
    account_id text NOT NULL,
    principal_id text NOT NULL,
    channel text NOT NULL CHECK (char_length(channel) BETWEEN 1 AND 40),
    address text NOT NULL CHECK (char_length(address) BETWEEN 1 AND 320),
    opted_in_at timestamptz,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS robotelos_notifications (
    notification_id text PRIMARY KEY,
    account_id text NOT NULL,
    conversation_id text NOT NULL,
    event_id text NOT NULL,
    destination_id text NOT NULL REFERENCES robotelos_notification_destinations (destination_id),
    state text NOT NULL DEFAULT 'PENDING'
        CHECK (state IN ('PENDING', 'DISPATCHING', 'SENT', 'UNKNOWN', 'FAILED', 'SUPPRESSED', 'REFUSED')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    receipt text,
    reason text,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (event_id, destination_id)
);

CREATE INDEX IF NOT EXISTS robotelos_notifications_open ON robotelos_notifications (next_attempt_at)
    WHERE state IN ('PENDING', 'DISPATCHING', 'UNKNOWN');

GRANT SELECT ON robotelos_notification_destinations, robotelos_notifications TO robotelos_engine;
GRANT INSERT ON robotelos_notifications TO robotelos_engine;
GRANT UPDATE (state, attempts, receipt, reason, next_attempt_at, updated_at) ON robotelos_notifications TO robotelos_engine;
GRANT SELECT, INSERT ON robotelos_notification_destinations TO robotelos_app;
GRANT UPDATE (revoked_at) ON robotelos_notification_destinations TO robotelos_app;
GRANT SELECT ON robotelos_notifications TO robotelos_app;

ALTER TABLE robotelos_notification_destinations ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_notification_destinations FORCE ROW LEVEL SECURITY;
ALTER TABLE robotelos_notifications ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_notifications FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS engine_all ON robotelos_notification_destinations;
CREATE POLICY engine_all ON robotelos_notification_destinations FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_isolation ON robotelos_notification_destinations;
CREATE POLICY account_isolation ON robotelos_notification_destinations FOR ALL TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')))
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));

DROP POLICY IF EXISTS engine_all ON robotelos_notifications;
CREATE POLICY engine_all ON robotelos_notifications FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_isolation ON robotelos_notifications;
CREATE POLICY account_isolation ON robotelos_notifications FOR SELECT TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
