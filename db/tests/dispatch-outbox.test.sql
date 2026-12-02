-- pgTAP: the dispatch outbox and execution tables of db/migrations/20261113120000_durable_dispatch.sql.
-- Dispatch intent is persisted before external execution; these tests pin the
-- database-level guarantees that rule relies on.

BEGIN;

SELECT plan(9);

SELECT has_table('robotelos_executions');
SELECT has_table('robotelos_execution_events');
SELECT has_table('robotelos_dispatch_outbox');

SELECT col_is_unique('robotelos_executions', ARRAY['tenant_id', 'command_id'], 'a command id admits one execution per tenant');
SELECT col_is_unique('robotelos_dispatch_outbox', ARRAY['tenant_id', 'execution_id'], 'an execution has at most one dispatch intent');

SELECT matches(
  (SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'robotelos_dispatch_outbox_claim_idx'),
  'WHERE \(status = ANY \(ARRAY\[''PENDING''::text, ''LEASED''::text\]\)\)',
  'the claim index covers only work that can still be claimed'
);

INSERT INTO robotelos_executions (tenant_id, execution_id, command_id, request_hash, agent_version_ref, state)
VALUES ('t1', 'x1', 'c1', '\x00', 'agent.v1', 'ACCEPTED');

SELECT lives_ok(
  $$ INSERT INTO robotelos_dispatch_outbox (dispatch_id, tenant_id, execution_id, assignment)
     VALUES ('d1', 't1', 'x1', '{}') $$,
  'a dispatch intent can be recorded for an execution'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_dispatch_outbox (dispatch_id, tenant_id, execution_id, assignment, status)
     VALUES ('d2', 't1', 'x1', '{}', 'PENDING') $$,
  '23505', NULL,
  'a second dispatch intent for the same execution is refused'
);
SELECT throws_ok(
  $$ UPDATE robotelos_dispatch_outbox SET status = 'RUNNING' WHERE dispatch_id = 'd1' $$,
  '23514', NULL,
  'a dispatch status outside the known set is refused'
);

SELECT * FROM finish();

ROLLBACK;
