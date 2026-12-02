-- Goals, facts and the durable engine core (ADR 0002; docs/architecture/goal-planner-behavior-plan.md).
--
--   robotelos_goals / robotelos_goal_events   a Goal and its append-only events.
--   robotelos_facts                        the latest qualified value of a fact in a scope.
--   robotelos_engine_runs                  one run: the engine owns its progress. A claim
--                                       takes a fence epoch and a lease; a decision commits
--                                       only if (epoch, progress_version, fact_seq) are
--                                       unchanged since it was computed.
--   robotelos_engine_operations            the Operation ledger. An Operation is committed in
--                                       state AUTHORIZED before anything is sent, so the
--                                       intent survives a crash; an ambiguous outcome is
--                                       UNKNOWN and is resolved by evidence.
--
-- The engine works across accounts as robotelos_engine. BYPASSRLS is not inherited through
-- role membership, so it has explicit policies, limited by its grants. The application
-- role may only submit and read runs of its own account.
--
-- The names carry the engine_ prefix because the earlier execution scaffold already owns
-- robotelos_executions and robotelos_dispatch_outbox; those are dispositioned separately.

DO $$
BEGIN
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
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO robotelos_engine', current_schema());
END
$$;

CREATE TABLE IF NOT EXISTS robotelos_goals (
    goal_id text PRIMARY KEY,
    account_id text NOT NULL,
    conversation_id text NOT NULL,
    objective text NOT NULL,
    criteria json NOT NULL,
    status text NOT NULL CHECK (status IN
        ('PROPOSED', 'ACTIVE', 'BLOCKED', 'SUSPENDED', 'ACHIEVED', 'FAILED', 'ABANDONED', 'MERGED')),
    revision bigint NOT NULL CHECK (revision > 0),
    definition_revision bigint NOT NULL CHECK (definition_revision > 0 AND definition_revision <= revision),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS robotelos_goal_events (
    goal_id text NOT NULL REFERENCES robotelos_goals (goal_id),
    seq bigint NOT NULL,
    account_id text NOT NULL,
    type text NOT NULL,
    data json NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (goal_id, seq)
);

CREATE TABLE IF NOT EXISTS robotelos_facts (
    account_id text NOT NULL,
    scope_kind text NOT NULL CHECK (scope_kind IN ('account', 'principal', 'goal', 'task', 'resource', 'interaction')),
    scope_id text NOT NULL,
    key text NOT NULL,
    value json NOT NULL,
    source text NOT NULL,           -- the operation that produced it, as run_id/op_key
    recorded_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, scope_kind, scope_id, key)
);

CREATE TABLE IF NOT EXISTS robotelos_engine_runs (
    run_id text PRIMARY KEY,
    account_id text NOT NULL,
    conversation_id text NOT NULL,
    request json NOT NULL,          -- what was asked: text, trigger event, agent
    goal_id text REFERENCES robotelos_goals (goal_id),
    plan json,                      -- the admitted, compiled PlanRevision
    status text NOT NULL DEFAULT 'RUNNING' CHECK (status IN ('RUNNING', 'COMPLETED', 'PAUSED')),
    pause_reason text NOT NULL DEFAULT '',
    epoch bigint NOT NULL DEFAULT 0,
    owner text NOT NULL DEFAULT '',
    lease_until timestamptz,        -- judged by the database clock
    progress_version bigint NOT NULL DEFAULT 0,
    fact_seq bigint NOT NULL DEFAULT 0,
    wake_at timestamptz,            -- null: nothing to do until a fact arrives
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
) WITH (fillfactor = 70);

-- The claim reads only runs that have something to do.
CREATE INDEX IF NOT EXISTS robotelos_engine_runs_claim_idx
    ON robotelos_engine_runs (wake_at) WHERE status = 'RUNNING' AND wake_at IS NOT NULL;

CREATE TABLE IF NOT EXISTS robotelos_engine_operations (
    run_id text NOT NULL REFERENCES robotelos_engine_runs (run_id),
    op_key text NOT NULL,           -- m<k> for a model call, c/<plan>/<step> for a capability, r/... for a report
    account_id text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('model', 'capability')),
    capability text NOT NULL,
    input json NOT NULL,
    requested_digest text NOT NULL, -- what was asked; the replay match
    idempotency_key text NOT NULL,  -- sent to the provider on every attempt
    state text NOT NULL CHECK (state IN ('AUTHORIZED', 'DISPATCHING', 'SUCCEEDED', 'FAILED', 'UNKNOWN')),
    attempt integer NOT NULL DEFAULT 0,
    dispatch_epoch bigint NOT NULL DEFAULT 0, -- the epoch that last dispatched it
    result json,
    result_digest text,
    error text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (run_id, op_key)
);

-- What each role may do -------------------------------------------------------

GRANT SELECT, INSERT, UPDATE ON robotelos_goals, robotelos_facts, robotelos_engine_runs, robotelos_engine_operations TO robotelos_engine;
GRANT SELECT, INSERT ON robotelos_goal_events TO robotelos_engine;
GRANT SELECT, INSERT ON robotelos_engine_runs TO robotelos_app;

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['robotelos_goals', 'robotelos_goal_events', 'robotelos_facts', 'robotelos_engine_runs', 'robotelos_engine_operations']
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('DROP POLICY IF EXISTS engine_all ON %I', t);
        EXECUTE format('CREATE POLICY engine_all ON %I FOR ALL TO robotelos_engine USING (true) WITH CHECK (true)', t);
    END LOOP;
END
$$;

-- The application submits and reads runs of its own account only.
DROP POLICY IF EXISTS account_isolation ON robotelos_engine_runs;
CREATE POLICY account_isolation ON robotelos_engine_runs FOR ALL TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')))
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
