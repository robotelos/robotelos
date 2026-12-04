-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The fleet's envelope-encrypted secret versions (docs/architecture/design-secrets.md, sections 3 and 4, slice 1).
-- This is the chain of the DATA database. A row is one version of one secret in one environment: the value is
-- encrypted with a random data key (AES-256-GCM, authenticated data = account, environment, secret and version),
-- and the data key is wrapped by a key-encryption key (KEK) of the account that the fleet's KeyProvider names in kek_id
-- and kek_version. The development file provider derives one KEK per account from a single master key (HKDF), so
-- it separates accounts but cannot shred one account; a key per account in a key service can. The database never
-- holds a value or a key in clear.
--
-- Who writes: the fleet's secret intake, as robotelos_secret_intake. It can insert and can do nothing else, not even
-- read back what it wrote. Who reads: the engine, as robotelos_engine, the rows of the account set on its
-- transaction (robotelos.account_id) and no other. robotelos_app and PUBLIC have no access. Slice 1 grants no
-- UPDATE: a state change (revoke) and a rewrap come with their own grants in later slices. Forward-only: this
-- migration has no down migration.

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_secret_intake') THEN
        BEGIN
            CREATE ROLE robotelos_secret_intake NOLOGIN NOSUPERUSER NOBYPASSRLS;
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
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO robotelos_secret_intake, robotelos_engine', current_schema());
END
$$;

CREATE OR REPLACE FUNCTION robotelos_account_id() RETURNS uuid
    LANGUAGE sql STABLE
    AS $$ SELECT NULLIF(current_setting('robotelos.account_id', true), '')::uuid $$;

CREATE TABLE IF NOT EXISTS fleet_secret_versions (
    account_id uuid NOT NULL,
    environment text NOT NULL,
    secret_id text NOT NULL,
    -- version_id is allocated by the control plane and is globally unique, so one id names one version in every fleet.
    -- The primary key would allow one version id under two secrets; the allocator never does that, and this is accepted.
    version_id uuid NOT NULL,
    state text NOT NULL DEFAULT 'ACTIVE',
    -- The envelope format, bound into the authenticated data. Only format 1 exists; a new format changes this check.
    format_version smallint NOT NULL DEFAULT 1,
    wrapped_dek bytea NOT NULL,
    kek_id text NOT NULL,
    kek_version integer NOT NULL,
    nonce bytea NOT NULL,
    ciphertext bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT fleet_secret_versions_pkey PRIMARY KEY (account_id, environment, secret_id, version_id),
    CONSTRAINT fleet_secret_versions_environment CHECK (environment IN ('dev', 'stg', 'prod')),
    CONSTRAINT fleet_secret_versions_secret_id CHECK (length(secret_id) BETWEEN 1 AND 255),
    CONSTRAINT fleet_secret_versions_state CHECK (state IN ('ACTIVE', 'REVOKED')),
    CONSTRAINT fleet_secret_versions_format_version CHECK (format_version = 1),
    CONSTRAINT fleet_secret_versions_kek_version CHECK (kek_version > 0),
    CONSTRAINT fleet_secret_versions_nonce CHECK (length(nonce) = 12)
);

ALTER TABLE fleet_secret_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE fleet_secret_versions FORCE ROW LEVEL SECURITY;

-- Both policies bind to the account set on the transaction. There is no policy for any other role.
DROP POLICY IF EXISTS intake_insert ON fleet_secret_versions;
CREATE POLICY intake_insert ON fleet_secret_versions FOR INSERT TO robotelos_secret_intake
    WITH CHECK (account_id = robotelos_account_id());
DROP POLICY IF EXISTS engine_read ON fleet_secret_versions;
CREATE POLICY engine_read ON fleet_secret_versions FOR SELECT TO robotelos_engine
    USING (account_id = robotelos_account_id());

REVOKE ALL ON fleet_secret_versions FROM PUBLIC;
GRANT INSERT ON fleet_secret_versions TO robotelos_secret_intake;
GRANT SELECT ON fleet_secret_versions TO robotelos_engine;
