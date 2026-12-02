-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A promotion has the states it can be in (review L1).
--
-- 'requested', 'validating' and 'approved' were allowed and never written: a promotion is created waiting for
-- approval or already applying, and approving it makes it apply. A state that nothing writes is a state the API
-- and the documents would have to explain, so the check no longer allows them.
UPDATE promotion_requests SET state = 'awaiting_approval' WHERE state IN ('requested', 'validating');
UPDATE promotion_requests SET state = 'applying' WHERE state = 'approved';

ALTER TABLE promotion_requests ALTER COLUMN state SET DEFAULT 'awaiting_approval';
ALTER TABLE promotion_requests DROP CONSTRAINT IF EXISTS promotion_requests_state_valid;
ALTER TABLE promotion_requests ADD CONSTRAINT promotion_requests_state_valid CHECK (state IN
    ('awaiting_approval', 'applying', 'succeeded', 'failed', 'rejected', 'cancelled'));

-- The class of fleet that serves an environment (review L2): production is served by prod fleets, the others by
-- nonprod fleets. The query that builds a fleet's snapshot asks the database; the Go code that needs the same answer
-- (deploy.FleetClass) is held to it by a test.
CREATE OR REPLACE FUNCTION fleet_class_of(p_environment text) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
AS $$ SELECT CASE WHEN p_environment = 'prod' THEN 'prod' ELSE 'nonprod' END $$;

GRANT EXECUTE ON FUNCTION fleet_class_of(text) TO robotelos_app, robotelos_control, robotelos_fleet;
