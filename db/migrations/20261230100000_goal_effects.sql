-- Horizon and successor of an achieved goal (ADR 0052 decisions 4 and 5, robotelos/robotelos#835).
--
--   * robotelos_goal_effects: an effect that an achieved goal reached and that the world can undo before a time: a table, a taxi. The
--     engine writes it when the goal is achieved, from the capability's declaration (taskplanner.Lasting) and the step's input and
--     result; the model writes none of it. valid_until is derived by code from a typed time of the step.
--   * An observation of the effect's key before valid_until whose value shows it undone marks the effect undone, records goal.undone on
--     the goal (which stays ACHIEVED) and starts one successor run. After valid_until nothing starts and no model is called.
--   * robotelos_goals.follows_goal_id: the achieved goal a successor follows.

ALTER TABLE robotelos_goals ADD COLUMN IF NOT EXISTS follows_goal_id text REFERENCES robotelos_goals (goal_id);

CREATE TABLE IF NOT EXISTS robotelos_goal_effects (
    account_id text NOT NULL,
    key text NOT NULL CHECK (length(key) BETWEEN 1 AND 200),       -- the observation key of the effect
    goal_id text NOT NULL REFERENCES robotelos_goals (goal_id),
    run_id text NOT NULL,                                          -- the run that reached it; its request is what the successor asks again
    capability text NOT NULL,
    valid_until timestamptz NOT NULL,
    undone_when json NOT NULL,                                     -- the condition on an observed value that says it was undone, as declared
    undone_at timestamptz,
    successor_run_id text,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, key, goal_id),
    CHECK ((undone_at IS NULL) = (successor_run_id IS NULL))
);

CREATE INDEX IF NOT EXISTS robotelos_goal_effects_live ON robotelos_goal_effects (account_id, key) WHERE undone_at IS NULL;

GRANT SELECT, INSERT, UPDATE ON robotelos_goal_effects TO robotelos_engine;
GRANT SELECT ON robotelos_goal_effects TO robotelos_app;

ALTER TABLE robotelos_goal_effects ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_goal_effects FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS engine_all ON robotelos_goal_effects;
CREATE POLICY engine_all ON robotelos_goal_effects FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);
DROP POLICY IF EXISTS account_isolation ON robotelos_goal_effects;
CREATE POLICY account_isolation ON robotelos_goal_effects FOR SELECT TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
