-- Every goal reaches its owner's own conversation as a state event (ADR 0064 decisions 1 and 5, robotelos/robotelos#594 slice 1).
--
--   * robotelos_goal_marks holds one row per owner. A change of a run, a goal, a standing goal, a step, a question or a command raises
--     its version; a publisher publishes what the owner has and records the version it published. A row with published < version is what
--     is still to tell, so nothing is lost with a process.
--   * The triggers are deferred to the commit: the lock of the owner's row is taken last, after the rows the transaction changed, so two
--     transactions of one owner cannot wait for each other. They are the one place that marks, so no new writer can forget it.
--   * robotelos_goal_handles holds the random name under which a client knows a goal or a question. It grants nothing and cannot be
--     turned back into an internal id.

CREATE TABLE IF NOT EXISTS robotelos_goal_marks (
    account_id  text        NOT NULL,
    environment text        NOT NULL,
    agent_id    text        NOT NULL,
    principal   text        NOT NULL,
    version     bigint      NOT NULL DEFAULT 1,
    published   bigint      NOT NULL DEFAULT 0,
    changed_at  timestamptz NOT NULL DEFAULT now(), -- since when there is something to tell
    touched_at  timestamptz NOT NULL DEFAULT clock_timestamp(), -- the latest change
    retry_at    timestamptz,
    CONSTRAINT robotelos_goal_marks_pkey PRIMARY KEY (account_id, environment, agent_id, principal)
);
CREATE INDEX IF NOT EXISTS robotelos_goal_marks_due ON robotelos_goal_marks (changed_at) WHERE published < version;

CREATE TABLE IF NOT EXISTS robotelos_goal_handles (
    account_id  text        NOT NULL,
    environment text        NOT NULL,
    agent_id    text        NOT NULL,
    principal   text        NOT NULL,
    kind        text        NOT NULL,
    internal_key text       NOT NULL,
    handle      text        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT robotelos_goal_handles_pkey PRIMARY KEY (account_id, environment, agent_id, principal, kind, internal_key),
    CONSTRAINT robotelos_goal_handles_handle UNIQUE (handle),
    CONSTRAINT robotelos_goal_handles_kind CHECK (kind IN ('work', 'standing', 'question'))
);

GRANT SELECT, INSERT, UPDATE ON robotelos_goal_marks TO robotelos_app, robotelos_engine;
GRANT SELECT, INSERT ON robotelos_goal_handles TO robotelos_engine;
GRANT SELECT ON robotelos_assistant_instances TO robotelos_engine;

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['robotelos_goal_marks', 'robotelos_goal_handles'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('DROP POLICY IF EXISTS engine_all ON %I', t);
        EXECUTE format('CREATE POLICY engine_all ON %I FOR ALL TO robotelos_engine USING (true) WITH CHECK (true)', t);
    END LOOP;
END
$$;

DROP POLICY IF EXISTS account_isolation ON robotelos_goal_marks;
CREATE POLICY account_isolation ON robotelos_goal_marks FOR ALL TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')))
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
DROP POLICY IF EXISTS engine_read ON robotelos_assistant_instances;
CREATE POLICY engine_read ON robotelos_assistant_instances FOR SELECT TO robotelos_engine USING (true);

-- The retention role moves a primary conversation to its successor segment and records stops for an erasure (20270122100000), and so
-- marks too: for a command the trigger reads the run's owner as that role.
GRANT SELECT, INSERT, UPDATE ON robotelos_goal_marks TO robotelos_retention;
DROP POLICY IF EXISTS retention_all ON robotelos_goal_marks;
CREATE POLICY retention_all ON robotelos_goal_marks FOR ALL TO robotelos_retention USING (true) WITH CHECK (true);
GRANT SELECT (run_id, account_id, owner_environment, owner_agent, owner_principal) ON robotelos_engine_runs TO robotelos_retention;

-- The argument names where the owner is: on the instance row ('instance'), on the row ('row'), on the row's run ('run') or on its standing goal ('standing').
CREATE OR REPLACE FUNCTION robotelos_mark_goals() RETURNS trigger
    LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    a text;
    e text;
    g text;
    p text;
BEGIN
    IF TG_ARGV[0] = 'instance' THEN
        a := NEW.account_id; e := NEW.environment; g := NEW.agent_id; p := NEW.principal;
    ELSIF TG_ARGV[0] = 'row' THEN
        a := NEW.account_id; e := NEW.owner_environment; g := NEW.owner_agent; p := NEW.owner_principal;
    ELSIF TG_ARGV[0] = 'run' THEN
        SELECT account_id, owner_environment, owner_agent, owner_principal INTO a, e, g, p
          FROM robotelos_engine_runs WHERE run_id = NEW.run_id;
    ELSE
        SELECT account_id, owner_environment, owner_agent, owner_principal INTO a, e, g, p
          FROM robotelos_standing_goals WHERE standing_id = NEW.standing_id;
    END IF;
    IF p IS NULL OR e IS NULL THEN
        RETURN NULL; -- work from before owners, or not yet given its environment
    END IF;
    INSERT INTO robotelos_goal_marks AS m (account_id, environment, agent_id, principal) VALUES (a, e, g, p)
    ON CONFLICT (account_id, environment, agent_id, principal) DO UPDATE
        SET version = m.version + 1, retry_at = NULL, touched_at = clock_timestamp(),
            changed_at = CASE WHEN m.published < m.version THEN m.changed_at ELSE now() END;
    RETURN NULL;
END
$$;

DO $$
DECLARE
    d record;
BEGIN
    FOR d IN SELECT * FROM (VALUES
        ('robotelos_engine_runs', 'INSERT OR UPDATE OF status, plan, plan_revision, goal_id, request, revisable, owner_environment, owner_principal', 'row'),
        ('robotelos_goals', 'INSERT OR UPDATE', 'row'),
        ('robotelos_standing_goals', 'INSERT OR UPDATE', 'row'),
        ('robotelos_engine_operations', 'INSERT OR UPDATE OF state', 'run'),
        ('robotelos_engine_waits', 'INSERT OR UPDATE OF status, payload', 'run'),
        ('robotelos_engine_commands', 'INSERT OR UPDATE OF status', 'run'),
        ('robotelos_standing_slots', 'INSERT OR UPDATE', 'standing'),
        -- A new or moved primary conversation is told what there is.
        ('robotelos_assistant_instances', 'INSERT OR UPDATE', 'instance')
    ) AS t (name, events, owner) LOOP
        EXECUTE format('DROP TRIGGER IF EXISTS robotelos_mark_goals ON %I', d.name);
        EXECUTE format('CREATE CONSTRAINT TRIGGER robotelos_mark_goals AFTER %s ON %I DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION robotelos_mark_goals(%L)',
            d.events, d.name, d.owner);
    END LOOP;
END
$$;

-- The goals that are open now are told once.
INSERT INTO robotelos_goal_marks (account_id, environment, agent_id, principal)
SELECT DISTINCT account_id, owner_environment, owner_agent, owner_principal FROM robotelos_engine_runs
 WHERE status IN ('RUNNING', 'PAUSED') AND owner_principal IS NOT NULL AND owner_environment IS NOT NULL
 UNION
SELECT DISTINCT account_id, owner_environment, owner_agent, owner_principal FROM robotelos_standing_goals
 WHERE status IN ('ACTIVE', 'PAUSED') AND owner_principal IS NOT NULL AND owner_environment IS NOT NULL
ON CONFLICT DO NOTHING;
