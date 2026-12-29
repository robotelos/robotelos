-- Every run, goal and standing goal records its owner (ADR 0065 decision 1, robotelos/robotelos#594, slice 0a): the instance of
-- ADR 0063 that the work belongs to. The account is already on every row; the owner adds the environment, the agent and the verified
-- principal. Nothing reads the owner yet: finding and steering work by owner is the next slice.
--
--   * The name `owner` on runs is taken by the lease holder, so the columns are owner_environment, owner_agent and owner_principal.
--   * A row has all three or none. None: the work was asked without a verified principal, or before principals were recorded. Such
--     work finishes under today's per-conversation rules (ADR 0065 decision 10).
--   * Open rows are filled from the request of the run here. The environment is not in an old request, so the engine fills
--     owner_environment of open rows with the environment it serves when it starts (engine.FillOwners, which also fills rows a gateway of the release before stores meanwhile); until then such a
--     row has a principal and an agent but no environment, which the check allows only for that case.
--   * The limits are the instance table's (ADR 0063).
--   * The check is added NOT VALID and validated after, so the scan of the existing rows does not block writes. No index yet: nothing
--     reads the owner before the next slice, which adds the indexes it uses.

ALTER TABLE robotelos_engine_runs
    ADD COLUMN IF NOT EXISTS owner_environment text,
    ADD COLUMN IF NOT EXISTS owner_agent text,
    ADD COLUMN IF NOT EXISTS owner_principal text;
ALTER TABLE robotelos_goals
    ADD COLUMN IF NOT EXISTS owner_environment text,
    ADD COLUMN IF NOT EXISTS owner_agent text,
    ADD COLUMN IF NOT EXISTS owner_principal text;
ALTER TABLE robotelos_standing_goals
    ADD COLUMN IF NOT EXISTS owner_environment text,
    ADD COLUMN IF NOT EXISTS owner_agent text,
    ADD COLUMN IF NOT EXISTS owner_principal text;

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['robotelos_engine_runs', 'robotelos_goals', 'robotelos_standing_goals'] LOOP
        IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname = t || '_owner' AND conrelid = to_regclass(t)) THEN
            CONTINUE;
        END IF;
        EXECUTE format($f$ALTER TABLE %I ADD CONSTRAINT %I CHECK (
            (owner_principal IS NULL AND owner_agent IS NULL AND owner_environment IS NULL)
            OR (owner_principal IS NOT NULL AND owner_agent IS NOT NULL
                AND char_length(owner_principal) BETWEEN 1 AND 512 AND char_length(owner_agent) BETWEEN 1 AND 256
                AND (owner_environment IS NULL OR char_length(owner_environment) <= 64))) NOT VALID$f$, t, t || '_owner');
        EXECUTE format('ALTER TABLE %I VALIDATE CONSTRAINT %I', t, t || '_owner');
    END LOOP;
END
$$;

-- Open runs: from their request. An empty agent or principal leaves the run without an owner.
UPDATE robotelos_engine_runs
   SET owner_agent = request->>'agent_id', owner_principal = request->'origin'->>'Subject'
 WHERE owner_principal IS NULL AND status IN ('RUNNING', 'PAUSED')
   AND COALESCE(request->>'agent_id', '') <> '' AND COALESCE(request->'origin'->>'Subject', '') <> ''
   AND char_length(request->>'agent_id') <= 256 AND char_length(request->'origin'->>'Subject') <= 512;

-- Open goals: from the run that made them.
UPDATE robotelos_goals g
   SET owner_agent = r.owner_agent, owner_principal = r.owner_principal
  FROM robotelos_engine_runs r
 WHERE r.run_id = 'run_' || substr(g.goal_id, 6) AND r.goal_id = g.goal_id AND r.owner_principal IS NOT NULL AND g.owner_principal IS NULL
   AND g.status IN ('PROPOSED', 'ACTIVE', 'BLOCKED', 'SUSPENDED');

-- Standing goals that are not over: from their request, which holds the origin of the run that made them.
UPDATE robotelos_standing_goals
   SET owner_agent = agent_id, owner_principal = request->'origin'->>'Subject'
 WHERE owner_principal IS NULL AND status IN ('ACTIVE', 'PAUSED')
   AND agent_id <> '' AND char_length(agent_id) <= 256
   AND COALESCE(request->'origin'->>'Subject', '') <> '' AND char_length(request->'origin'->>'Subject') <= 512;
