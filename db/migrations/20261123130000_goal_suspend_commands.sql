-- The person can ask to wait (SUSPEND) and to go on (RESUME) with the work of a goal. Like an abandonment, the application records the
-- wish as a command and the engine, which owns the progress of the run, applies it: the goal is suspended, the run keeps running (so
-- that a RESUME or an ABANDON can still be applied), and nothing that was never sent is sent until the goal is resumed.

ALTER TABLE robotelos_engine_commands DROP CONSTRAINT IF EXISTS robotelos_engine_commands_kind_check;
ALTER TABLE robotelos_engine_commands ADD CONSTRAINT robotelos_engine_commands_kind_check
    CHECK (kind IN ('ABANDON', 'APPROVE', 'REJECT', 'REPLAN', 'FACT_CHANGED', 'ANSWER', 'CHANGE', 'SUSPEND', 'RESUME'));
