-- A change of facts as a command to a run (ADR 0002; docs/architecture/planner-design.md, replanning).
--
-- A fact that a plan depends on can change while the run is going: the restaurant takes the table
-- back. A trusted source of the application records that as a command, with the fact, what it was and
-- what it is now, and the engine, which owns the progress, decides what the plan has to do about it.
-- A model never writes this command. Its data is structured, so it has a column of its own and the
-- engine does not read words.

ALTER TABLE robotelos_engine_commands ADD COLUMN IF NOT EXISTS payload json NOT NULL DEFAULT '{}';

ALTER TABLE robotelos_engine_commands DROP CONSTRAINT IF EXISTS robotelos_engine_commands_kind_check;
ALTER TABLE robotelos_engine_commands ADD CONSTRAINT robotelos_engine_commands_kind_check
    CHECK (kind IN ('ABANDON', 'APPROVE', 'REJECT', 'REPLAN', 'FACT_CHANGED'));
