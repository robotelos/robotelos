-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The data plane's release store (ADR 0013, decisions 3 to 6). This is the chain of the DATA
-- database. It holds what the data plane needs to start a run without the control database:
--   * compiled_releases: the flat, immutable release as the exact text its digest covers;
--   * active_releases: which release serves an agent in an environment, with a generation.
-- A run pins a release by value (release id and digest) and never references a control
-- plane row. There is no foreign key to, or query of, the control database, and this chain
-- creates no control plane table. The conversation and engine tables are still created by
-- db/migrations and are expected to move here; until then both chains may share an instance.
--
-- Who writes: the distributor, here the fleet agent's activation adapter, as robotelos_release_writer.
-- It adds releases and moves pointers forward and can do nothing else. Who reads: admission
-- (robotelos_app, bound to one account) and the engine (robotelos_engine, across accounts).

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_release_writer') THEN
        BEGIN
            CREATE ROLE robotelos_release_writer NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_app') THEN
        BEGIN
            CREATE ROLE robotelos_app NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_engine') THEN
        BEGIN
            CREATE ROLE robotelos_engine NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
END
$$;

DO $$
BEGIN
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO robotelos_release_writer, robotelos_app, robotelos_engine', current_schema());
END
$$;

CREATE OR REPLACE FUNCTION robotelos_account_id() RETURNS uuid
    LANGUAGE sql STABLE
    AS $$ SELECT NULLIF(current_setting('robotelos.account_id', true), '')::uuid $$;

-- Compiled releases: append only -------------------------------------------------------

CREATE TABLE IF NOT EXISTS compiled_releases (
    account_id uuid NOT NULL,
    release_id uuid NOT NULL,
    digest text NOT NULL,
    schema_version integer NOT NULL,
    -- artifact is the exact canonical text that the digest covers. It holds secret references only.
    artifact text NOT NULL,
    -- agent_id is provenance: a value, not a reference to a control plane row.
    agent_id uuid NOT NULL,
    installed_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT compiled_releases_pkey PRIMARY KEY (account_id, release_id),
    CONSTRAINT compiled_releases_pinned_key UNIQUE (account_id, release_id, digest),
    CONSTRAINT compiled_releases_digest_format CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT compiled_releases_schema_version CHECK (schema_version > 0)
);

-- The database refuses an artifact that does not hash to its digest: a release is pinned by
-- value, so the value must be what it claims to be.
CREATE OR REPLACE FUNCTION compiled_releases_check_digest() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.digest <> 'sha256:' || encode(sha256(convert_to(NEW.artifact, 'UTF8')), 'hex') THEN
        RAISE EXCEPTION 'the release artifact does not hash to its digest %', NEW.digest
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

CREATE OR REPLACE FUNCTION compiled_releases_immutable() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    RAISE EXCEPTION 'a compiled release is immutable' USING ERRCODE = 'object_not_in_prerequisite_state';
END
$$;

DROP TRIGGER IF EXISTS compiled_releases_digest ON compiled_releases;
CREATE TRIGGER compiled_releases_digest BEFORE INSERT ON compiled_releases
    FOR EACH ROW EXECUTE FUNCTION compiled_releases_check_digest();

DROP TRIGGER IF EXISTS compiled_releases_no_change ON compiled_releases;
CREATE TRIGGER compiled_releases_no_change BEFORE UPDATE OR DELETE ON compiled_releases
    FOR EACH ROW EXECUTE FUNCTION compiled_releases_immutable();

DROP TRIGGER IF EXISTS compiled_releases_no_truncate ON compiled_releases;
CREATE TRIGGER compiled_releases_no_truncate BEFORE TRUNCATE ON compiled_releases
    FOR EACH STATEMENT EXECUTE FUNCTION compiled_releases_immutable();

-- Active releases: a pointer that only moves forward ----------------------------------------

CREATE TABLE IF NOT EXISTS active_releases (
    account_id uuid NOT NULL,
    agent_id uuid NOT NULL,
    environment text NOT NULL,
    release_id uuid NOT NULL,
    digest text NOT NULL,
    generation bigint NOT NULL,
    state text NOT NULL DEFAULT 'ACTIVE',
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT active_releases_pkey PRIMARY KEY (account_id, agent_id, environment),
    CONSTRAINT active_releases_environment CHECK (environment IN ('dev', 'stg', 'prod')),
    CONSTRAINT active_releases_generation CHECK (generation > 0),
    CONSTRAINT active_releases_state CHECK (state IN ('ACTIVE', 'REVOKED')),
    -- A pointer names a release that this database holds, with that release's own digest.
    CONSTRAINT active_releases_release_fk FOREIGN KEY (account_id, release_id, digest)
        REFERENCES compiled_releases (account_id, release_id, digest)
);

-- A pointer moves forward only: a higher generation, or the same generation revoked. A reordered
-- or duplicated message from the distributor can therefore never move it back.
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
       AND NEW.release_id = OLD.release_id AND NEW.digest = OLD.digest THEN
        NEW.updated_at = now();
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'a pointer moves forward only (generation % to %)', OLD.generation, NEW.generation
        USING ERRCODE = 'object_not_in_prerequisite_state';
END
$$;

DROP TRIGGER IF EXISTS active_releases_forward ON active_releases;
CREATE TRIGGER active_releases_forward BEFORE UPDATE ON active_releases
    FOR EACH ROW EXECUTE FUNCTION active_releases_forward_only();

-- Tenancy and grants --------------------------------------------------------------------

ALTER TABLE compiled_releases ENABLE ROW LEVEL SECURITY;
ALTER TABLE compiled_releases FORCE ROW LEVEL SECURITY;
ALTER TABLE active_releases ENABLE ROW LEVEL SECURITY;
ALTER TABLE active_releases FORCE ROW LEVEL SECURITY;

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['compiled_releases', 'active_releases'] LOOP
        EXECUTE format('DROP POLICY IF EXISTS writer_all ON %I', t);
        EXECUTE format('CREATE POLICY writer_all ON %I FOR ALL TO robotelos_release_writer USING (true) WITH CHECK (true)', t);
        EXECUTE format('DROP POLICY IF EXISTS engine_read ON %I', t);
        EXECUTE format('CREATE POLICY engine_read ON %I FOR SELECT TO robotelos_engine USING (true)', t);
        EXECUTE format('DROP POLICY IF EXISTS account_read ON %I', t);
        EXECUTE format('CREATE POLICY account_read ON %I FOR SELECT TO robotelos_app USING (account_id = robotelos_account_id())', t);
    END LOOP;
END
$$;

REVOKE ALL ON compiled_releases, active_releases FROM PUBLIC;
GRANT SELECT, INSERT ON compiled_releases TO robotelos_release_writer;
GRANT SELECT, INSERT, UPDATE ON active_releases TO robotelos_release_writer;
GRANT SELECT ON compiled_releases, active_releases TO robotelos_app, robotelos_engine;
