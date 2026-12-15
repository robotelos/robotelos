-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The effective revision of a release and its connections (ADR 0049, part 2, slice S1: schema only).
--
--   * effective_revisions: the canonical revision document, stored once as the exact text its revision hashes
--     ("sha256:" and the hex SHA-256 of the text, as fleet/revision.go builds it). The text is kept as text, not jsonb,
--     so it can be hashed again on read. A row is immutable and names the account it is stored under.
--   * serving_releases gains the revision of each slot and the generation and epoch it was written for. A reader uses
--     a revision only while revision_generation = generation AND revision_epoch = control_epoch: an older writer that
--     moves the pointer without touching these columns leaves them behind, so its pointer has no usable revision. A
--     write may set the stamp only to the position the pointer holds after it, with stored documents of this pointer's
--     releases, agent and environment (serving_releases_revision_guard), so no stamp can wait ahead for a later move.
--   * conversation_releases gains the revision a conversation was pinned with.
--   * effective_revision_marks: the first usable revision of an agent in an environment, set once by the database. It
--     is how a fleet knows, also after a restart, that it stored a revision there (ADR 0049, owner decision 2).
--
-- Every new column is nullable and nothing here is read or written by a binary yet, so this migration runs before the
-- binaries that use it, and every older binary keeps working. Additive and forward-only: no down migration.

-- Revision documents: append only ---------------------------------------------------------

CREATE TABLE IF NOT EXISTS effective_revisions (
    account_id uuid NOT NULL,
    revision text NOT NULL,
    -- document is the exact canonical text that the revision covers. It holds secret references only.
    document text NOT NULL,
    CONSTRAINT effective_revisions_pkey PRIMARY KEY (account_id, revision),
    CONSTRAINT effective_revisions_revision_format CHECK (revision ~ '^sha256:[0-9a-f]{64}$')
);

-- The database refuses a document that does not hash to its revision, or that names another account than the one it
-- is stored under: a revision is pinned by value, so the value must be what it claims to be.
CREATE OR REPLACE FUNCTION effective_revisions_check() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    named uuid;
BEGIN
    IF NEW.revision <> 'sha256:' || encode(sha256(convert_to(NEW.document, 'UTF8')), 'hex') THEN
        RAISE EXCEPTION 'the revision document does not hash to its revision %', NEW.revision
            USING ERRCODE = 'check_violation';
    END IF;
    BEGIN
        named := (NEW.document::jsonb ->> 'account')::uuid;
    EXCEPTION WHEN data_exception THEN
        named := NULL; -- not JSON, or an account that is not an id
    END;
    IF named IS DISTINCT FROM NEW.account_id THEN
        RAISE EXCEPTION 'the revision document % does not name the account it is stored under', NEW.revision
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

CREATE OR REPLACE FUNCTION effective_revisions_immutable() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    RAISE EXCEPTION 'a revision document is immutable' USING ERRCODE = 'object_not_in_prerequisite_state';
END
$$;

DROP TRIGGER IF EXISTS effective_revisions_check ON effective_revisions;
CREATE TRIGGER effective_revisions_check BEFORE INSERT ON effective_revisions
    FOR EACH ROW EXECUTE FUNCTION effective_revisions_check();

DROP TRIGGER IF EXISTS effective_revisions_no_change ON effective_revisions;
CREATE TRIGGER effective_revisions_no_change BEFORE UPDATE OR DELETE ON effective_revisions
    FOR EACH ROW EXECUTE FUNCTION effective_revisions_immutable();

DROP TRIGGER IF EXISTS effective_revisions_no_truncate ON effective_revisions;
CREATE TRIGGER effective_revisions_no_truncate BEFORE TRUNCATE ON effective_revisions
    FOR EACH STATEMENT EXECUTE FUNCTION effective_revisions_immutable();

-- The pointer carries the revision of each slot -----------------------------------------------

ALTER TABLE serving_releases
    ADD COLUMN IF NOT EXISTS effective_revision text,
    ADD COLUMN IF NOT EXISTS candidate_effective_revision text,
    -- The generation and epoch the revisions were written for. A revision is usable only while they equal the
    -- pointer's generation and control_epoch.
    ADD COLUMN IF NOT EXISTS revision_generation bigint,
    ADD COLUMN IF NOT EXISTS revision_epoch uuid;

ALTER TABLE serving_releases DROP CONSTRAINT IF EXISTS serving_releases_effective_revision_fk;
ALTER TABLE serving_releases ADD CONSTRAINT serving_releases_effective_revision_fk
    FOREIGN KEY (account_id, effective_revision) REFERENCES effective_revisions (account_id, revision);
ALTER TABLE serving_releases DROP CONSTRAINT IF EXISTS serving_releases_candidate_effective_revision_fk;
ALTER TABLE serving_releases ADD CONSTRAINT serving_releases_candidate_effective_revision_fk
    FOREIGN KEY (account_id, candidate_effective_revision) REFERENCES effective_revisions (account_id, revision);

-- The forward-only rule, as before, with one more change allowed at the generation a pointer holds: the fill of its
-- revisions. A fill is allowed only on an ACTIVE pointer with an epoch, changes no other column (updated_at is set by
-- this function), happens only while the pointer has no usable revision, writes the stable revision and the candidate
-- revision exactly when there is a candidate, and stamps the pointer's own generation and epoch. A higher generation
-- or a new epoch may replace anything, as before; a revocation leaves the revisions as they are. A new epoch clears a
-- stamp the write leaves as it was, so that a later return to the old epoch at the same generation cannot revive it.
-- What a stamp may say is checked by serving_releases_revision_guard below.
CREATE OR REPLACE FUNCTION serving_releases_forward_only() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    revision_columns constant text[] := ARRAY['effective_revision', 'candidate_effective_revision', 'revision_generation', 'revision_epoch', 'updated_at'];
BEGIN
    IF NEW.account_id <> OLD.account_id OR NEW.agent_id <> OLD.agent_id OR NEW.environment <> OLD.environment THEN
        RAISE EXCEPTION 'a pointer cannot change what it points for' USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    IF NEW.control_epoch IS NOT NULL AND NEW.control_epoch IS DISTINCT FROM OLD.control_epoch THEN
        IF NEW.revision_generation IS NOT DISTINCT FROM OLD.revision_generation
           AND NEW.revision_epoch IS NOT DISTINCT FROM OLD.revision_epoch THEN
            NEW.revision_generation = NULL;
            NEW.revision_epoch = NULL;
        END IF;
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
                AND NEW.candidate_match IS NOT DISTINCT FROM OLD.candidate_match))
       AND NEW.effective_revision IS NOT DISTINCT FROM OLD.effective_revision
       AND NEW.candidate_effective_revision IS NOT DISTINCT FROM OLD.candidate_effective_revision
       AND NEW.revision_generation IS NOT DISTINCT FROM OLD.revision_generation
       AND NEW.revision_epoch IS NOT DISTINCT FROM OLD.revision_epoch THEN
        NEW.updated_at = now();
        RETURN NEW;
    END IF;
    IF NEW.generation = OLD.generation
       AND OLD.state = 'ACTIVE' AND NEW.state = 'ACTIVE'
       AND OLD.control_epoch IS NOT NULL AND NEW.control_epoch = OLD.control_epoch
       AND NEW.release_id = OLD.release_id AND NEW.digest = OLD.digest
       AND NEW.candidate_release_id IS NOT DISTINCT FROM OLD.candidate_release_id
       AND NEW.candidate_digest IS NOT DISTINCT FROM OLD.candidate_digest
       AND NEW.candidate_percent IS NOT DISTINCT FROM OLD.candidate_percent
       AND NEW.candidate_match IS NOT DISTINCT FROM OLD.candidate_match
       -- every other column, also one added later, is unchanged
       AND to_jsonb(NEW) - revision_columns = to_jsonb(OLD) - revision_columns
       -- the pointer has no usable revision yet
       AND (OLD.effective_revision IS NULL
            OR OLD.revision_generation IS DISTINCT FROM OLD.generation
            OR OLD.revision_epoch IS DISTINCT FROM OLD.control_epoch)
       AND NEW.effective_revision IS NOT NULL
       AND (NEW.candidate_effective_revision IS NULL) = (NEW.candidate_release_id IS NULL)
       AND NEW.revision_generation = NEW.generation
       AND NEW.revision_epoch = NEW.control_epoch THEN
        NEW.updated_at = now();
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'a pointer moves forward only (generation % to %)', OLD.generation, NEW.generation
        USING ERRCODE = 'object_not_in_prerequisite_state';
END
$$;

-- What a revision stamp may say, on every insert and update. The trigger fires after serving_releases_forward (BEFORE
-- triggers run by name), so it sees the row as that trigger left it. Every refusal is a check violation (23514).
--   * The stamp pair (revision_generation, revision_epoch) after the write is NULL, the pair the row held (both columns
--     unchanged), or exactly the pointer's own (generation, control_epoch). It is judged as a pair: a stamp ahead of
--     the pointer, or one column of an old stamp next to the new position, would become usable as soon as a writer that
--     does not touch the revision columns moves the pointer there, with another release.
--   * Both stamps are set or both are NULL, and a pointer without an epoch carries none.
--   * A stamp that is set or changed needs a stable revision; a pointer without one carries neither a stamp nor a
--     candidate revision.
--   * A write that sets a stamp names stored documents of this pointer: the stable document names its agent, its
--     environment and its release digest, the candidate document its candidate digest, and the candidate revision is
--     set exactly when there is a candidate. A missing document is refused here, before the foreign key would be.
-- The documents are read with the rights of the writing role (robotelos_release_writer reads every account's); a
-- document the role cannot read counts as missing. Not SECURITY DEFINER; the search_path is fixed.
CREATE OR REPLACE FUNCTION serving_releases_revision_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path FROM CURRENT
    AS $$
DECLARE
    stamped boolean;
    doc jsonb;
BEGIN
    IF (NEW.revision_generation IS NULL) <> (NEW.revision_epoch IS NULL) THEN
        RAISE EXCEPTION 'a revision stamp sets its generation and its epoch together' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.revision_generation IS NOT NULL AND NEW.control_epoch IS NULL THEN
        RAISE EXCEPTION 'a pointer without an epoch carries no revision stamp' USING ERRCODE = 'check_violation';
    END IF;
    -- stamped: this write sets the stamp pair (an insert with one, or an update that changes either column).
    stamped := NEW.revision_generation IS NOT NULL;
    IF stamped AND TG_OP = 'UPDATE' THEN
        stamped := NEW.revision_generation IS DISTINCT FROM OLD.revision_generation
                   OR NEW.revision_epoch IS DISTINCT FROM OLD.revision_epoch;
    END IF;
    IF stamped AND (NEW.revision_generation <> NEW.generation OR NEW.revision_epoch <> NEW.control_epoch) THEN
        RAISE EXCEPTION 'a revision stamp names the position the pointer holds (generation %, epoch %), not generation %, epoch %',
            NEW.generation, NEW.control_epoch, NEW.revision_generation, NEW.revision_epoch
            USING ERRCODE = 'check_violation';
    END IF;
    IF stamped AND NEW.effective_revision IS NULL THEN
        RAISE EXCEPTION 'a revision stamp needs a revision' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.effective_revision IS NULL
       AND (NEW.revision_generation IS NOT NULL OR NEW.candidate_effective_revision IS NOT NULL) THEN
        RAISE EXCEPTION 'a pointer without a revision carries neither a stamp nor a candidate revision'
            USING ERRCODE = 'check_violation';
    END IF;
    IF NOT stamped THEN
        RETURN NEW;
    END IF;
    IF (NEW.candidate_effective_revision IS NULL) <> (NEW.candidate_release_id IS NULL) THEN
        RAISE EXCEPTION 'a stamped pointer carries a candidate revision exactly when it has a candidate'
            USING ERRCODE = 'check_violation';
    END IF;
    SELECT r.document::jsonb INTO doc FROM effective_revisions r
     WHERE r.account_id = NEW.account_id AND r.revision = NEW.effective_revision;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'the revision % is not stored', NEW.effective_revision USING ERRCODE = 'check_violation';
    END IF;
    IF doc ->> 'releaseDigest' IS DISTINCT FROM NEW.digest
       OR doc ->> 'agent' IS DISTINCT FROM NEW.agent_id::text
       OR doc ->> 'environment' IS DISTINCT FROM NEW.environment THEN
        RAISE EXCEPTION 'the revision % is not the revision of this pointer''s release, agent and environment', NEW.effective_revision
            USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.candidate_effective_revision IS NOT NULL THEN
        SELECT r.document::jsonb INTO doc FROM effective_revisions r
         WHERE r.account_id = NEW.account_id AND r.revision = NEW.candidate_effective_revision;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'the candidate revision % is not stored', NEW.candidate_effective_revision
                USING ERRCODE = 'check_violation';
        END IF;
        IF doc ->> 'releaseDigest' IS DISTINCT FROM NEW.candidate_digest
           OR doc ->> 'agent' IS DISTINCT FROM NEW.agent_id::text
           OR doc ->> 'environment' IS DISTINCT FROM NEW.environment THEN
            RAISE EXCEPTION 'the candidate revision % is not the revision of this pointer''s candidate, agent and environment',
                NEW.candidate_effective_revision USING ERRCODE = 'check_violation';
        END IF;
    END IF;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS serving_releases_revision_guard ON serving_releases;
CREATE TRIGGER serving_releases_revision_guard BEFORE INSERT OR UPDATE ON serving_releases
    FOR EACH ROW EXECUTE FUNCTION serving_releases_revision_guard();

-- The conversation pin carries its revision ---------------------------------------------------

ALTER TABLE conversation_releases ADD COLUMN IF NOT EXISTS effective_revision text;

ALTER TABLE conversation_releases DROP CONSTRAINT IF EXISTS conversation_releases_effective_revision_fk;
ALTER TABLE conversation_releases ADD CONSTRAINT conversation_releases_effective_revision_fk
    FOREIGN KEY (account_id, effective_revision) REFERENCES effective_revisions (account_id, revision);

-- Marks: the first usable revision of an agent in an environment, insert only ------------------

CREATE TABLE IF NOT EXISTS effective_revision_marks (
    account_id uuid NOT NULL,
    agent_id uuid NOT NULL,
    environment text NOT NULL,
    first_revision text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT effective_revision_marks_pkey PRIMARY KEY (account_id, agent_id, environment),
    CONSTRAINT effective_revision_marks_environment CHECK (environment IN ('dev', 'stg', 'prod')),
    CONSTRAINT effective_revision_marks_revision_fk FOREIGN KEY (account_id, first_revision)
        REFERENCES effective_revisions (account_id, revision)
);

CREATE OR REPLACE FUNCTION effective_revision_marks_immutable() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    RAISE EXCEPTION 'a revision mark is never changed or removed' USING ERRCODE = 'object_not_in_prerequisite_state';
END
$$;

DROP TRIGGER IF EXISTS effective_revision_marks_no_change ON effective_revision_marks;
CREATE TRIGGER effective_revision_marks_no_change BEFORE UPDATE OR DELETE ON effective_revision_marks
    FOR EACH ROW EXECUTE FUNCTION effective_revision_marks_immutable();

DROP TRIGGER IF EXISTS effective_revision_marks_no_truncate ON effective_revision_marks;
CREATE TRIGGER effective_revision_marks_no_truncate BEFORE TRUNCATE ON effective_revision_marks
    FOR EACH STATEMENT EXECUTE FUNCTION effective_revision_marks_immutable();

-- The database marks a pointer's first usable revision itself, so no writer can forget it. The function runs with the
-- rights of the role that moves the pointer: only robotelos_release_writer may update serving_releases, and it holds
-- INSERT on the marks under its writer_all policy. It is not SECURITY DEFINER; its search_path is fixed.
CREATE OR REPLACE FUNCTION serving_releases_mark_revision() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path FROM CURRENT
    AS $$
BEGIN
    IF NEW.effective_revision IS NOT NULL AND NEW.control_epoch IS NOT NULL
       AND NEW.revision_generation = NEW.generation AND NEW.revision_epoch = NEW.control_epoch THEN
        INSERT INTO effective_revision_marks (account_id, agent_id, environment, first_revision)
        VALUES (NEW.account_id, NEW.agent_id, NEW.environment, NEW.effective_revision)
        ON CONFLICT (account_id, agent_id, environment) DO NOTHING;
    END IF;
    RETURN NULL;
END
$$;

DROP TRIGGER IF EXISTS serving_releases_mark_revision ON serving_releases;
CREATE TRIGGER serving_releases_mark_revision AFTER INSERT OR UPDATE ON serving_releases
    FOR EACH ROW EXECUTE FUNCTION serving_releases_mark_revision();

-- Tenancy and grants --------------------------------------------------------------------

ALTER TABLE effective_revisions ENABLE ROW LEVEL SECURITY;
ALTER TABLE effective_revisions FORCE ROW LEVEL SECURITY;
ALTER TABLE effective_revision_marks ENABLE ROW LEVEL SECURITY;
ALTER TABLE effective_revision_marks FORCE ROW LEVEL SECURITY;

-- The writer works across accounts, as on compiled_releases. Admission and the engine read the revisions of the account
-- set on their transaction only.
DROP POLICY IF EXISTS writer_all ON effective_revisions;
CREATE POLICY writer_all ON effective_revisions FOR ALL TO robotelos_release_writer USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS engine_read ON effective_revisions;
CREATE POLICY engine_read ON effective_revisions FOR SELECT TO robotelos_engine USING (account_id = robotelos_account_id());
DROP POLICY IF EXISTS account_read ON effective_revisions;
CREATE POLICY account_read ON effective_revisions FOR SELECT TO robotelos_app USING (account_id = robotelos_account_id());

-- Only the writer has a policy on the marks; admission and the engine have neither a policy nor a grant.
DROP POLICY IF EXISTS writer_all ON effective_revision_marks;
CREATE POLICY writer_all ON effective_revision_marks FOR ALL TO robotelos_release_writer USING (true) WITH CHECK (true);

REVOKE ALL ON effective_revisions, effective_revision_marks FROM PUBLIC;
GRANT SELECT, INSERT ON effective_revisions TO robotelos_release_writer;
GRANT SELECT ON effective_revisions TO robotelos_app, robotelos_engine;
GRANT SELECT, INSERT ON effective_revision_marks TO robotelos_release_writer;
