-- Worker access under row level security, and one turn per mentioned agent.
--
-- 1. Worker policies. BYPASSRLS is an attribute of a role, and it is not inherited
--    through membership. A login role that is a member of robotelos_worker is therefore
--    subject to row level security, and before this migration it saw no queued turn
--    and no execution, so nothing was ever claimed. The worker now has explicit
--    policies. They allow exactly what its grants already allow: the turn queue, the
--    execution rows it finishes, the execution events it records and the dispatch
--    outbox it claims. The worker sees those tables across accounts, as before, and
--    still nothing else. The application's own policies name robotelos_app only, so
--    account isolation for the application is unchanged.
--
-- 2. Turn key. A group message can mention several agents, and each of them gets a
--    turn for the same trigger event. The unique key must include the participant,
--    or ON CONFLICT DO NOTHING silently drops all but the first agent's turn.

DROP POLICY IF EXISTS worker_select ON robotelos_agent_turns;
CREATE POLICY worker_select ON robotelos_agent_turns FOR SELECT TO robotelos_worker USING (true);
DROP POLICY IF EXISTS worker_update ON robotelos_agent_turns;
CREATE POLICY worker_update ON robotelos_agent_turns FOR UPDATE TO robotelos_worker USING (true) WITH CHECK (true);

DROP POLICY IF EXISTS worker_select ON robotelos_executions;
CREATE POLICY worker_select ON robotelos_executions FOR SELECT TO robotelos_worker USING (true);
DROP POLICY IF EXISTS worker_update ON robotelos_executions;
CREATE POLICY worker_update ON robotelos_executions FOR UPDATE TO robotelos_worker USING (true) WITH CHECK (true);

DROP POLICY IF EXISTS worker_select ON robotelos_execution_events;
CREATE POLICY worker_select ON robotelos_execution_events FOR SELECT TO robotelos_worker USING (true);
DROP POLICY IF EXISTS worker_insert ON robotelos_execution_events;
CREATE POLICY worker_insert ON robotelos_execution_events FOR INSERT TO robotelos_worker WITH CHECK (true);

DROP POLICY IF EXISTS worker_select ON robotelos_dispatch_outbox;
CREATE POLICY worker_select ON robotelos_dispatch_outbox FOR SELECT TO robotelos_worker USING (true);
DROP POLICY IF EXISTS worker_update ON robotelos_dispatch_outbox;
CREATE POLICY worker_update ON robotelos_dispatch_outbox FOR UPDATE TO robotelos_worker USING (true) WITH CHECK (true);

ALTER TABLE robotelos_agent_turns DROP CONSTRAINT IF EXISTS robotelos_agent_turns_conversation_id_trigger_event_id_kind_key;
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'robotelos_agent_turns'::regclass
          AND conname = 'robotelos_agent_turns_turn_per_participant'
    ) THEN
        ALTER TABLE robotelos_agent_turns
            ADD CONSTRAINT robotelos_agent_turns_turn_per_participant
            UNIQUE (conversation_id, trigger_event_id, kind, participant_id);
    END IF;
END
$$;
