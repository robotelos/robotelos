-- Revising the plan of a run in the middle of the run (ADR 0002; docs/architecture/goal-planner-behavior-plan.md,
-- slice 4).
--
-- A person can change what is being worked on while the run is going ("forget the taxi, I will walk"). The
-- plan is then revised: what took effect stays, what was not started goes, and what is new is added. The
-- Goal stays the same Goal. The plan that was replaced is kept, so that it can be read later; the run
-- follows the newest one (runs.plan) and counts the revisions (plan_revision).
--
-- The wish itself is a command, like the wish to stop: the application records it, the engine decides.

ALTER TABLE robotelos_engine_runs ADD COLUMN IF NOT EXISTS plan_revision integer NOT NULL DEFAULT 1;

CREATE TABLE IF NOT EXISTS robotelos_engine_plan_revisions (
    run_id text NOT NULL REFERENCES robotelos_engine_runs (run_id),
    revision integer NOT NULL CHECK (revision >= 1),
    account_id text NOT NULL,
    plan json NOT NULL,
    reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (run_id, revision)
);

GRANT SELECT, INSERT ON robotelos_engine_plan_revisions TO robotelos_engine;

ALTER TABLE robotelos_engine_plan_revisions ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_engine_plan_revisions FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS engine_all ON robotelos_engine_plan_revisions;
CREATE POLICY engine_all ON robotelos_engine_plan_revisions FOR ALL TO robotelos_engine USING (true) WITH CHECK (true);

ALTER TABLE robotelos_engine_commands DROP CONSTRAINT IF EXISTS robotelos_engine_commands_kind_check;
ALTER TABLE robotelos_engine_commands ADD CONSTRAINT robotelos_engine_commands_kind_check
    CHECK (kind IN ('ABANDON', 'APPROVE', 'REJECT', 'REPLAN'));
