-- Several goals in one conversation (docs/architecture/robotelos-agent/DESIGN-MULTI-GOAL.md, layer 1). A question or an approval belongs to
-- the run that asked it, not to the conversation: two requests that are open at the same time each keep their own, and a step key
-- (by_taxi, table) is only unique inside one run.

DROP INDEX IF EXISTS robotelos_engine_waits_one_open_input;
CREATE UNIQUE INDEX IF NOT EXISTS robotelos_engine_waits_one_open_input
    ON robotelos_engine_waits (run_id, task_key) WHERE status = 'OPEN' AND kind = 'INPUT';

DROP INDEX IF EXISTS robotelos_engine_waits_one_open_approval;
CREATE UNIQUE INDEX IF NOT EXISTS robotelos_engine_waits_one_open_approval
    ON robotelos_engine_waits (run_id, node_key) WHERE status = 'OPEN' AND kind = 'APPROVAL';
