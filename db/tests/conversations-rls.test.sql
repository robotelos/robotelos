-- pgTAP: tenant separation by row level security (migration 20261113120200).
--
-- What these tests pin down, as the application role would experience it:
--   * the policies exist and are forced on every table that carries an account,
--   * a connection sees only the rows of the account it is working for, sees
--     nothing when it names no account (fail closed), and cannot write another
--     account's rows,
--   * the journal and the receipts are append-only for the application,
--   * the worker role reaches the queue, the executions and the dispatch outbox across
--     accounts through its policies (it has no BYPASSRLS since migration 20261213121804)
--     and nothing else.

BEGIN;

SELECT plan(26);

-- The roles ------------------------------------------------------------------

SELECT has_role('robotelos_app');
SELECT has_role('robotelos_worker');
SELECT is((SELECT rolbypassrls FROM pg_roles WHERE rolname = 'robotelos_app'), false, 'the application role does not bypass row level security');
SELECT is((SELECT rolbypassrls FROM pg_roles WHERE rolname = 'robotelos_worker'), false, 'the worker role does not bypass row level security');
SELECT is((SELECT rolsuper FROM pg_roles WHERE rolname IN ('robotelos_app') ), false, 'the application role is not a superuser');

-- The policies exist, and nothing slipped through ----------------------------

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname IN ('robotelos_conversations', 'robotelos_conversation_events', 'robotelos_conversation_members',
                          'robotelos_command_receipts', 'robotelos_pending_approvals', 'robotelos_agent_turns')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on every conversation table'
);
-- A new table with an account_id column but no policy would be a leak. The only
-- exception is the home-account index, which exists to be read before the account is known.
SELECT is_empty(
  $$ SELECT c.table_name FROM information_schema.columns c
       JOIN pg_class p ON p.relname = c.table_name AND p.relnamespace = current_schema()::regnamespace
      WHERE c.table_schema = current_schema() AND c.column_name = 'account_id'
        AND c.table_name <> 'robotelos_conversation_homes'
        AND NOT p.relrowsecurity $$,
  'every table with an account_id column is protected, except the home-account index'
);
SELECT policies_are('robotelos_conversation_events', ARRAY['account_isolation', 'retention_all']);
SELECT policies_are('robotelos_agent_turns', ARRAY['account_isolation', 'worker_select', 'worker_update', 'retention_all']);

-- Test data, written as the table owner (a superuser here) ---------------------

INSERT INTO robotelos_conversations (conversation_id, account_id) VALUES ('ca1', 'acct_1'), ('cb1', 'acct_2');
INSERT INTO robotelos_conversation_homes (conversation_id, account_id, retention_class, partition_month)
VALUES ('ca1', 'acct_1', 'content-1y', date_trunc('month', now() AT TIME ZONE 'UTC')::date), ('cb1', 'acct_2', 'content-1y', date_trunc('month', now() AT TIME ZONE 'UTC')::date);
INSERT INTO robotelos_conversation_events (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, event)
VALUES ('ca1', 1, 'content-1y', date_trunc('month', now() AT TIME ZONE 'UTC')::date, 'acct_1', 'ea1', 'robotelos.message', '{}'), ('cb1', 1, 'content-1y', date_trunc('month', now() AT TIME ZONE 'UTC')::date, 'acct_2', 'eb1', 'robotelos.message', '{}');
INSERT INTO robotelos_command_receipts (sender, conversation_id, command_id, account_id, payload_digest, receipt)
VALUES ('par_a', 'ca1', 'c1', 'acct_1', 'd', '{}');
INSERT INTO robotelos_agent_turns (turn_id, account_id, conversation_id, kind, participant_id, agent_id, trigger_event_id, history_up_to)
VALUES ('ta1', 'acct_1', 'ca1', 'reply', 'par_agent', 'mock', 'ea1', 1), ('tb1', 'acct_2', 'cb1', 'reply', 'par_agent', 'mock', 'eb1', 1);
INSERT INTO robotelos_executions (tenant_id, execution_id, command_id, request_hash, agent_version_ref, state)
VALUES ('acct_1', 'xa1', 'c1', '\x00', 'agent.v1', 'ACCEPTED'), ('acct_2', 'xb1', 'c1', '\x00', 'agent.v1', 'ACCEPTED');
INSERT INTO robotelos_dispatch_outbox (dispatch_id, tenant_id, execution_id, assignment)
VALUES ('da1', 'acct_1', 'xa1', '{}'), ('db1', 'acct_2', 'xb1', '{}');

-- pgTAP keeps its results in temporary tables owned by the session user. The role
-- switches below need access to them.
DO $$
DECLARE
    r record;
BEGIN
    FOR r IN SELECT c.relname, c.relkind FROM pg_class c
              WHERE c.relnamespace = pg_my_temp_schema() AND c.relkind IN ('r', 'S')
    LOOP
        EXECUTE format('GRANT ALL ON %s %I TO robotelos_app, robotelos_worker',
                       CASE r.relkind WHEN 'S' THEN 'SEQUENCE' ELSE 'TABLE' END, r.relname);
    END LOOP;
END
$$;

-- As the application role ----------------------------------------------------

SET LOCAL ROLE robotelos_app;

SELECT is_empty('SELECT 1 FROM robotelos_conversation_events', 'without an account the application sees no events');
SELECT is_empty('SELECT 1 FROM robotelos_conversations', 'without an account the application sees no conversations');

SELECT set_config('robotelos.account_id', 'acct_1', true);
SELECT results_eq(
  'SELECT event_id FROM robotelos_conversation_events',
  $$ VALUES ('ea1'::text) $$,
  'account 1 sees only its own event'
);
SELECT results_eq('SELECT conversation_id FROM robotelos_conversations', $$ VALUES ('ca1'::text) $$, 'account 1 sees only its own conversation');

SELECT set_config('robotelos.account_id', 'acct_2', true);
SELECT results_eq(
  'SELECT event_id FROM robotelos_conversation_events',
  $$ VALUES ('eb1'::text) $$,
  'account 2 sees only its own event'
);

SELECT set_config('robotelos.account_id', '', true);
SELECT is_empty('SELECT 1 FROM robotelos_conversation_events', 'an empty account setting matches nothing (fail closed)');

SELECT set_config('robotelos.account_id', 'acct_1', true);
SELECT throws_ok(
  $$ INSERT INTO robotelos_conversation_events (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, event)
     VALUES ('ca1', 2, 'content-1y', date_trunc('month', now() AT TIME ZONE 'UTC')::date, 'acct_2', 'ex', 'robotelos.message', '{}') $$,
  '42501', NULL,
  'an account cannot write a row that belongs to another account'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_conversation_events (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, event)
     VALUES ('ca1', 2, 'content-1y', date_trunc('month', now() AT TIME ZONE 'UTC')::date, 'acct_1', 'ea2', 'robotelos.message', '{}') $$,
  'an account can append to its own conversation'
);

-- Append-only: the grants do not allow changing or deleting history.
SELECT throws_ok($$ UPDATE robotelos_conversation_events SET origin = 'x' $$, '42501', NULL, 'the application cannot change a journal event');
SELECT throws_ok($$ DELETE FROM robotelos_conversation_events $$, '42501', NULL, 'the application cannot delete a journal event');
SELECT throws_ok($$ UPDATE robotelos_command_receipts SET payload_digest = 'x' $$, '42501', NULL, 'the application cannot change a receipt');

-- The home-account index is readable before the account is known.
SELECT set_config('robotelos.account_id', '', true);
SELECT is((SELECT count(*) FROM robotelos_conversation_homes), 2::bigint, 'the home account of a conversation can be looked up without an account');

-- As the worker role ---------------------------------------------------------

RESET ROLE;
SET LOCAL ROLE robotelos_worker;

SELECT is((SELECT rolbypassrls FROM pg_roles WHERE rolname = current_user), false, 'the worker session does not bypass row level security');
SELECT is((SELECT count(*) FROM robotelos_agent_turns), 2::bigint, 'the worker sees the queue across accounts');
SELECT is((SELECT count(*) FROM robotelos_executions), 2::bigint, 'the worker sees executions across accounts through its policy');
SELECT is((SELECT count(*) FROM robotelos_dispatch_outbox), 2::bigint, 'the worker sees the dispatch outbox across accounts through its policy');
SELECT throws_ok($$ SELECT 1 FROM robotelos_conversation_events $$, '42501', NULL, 'the worker cannot read conversation data');

SELECT * FROM finish();

ROLLBACK;
