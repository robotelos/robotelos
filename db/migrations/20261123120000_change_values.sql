-- The person's change of values of a plan that has not started (docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md).
--
-- Found by the edge cases against a real model: a person who says "the taxi at 18:15" while the assistant waits for the number of people
-- changes a value of the plan and answers nothing. It is a command, like an answer or a wish to stop: the application records it and the
-- engine decides whether the steps it names have started, whether the values pass the capability's contract, and how it ended.
--
--   payload  {"changes": {"step.field": value, ...}}

ALTER TABLE robotelos_engine_commands DROP CONSTRAINT IF EXISTS robotelos_engine_commands_kind_check;
ALTER TABLE robotelos_engine_commands ADD CONSTRAINT robotelos_engine_commands_kind_check
    CHECK (kind IN ('ABANDON', 'APPROVE', 'REJECT', 'REPLAN', 'FACT_CHANGED', 'ANSWER', 'CHANGE'));
