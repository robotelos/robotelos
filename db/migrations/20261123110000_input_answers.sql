-- The person's answer to an input obligation (docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md, step D).
--
-- It is a command, like the wish to stop, a yes or a no, or a change of plan: the application records it and the engine decides
-- what it means. The engine checks that the obligation is open, in the version that was answered, not lapsed, and that the
-- responder may answer; it fills the step and records how the command ended.
--
--   subject  the obligation that was answered (robotelos_engine_waits.wait_id)
--   payload  the obligation's version, the responder and the values, as the person gave them

ALTER TABLE robotelos_engine_commands DROP CONSTRAINT IF EXISTS robotelos_engine_commands_kind_check;
ALTER TABLE robotelos_engine_commands ADD CONSTRAINT robotelos_engine_commands_kind_check
    CHECK (kind IN ('ABANDON', 'APPROVE', 'REJECT', 'REPLAN', 'FACT_CHANGED', 'ANSWER'));
