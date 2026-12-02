-- Input obligations (docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md, section 2).
--
-- A question that a task waits on is an obligation of that task, not of the conversation. It has
-- an identity (wait_id), a version, and the people who may answer it. Several tasks of one
-- conversation can wait for their own input at the same time, and each is answered on its own.
--
--   task_key    the node of the plan that waits. The empty key is a question that belongs to no task,
--               the kind that planning asks before a plan is taken; a conversation still has at most
--               one of those open, as before.
--   version     raised when what is asked changes, so that an answer to the earlier question cannot
--               advance the work.
--   responders  the participants who may answer. Empty means any member of the conversation.
--
-- The index keeps its name: a task has at most one open question, and the empty key keeps the
-- old rule for the questions that have no task. An approval still has its own index and its own
-- fingerprint (migration 20261119090000).

ALTER TABLE robotelos_engine_waits ADD COLUMN IF NOT EXISTS task_key text NOT NULL DEFAULT '';
ALTER TABLE robotelos_engine_waits ADD COLUMN IF NOT EXISTS version integer NOT NULL DEFAULT 1;
ALTER TABLE robotelos_engine_waits ADD COLUMN IF NOT EXISTS responders text[] NOT NULL DEFAULT '{}';

ALTER TABLE robotelos_engine_waits DROP CONSTRAINT IF EXISTS robotelos_engine_waits_version_check;
ALTER TABLE robotelos_engine_waits ADD CONSTRAINT robotelos_engine_waits_version_check CHECK (version >= 1);

DROP INDEX IF EXISTS robotelos_engine_waits_one_open_input;
CREATE UNIQUE INDEX IF NOT EXISTS robotelos_engine_waits_one_open_input
    ON robotelos_engine_waits (conversation_id, task_key) WHERE status = 'OPEN' AND kind = 'INPUT';
