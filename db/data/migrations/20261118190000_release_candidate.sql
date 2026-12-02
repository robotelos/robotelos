-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The candidate of an active release (canary and blue/green, slice 1).
--
-- A pointer names the stable release of an agent in an environment and, optionally, a candidate:
-- another release that serves a share (0 to 100 percent) of the conversations that match a
-- selector. The four candidate columns are all set or all empty, the candidate is a release this
-- database holds (pinned by value, like the stable one), it is never the stable release itself,
-- and a revoked pointer has none. The pointer still only moves forward: stable release and
-- candidate change together, in one row, at a higher generation, so a reader can never see the
-- stable release of one activation with the candidate of another.

ALTER TABLE active_releases
    ADD COLUMN IF NOT EXISTS candidate_release_id uuid,
    ADD COLUMN IF NOT EXISTS candidate_digest text,
    ADD COLUMN IF NOT EXISTS candidate_percent smallint,
    -- A label selector over what the server knows about a conversation; empty selects every conversation.
    ADD COLUMN IF NOT EXISTS candidate_match text;

ALTER TABLE active_releases DROP CONSTRAINT IF EXISTS active_releases_candidate_shape;
ALTER TABLE active_releases ADD CONSTRAINT active_releases_candidate_shape CHECK (
    (candidate_release_id IS NULL AND candidate_digest IS NULL AND candidate_percent IS NULL AND candidate_match IS NULL)
    OR (candidate_release_id IS NOT NULL AND candidate_digest IS NOT NULL AND candidate_percent IS NOT NULL AND candidate_match IS NOT NULL
        AND candidate_percent BETWEEN 0 AND 100
        AND char_length(candidate_match) <= 2048
        AND candidate_release_id <> release_id
        AND state = 'ACTIVE'));

ALTER TABLE active_releases DROP CONSTRAINT IF EXISTS active_releases_candidate_fk;
ALTER TABLE active_releases ADD CONSTRAINT active_releases_candidate_fk
    FOREIGN KEY (account_id, candidate_release_id, candidate_digest) REFERENCES compiled_releases (account_id, release_id, digest);

-- The forward-only rule covers the whole row. At the generation a pointer holds, the only change
-- allowed is its revocation (which clears the candidate or leaves the check to refuse it).
CREATE OR REPLACE FUNCTION active_releases_forward_only() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.account_id <> OLD.account_id OR NEW.agent_id <> OLD.agent_id OR NEW.environment <> OLD.environment THEN
        RAISE EXCEPTION 'a pointer cannot change what it points for' USING ERRCODE = 'object_not_in_prerequisite_state';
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
