-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The fleet's secret revocations (docs/architecture/design-secrets.md, section 3 and slice 3a). A row says that one version of one
-- secret in one environment must never be opened again. The table is a grow-only set: it is insert-only, nobody updates or
-- deletes a row, and a repeat of a revocation (INSERT ... ON CONFLICT DO NOTHING) changes nothing. There is no foreign key to
-- fleet_secret_versions: a revocation can land before its version, and the intake then refuses the version.
--
-- Who writes: the fleet's revoke path, as robotelos_secret_revoker. It can insert and can do nothing else: it has no right on
-- fleet_secret_versions and cannot read back what it wrote. Who reads: the engine (robotelos_engine) and the secret intake
-- (robotelos_secret_intake), the rows of the account set on their transaction (robotelos.account_id) and no other. robotelos_app
-- and PUBLIC have no access. Forward-only: this migration has no down migration.

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_secret_revoker') THEN
        BEGIN
            CREATE ROLE robotelos_secret_revoker NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
END
$$;

DO $$
BEGIN
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO robotelos_secret_revoker', current_schema());
END
$$;

CREATE TABLE IF NOT EXISTS fleet_secret_revocations (
    account_id uuid NOT NULL,
    environment text NOT NULL,
    secret_id text NOT NULL,
    version_id uuid NOT NULL,
    revoked_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT fleet_secret_revocations_pkey PRIMARY KEY (account_id, environment, secret_id, version_id),
    CONSTRAINT fleet_secret_revocations_environment CHECK (environment IN ('dev', 'stg', 'prod')),
    CONSTRAINT fleet_secret_revocations_secret_id CHECK (length(secret_id) BETWEEN 1 AND 255)
);

ALTER TABLE fleet_secret_revocations ENABLE ROW LEVEL SECURITY;
ALTER TABLE fleet_secret_revocations FORCE ROW LEVEL SECURITY;

-- Every policy binds to the account set on the transaction. There is no policy for any other role, no UPDATE and no DELETE policy.
DROP POLICY IF EXISTS revoker_insert ON fleet_secret_revocations;
CREATE POLICY revoker_insert ON fleet_secret_revocations FOR INSERT TO robotelos_secret_revoker
    WITH CHECK (account_id = robotelos_account_id());
DROP POLICY IF EXISTS engine_read ON fleet_secret_revocations;
CREATE POLICY engine_read ON fleet_secret_revocations FOR SELECT TO robotelos_engine
    USING (account_id = robotelos_account_id());
DROP POLICY IF EXISTS intake_read ON fleet_secret_revocations;
CREATE POLICY intake_read ON fleet_secret_revocations FOR SELECT TO robotelos_secret_intake
    USING (account_id = robotelos_account_id());

REVOKE ALL ON fleet_secret_revocations FROM PUBLIC;
GRANT INSERT ON fleet_secret_revocations TO robotelos_secret_revoker;
GRANT SELECT ON fleet_secret_revocations TO robotelos_engine, robotelos_secret_intake;
