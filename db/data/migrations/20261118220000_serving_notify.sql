-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A runtime learns that a pointer changed (slice 5b).
--
-- A runtime caches the pointer of an agent in an environment so that admitting a conversation does not read
-- the database every time. It is told when a pointer changes instead of asking: the notification carries the
-- key (account/agent/environment), never a release, so a lost notification costs at most the cache's time to
-- live and a notification can never make a runtime serve anything but what the database holds.

CREATE OR REPLACE FUNCTION serving_releases_notify() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    PERFORM pg_notify('robotelos_serving_releases', NEW.account_id::text || '/' || NEW.agent_id::text || '/' || NEW.environment);
    RETURN NULL;
END
$$;

DROP TRIGGER IF EXISTS serving_releases_notify ON serving_releases;
CREATE TRIGGER serving_releases_notify AFTER INSERT OR UPDATE ON serving_releases
    FOR EACH ROW EXECUTE FUNCTION serving_releases_notify();
