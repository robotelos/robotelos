-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A fleet's revision bump wakes the coordinators that hold a waiting fleet (ADR 0015, decision 2).
--
-- Until now a coordinator found out by reading fleet_revisions every poll interval for every
-- waiting fleet: a transaction per fleet per 200 ms, with nothing happening. The trigger sends
-- one notification, "<fleet id>:<revision>", in the transaction that bumps the revision, so it
-- reaches listeners only if that transaction commits. A notification is a hint: a coordinator
-- that missed one (a dropped connection) still reads the revision on a slow safety interval,
-- and the revision table stays the truth.

CREATE OR REPLACE FUNCTION fleet_revisions_notify() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    PERFORM pg_notify('robotelos_fleet_revision', NEW.fleet_id::text || ':' || NEW.revision::text);
    RETURN NULL;
END
$$;

DROP TRIGGER IF EXISTS fleet_revisions_notify ON fleet_revisions;
CREATE TRIGGER fleet_revisions_notify AFTER INSERT OR UPDATE OF revision ON fleet_revisions
    FOR EACH ROW EXECUTE FUNCTION fleet_revisions_notify();
