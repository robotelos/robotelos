-- Approvals (ADR 0002; docs/architecture/goal-planner-behavior-plan.md, slice 4).
--
-- Some steps of a plan may not be sent without the person's yes. The run asks, the person
-- answers in the conversation, and the run goes on or does not. An approval is a wait of the run
-- that does not end the run (a question does): the run stays where it is, and nothing of the step
-- is sent until the engine has seen the yes.
--
--   node_key     the node of the behavior tree that waits for it.
--   fingerprint  what the yes is for: this step, with this input, of this plan, against this
--                version of the capability. A yes for another fingerprint is no yes.
--
-- The person's yes or no is a command, like the wish to stop: the application records it, the
-- engine decides what it means (it checks that the approval is open, belongs to the conversation
-- and still fits the step) and records how it ended.

ALTER TABLE robotelos_engine_waits DROP CONSTRAINT IF EXISTS robotelos_engine_waits_kind_check;
ALTER TABLE robotelos_engine_waits ADD CONSTRAINT robotelos_engine_waits_kind_check CHECK (kind IN ('INPUT', 'APPROVAL'));

ALTER TABLE robotelos_engine_waits DROP CONSTRAINT IF EXISTS robotelos_engine_waits_status_check;
ALTER TABLE robotelos_engine_waits ADD CONSTRAINT robotelos_engine_waits_status_check
    CHECK (status IN ('OPEN', 'RESOLVED', 'EXPIRED', 'CANCELLED', 'SUPERSEDED'));

ALTER TABLE robotelos_engine_waits ADD COLUMN IF NOT EXISTS node_key text NOT NULL DEFAULT '';
ALTER TABLE robotelos_engine_waits ADD COLUMN IF NOT EXISTS fingerprint text NOT NULL DEFAULT '';

-- A conversation has one approval open at a time, as it asks one question at a time.
CREATE UNIQUE INDEX IF NOT EXISTS robotelos_engine_waits_one_open_approval
    ON robotelos_engine_waits (conversation_id) WHERE status = 'OPEN' AND kind = 'APPROVAL';

ALTER TABLE robotelos_engine_commands DROP CONSTRAINT IF EXISTS robotelos_engine_commands_kind_check;
ALTER TABLE robotelos_engine_commands ADD CONSTRAINT robotelos_engine_commands_kind_check CHECK (kind IN ('ABANDON', 'APPROVE', 'REJECT'));

-- What a command is about: the approval that the person answered.
ALTER TABLE robotelos_engine_commands ADD COLUMN IF NOT EXISTS subject text NOT NULL DEFAULT '';
