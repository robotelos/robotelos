-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The release a conversation runs (canary and blue/green, slice 2).
--
-- When an environment serves a stable release and a candidate, the release of a new conversation
-- is chosen once. This table is that choice. A row is written once and never changes, so a
-- conversation keeps its release when the pointer moves, is rolled back or is revoked. The
-- release is pinned by value (id and digest) to a stored compiled release. The data plane
-- (robotelos_app, one account at a time) writes and reads it; the engine role reads across accounts.

CREATE TABLE IF NOT EXISTS conversation_releases (
    account_id uuid NOT NULL,
    conversation_id text NOT NULL,
    agent_id uuid NOT NULL,
    environment text NOT NULL,
    release_id uuid NOT NULL,
    digest text NOT NULL,
    -- generation of the pointer when the choice was made.
    generation bigint NOT NULL,
    variant text NOT NULL,
    pinned_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT conversation_releases_pkey PRIMARY KEY (account_id, conversation_id, agent_id, environment),
    CONSTRAINT conversation_releases_variant CHECK (variant IN ('stable', 'candidate')),
    CONSTRAINT conversation_releases_id CHECK (char_length(conversation_id) BETWEEN 1 AND 256),
    CONSTRAINT conversation_releases_generation CHECK (generation >= 0),
    CONSTRAINT conversation_releases_release_fk FOREIGN KEY (account_id, release_id, digest)
        REFERENCES compiled_releases (account_id, release_id, digest)
);

CREATE OR REPLACE FUNCTION conversation_releases_immutable() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    RAISE EXCEPTION 'the release of a conversation does not change' USING ERRCODE = 'object_not_in_prerequisite_state';
END
$$;

DROP TRIGGER IF EXISTS conversation_releases_no_update ON conversation_releases;
CREATE TRIGGER conversation_releases_no_update BEFORE UPDATE ON conversation_releases
    FOR EACH ROW EXECUTE FUNCTION conversation_releases_immutable();

ALTER TABLE conversation_releases ENABLE ROW LEVEL SECURITY;
ALTER TABLE conversation_releases FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS account_all ON conversation_releases;
CREATE POLICY account_all ON conversation_releases FOR ALL TO robotelos_app
    USING (account_id = robotelos_account_id()) WITH CHECK (account_id = robotelos_account_id());
DROP POLICY IF EXISTS engine_read ON conversation_releases;
CREATE POLICY engine_read ON conversation_releases FOR SELECT TO robotelos_engine USING (true);

REVOKE ALL ON conversation_releases FROM PUBLIC;
GRANT SELECT, INSERT ON conversation_releases TO robotelos_app;
GRANT SELECT ON conversation_releases TO robotelos_engine;
