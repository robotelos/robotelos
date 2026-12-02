-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The reconciler is woken when there is something to dispatch (review M8).
--
-- A change reached a fleet only after the reconciler's next tick: a mutation wrote the outbox, and the tick, two
-- seconds by default, found it. One notification per statement that inserts events, delivered when that
-- transaction commits, wakes the reconciler at once; PostgreSQL merges equal notifications, so a burst is
-- one wake-up. A notification is a hint and carries nothing: the reconciler reads the outbox, which stays the
-- truth, and still runs on its tick if a notification is lost.

CREATE OR REPLACE FUNCTION outbox_events_notify() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    PERFORM pg_notify('robotelos_outbox', '');
    RETURN NULL;
END
$$;

DROP TRIGGER IF EXISTS outbox_events_notify ON outbox_events;
CREATE TRIGGER outbox_events_notify AFTER INSERT ON outbox_events
    FOR EACH STATEMENT EXECUTE FUNCTION outbox_events_notify();
