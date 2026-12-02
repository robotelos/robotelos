-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The control chain stands on its own (ADR 0013, review R9). The control plane's tables grant to the
-- application role, which the engine chain creates in a database that holds the engine's tables too; in a
-- database that holds only the control plane's, this creates it. Roles are cluster-wide: nothing is
-- created when it exists, and no role has a password.
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_app') THEN
        BEGIN
            CREATE ROLE robotelos_app NOLOGIN NOSUPERUSER NOBYPASSRLS;
        EXCEPTION WHEN duplicate_object OR unique_violation THEN
            NULL; -- another migration created the role first (roles are cluster-wide)
        END;
    END IF;
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO robotelos_app', current_schema());
END
$$;
