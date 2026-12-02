-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A pointer remembers the epoch of the control plane that wrote it (R6). Generations are compared only
-- within one epoch: when the control database is restored and its epoch rotated, the pointer takes the
-- generation it is given even if it is lower, because the numbers before and after a restore mean
-- different things. Within an epoch the rule is unchanged: forward only.

ALTER TABLE serving_releases ADD COLUMN IF NOT EXISTS control_epoch uuid;

CREATE OR REPLACE FUNCTION serving_releases_forward_only() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.account_id <> OLD.account_id OR NEW.agent_id <> OLD.agent_id OR NEW.environment <> OLD.environment THEN
        RAISE EXCEPTION 'a pointer cannot change what it points for' USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    IF NEW.control_epoch IS NOT NULL AND NEW.control_epoch IS DISTINCT FROM OLD.control_epoch THEN
        NEW.updated_at = now();
        RETURN NEW;
    END IF;
    IF NEW.generation > OLD.generation THEN
        NEW.updated_at = now();
        RETURN NEW;
    END IF;
    IF NEW.generation = OLD.generation AND OLD.state = 'ACTIVE' AND NEW.state = 'REVOKED'
       AND NEW.release_id = OLD.release_id AND NEW.digest = OLD.digest
       AND (NEW.candidate_release_id IS NULL
            OR (NEW.candidate_release_id IS NOT DISTINCT FROM OLD.candidate_release_id
                AND NEW.candidate_digest IS NOT DISTINCT FROM OLD.candidate_digest
                AND NEW.candidate_percent IS NOT DISTINCT FROM OLD.candidate_percent
                AND NEW.candidate_match IS NOT DISTINCT FROM OLD.candidate_match)) THEN
        NEW.updated_at = now();
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'a pointer moves forward only (generation % to %)', OLD.generation, NEW.generation
        USING ERRCODE = 'object_not_in_prerequisite_state';
END
$$;
