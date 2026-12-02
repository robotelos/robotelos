-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A preview runs in dev only, and the database says so.
--
-- A preview is a test build of a draft. The service refuses to deploy one outside dev, but any other
-- writer that skipped the service could still serve it in production, which the rest of the schema
-- (immutable releases, forward-only generations) would never allow. These triggers make the rule
-- a property of the data: neither the stable nor the candidate version of a rollout outside dev may be a
-- preview, and a promotion never carries one.

CREATE OR REPLACE FUNCTION robotelos_agent_rollouts_preview_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.environment_name <> 'dev' AND (
        EXISTS (SELECT 1 FROM agent_versions v WHERE v.id = NEW.agent_version_id AND v.status = 'preview')
        OR (NEW.candidate_version_id IS NOT NULL
            AND EXISTS (SELECT 1 FROM agent_versions v WHERE v.id = NEW.candidate_version_id AND v.status = 'preview'))) THEN
        RAISE EXCEPTION 'a preview runs in dev only: it cannot serve %', NEW.environment_name USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS agent_rollouts_preview_guard ON agent_rollouts;
CREATE TRIGGER agent_rollouts_preview_guard BEFORE INSERT OR UPDATE OF agent_version_id, candidate_version_id, environment_name ON agent_rollouts
    FOR EACH ROW EXECUTE FUNCTION robotelos_agent_rollouts_preview_guard();

CREATE OR REPLACE FUNCTION robotelos_promotion_requests_preview_guard() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM agent_releases r JOIN agent_versions v ON v.id = r.agent_version_id
               WHERE r.id = NEW.release_id AND v.status = 'preview') THEN
        RAISE EXCEPTION 'a preview is never promoted' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS promotion_requests_preview_guard ON promotion_requests;
CREATE TRIGGER promotion_requests_preview_guard BEFORE INSERT ON promotion_requests
    FOR EACH ROW EXECUTE FUNCTION robotelos_promotion_requests_preview_guard();
