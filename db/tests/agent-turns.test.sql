-- pgTAP: the agent turn queue (migration 20261113120300).

BEGIN;

SELECT plan(11);

SELECT has_table('robotelos_agent_turns');
SELECT col_is_pk('robotelos_agent_turns', ARRAY['conversation_id', 'turn_id'], 'the key contains the distribution column, so the table can be sharded by conversation (ADR 0003)');
SELECT col_is_unique('robotelos_agent_turns', ARRAY['conversation_id', 'trigger_event_id', 'kind', 'participant_id'], 'one turn per cause and agent: a retried command cannot queue the work twice, and each mentioned agent gets its own turn');
SELECT col_type_is('robotelos_agent_turns', 'lease_until', 'timestamp with time zone', 'the lease is a timestamp the database clock compares');
SELECT matches(
  (SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'robotelos_agent_turns_claim_idx'),
  'WHERE \(status = ANY \(ARRAY\[''ENQUEUED''::text, ''CLAIMED''::text\]\)\)',
  'the claim index covers only turns that can still be claimed'
);

INSERT INTO robotelos_conversations (conversation_id, account_id) VALUES ('c1', 'a1');

SELECT lives_ok(
  $$ INSERT INTO robotelos_agent_turns (turn_id, account_id, conversation_id, kind, participant_id, agent_id, trigger_event_id, history_up_to)
     VALUES ('t1', 'a1', 'c1', 'reply', 'par_agent', 'mock', 'e1', 3) $$,
  'a turn can be queued'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_agent_turns (turn_id, account_id, conversation_id, kind, participant_id, agent_id, trigger_event_id, history_up_to)
     VALUES ('t2', 'a1', 'c1', 'reply', 'par_agent', 'mock', 'e1', 3) $$,
  '23505', NULL,
  'the same cause and kind cannot be queued twice'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_agent_turns (turn_id, account_id, conversation_id, kind, participant_id, agent_id, trigger_event_id, history_up_to)
     VALUES ('t3', 'a1', 'c1', 'resume', 'par_agent', 'mock', 'e1', 3) $$,
  'a resume turn for the same cause is a different turn'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_agent_turns (turn_id, account_id, conversation_id, kind, participant_id, agent_id, trigger_event_id, history_up_to)
     VALUES ('t4', 'a1', 'c1', 'cancel', 'par_agent', 'mock', 'e2', 3) $$,
  '23514', NULL,
  'a turn kind outside the known set is refused'
);
SELECT throws_ok(
  $$ UPDATE robotelos_agent_turns SET status = 'LOST' WHERE turn_id = 't1' $$,
  '23514', NULL,
  'a turn status outside the known set is refused'
);
SELECT is(
  (SELECT status FROM robotelos_agent_turns WHERE turn_id = 't1'),
  'ENQUEUED',
  'a new turn starts as ENQUEUED'
);

SELECT * FROM finish();

ROLLBACK;
