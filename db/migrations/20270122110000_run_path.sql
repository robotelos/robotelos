-- The path by which the person of a run came in, and the broker's read of a run (ADR 0060 decisions 4 and 15,
-- robotelos/robotelos#946).
--
--   * owner_via is the path of the message that started the work: 'direct' for a person with their own sign-in, 'gateway:<credential>'
--     for a person for whom a gateway acts. A round of a standing goal and every run made from another carry the path of the work they
--     come from; the run of an answer carries it only when question and answer came by the same path. NULL: not known, which is never
--     treated as direct. Rows from before this migration stay NULL.
--   * The column says how the work was started. A change, an approval or a resume that came by another path does not show in it: the
--     engine does not compare paths there yet (design-gateway-end-user-identity.md, slice 3).
--   * robotelos_broker is the role that finds the connection of a person for a run. It reads who a run acts for, of the one run set on
--     its transaction (robotelos.run_id), and never what was asked: request and plan are not granted.

ALTER TABLE robotelos_engine_runs ADD COLUMN IF NOT EXISTS owner_via text;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'robotelos_engine_runs_owner_via' AND conrelid = to_regclass('robotelos_engine_runs')) THEN
        ALTER TABLE robotelos_engine_runs ADD CONSTRAINT robotelos_engine_runs_owner_via
            CHECK (owner_via IS NULL OR (owner_via <> '' AND owner_principal IS NOT NULL)) NOT VALID;
        ALTER TABLE robotelos_engine_runs VALIDATE CONSTRAINT robotelos_engine_runs_owner_via;
    END IF;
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

GRANT SELECT (run_id, account_id, status, owner_environment, owner_agent, owner_principal, owner_via) ON robotelos_engine_runs TO robotelos_broker;
DROP POLICY IF EXISTS broker_read ON robotelos_engine_runs;
CREATE POLICY broker_read ON robotelos_engine_runs FOR SELECT TO robotelos_broker
    USING (run_id = NULLIF(current_setting('robotelos.run_id', true), ''));
