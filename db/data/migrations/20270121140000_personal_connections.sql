-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The personal connections of a fleet (ADR 0060 decisions 1, 3 and 6, robotelos/robotelos#946).
--
--   personal_connections           one person's access to one kind of service (for example google.calendar) in one environment. At most
--                                  one is active for a person, environment and kind.
--   personal_credential_versions   the credential of a connection, encrypted as fleet_secret_versions are, in envelope format 2: person and
--                                  connection are part of the authenticated data, so a row that is copied to another person or
--                                  connection does not open. A version is never changed; a new credential is a new version.
--
-- Only robotelos_broker reaches these tables, and only the rows of the account and the person set on its transaction
-- (robotelos.account_id, robotelos.principal). robotelos_engine, robotelos_app, the intake roles and PUBLIC have no access. Nothing is
-- deleted: erasure (ADR 0060 decision 18) comes with its own exception. Forward-only.

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_broker') THEN
        BEGIN
            CREATE ROLE robotelos_broker NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
END
$$;

DO $$
BEGIN
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO robotelos_broker', current_schema());
END
$$;

CREATE OR REPLACE FUNCTION robotelos_principal() RETURNS text
    LANGUAGE sql STABLE
    AS $$ SELECT NULLIF(current_setting('robotelos.principal', true), '') $$;

CREATE TABLE IF NOT EXISTS personal_connections (
    account_id uuid NOT NULL,
    connection_id uuid NOT NULL,
    principal text NOT NULL,
    environment text NOT NULL,
    kind text NOT NULL,
    -- The exact origin the credential may be sent to: scheme, host and port, without a path.
    destination text NOT NULL,
    scopes text[] NOT NULL DEFAULT '{}',
    -- The path by which the person came in when they connected. Only 'direct' is admitted (ADR 0060 decision 15).
    via text NOT NULL,
    state text NOT NULL DEFAULT 'ACTIVE',
    credential_version_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT personal_connections_pkey PRIMARY KEY (account_id, connection_id),
    CONSTRAINT personal_connections_principal_key UNIQUE (account_id, connection_id, principal),
    CONSTRAINT personal_connections_principal CHECK (char_length(principal) BETWEEN 1 AND 512),
    CONSTRAINT personal_connections_environment CHECK (environment IN ('dev', 'stg', 'prod')),
    CONSTRAINT personal_connections_kind CHECK (char_length(kind) BETWEEN 1 AND 128),
    CONSTRAINT personal_connections_destination CHECK (destination ~ '^https://[^/?#@[:space:]]+$' AND char_length(destination) <= 512),
    CONSTRAINT personal_connections_via CHECK (via = 'direct'),
    CONSTRAINT personal_connections_state CHECK (state IN ('ACTIVE', 'REVOKED'))
);

CREATE UNIQUE INDEX IF NOT EXISTS personal_connections_one_active
    ON personal_connections (account_id, principal, environment, kind) WHERE state = 'ACTIVE';

CREATE TABLE IF NOT EXISTS personal_credential_versions (
    account_id uuid NOT NULL,
    connection_id uuid NOT NULL,
    principal text NOT NULL,
    version_id uuid NOT NULL,
    format_version smallint NOT NULL,
    wrapped_dek bytea NOT NULL,
    kek_id text NOT NULL,
    kek_version integer NOT NULL,
    nonce bytea NOT NULL,
    ciphertext bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT personal_credential_versions_pkey PRIMARY KEY (account_id, connection_id, version_id),
    CONSTRAINT personal_credential_versions_connection FOREIGN KEY (account_id, connection_id, principal)
        REFERENCES personal_connections (account_id, connection_id, principal),
    CONSTRAINT personal_credential_versions_format_version CHECK (format_version = 2),
    CONSTRAINT personal_credential_versions_kek_version CHECK (kek_version > 0),
    CONSTRAINT personal_credential_versions_nonce CHECK (length(nonce) = 12)
);

ALTER TABLE personal_connections ENABLE ROW LEVEL SECURITY;
ALTER TABLE personal_connections FORCE ROW LEVEL SECURITY;
ALTER TABLE personal_credential_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE personal_credential_versions FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS broker_principal ON personal_connections;
CREATE POLICY broker_principal ON personal_connections FOR ALL TO robotelos_broker
    USING (account_id = robotelos_account_id() AND principal = robotelos_principal())
    WITH CHECK (account_id = robotelos_account_id() AND principal = robotelos_principal());
DROP POLICY IF EXISTS broker_principal ON personal_credential_versions;
CREATE POLICY broker_principal ON personal_credential_versions FOR ALL TO robotelos_broker
    USING (account_id = robotelos_account_id() AND principal = robotelos_principal())
    WITH CHECK (account_id = robotelos_account_id() AND principal = robotelos_principal());

REVOKE ALL ON personal_connections, personal_credential_versions FROM PUBLIC;
GRANT SELECT, INSERT ON personal_connections, personal_credential_versions TO robotelos_broker;
GRANT UPDATE (state, credential_version_id, updated_at) ON personal_connections TO robotelos_broker;
