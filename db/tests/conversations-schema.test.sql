-- pgTAP: the schema contract of db/migrations/20261113120100_conversations.sql.
-- What the Go code relies on, stated once in the database: keys, uniqueness,
-- types, indexes and storage options. A migration edit that weakens one of them
-- fails here even if the Go tests still happen to pass (json versus jsonb is the
-- classic case).

BEGIN;

SELECT plan(46);

-- Tables and keys -----------------------------------------------------------

SELECT has_table('robotelos_conversations');
SELECT has_table('robotelos_conversation_homes');
SELECT has_table('robotelos_conversation_events');
SELECT has_table('robotelos_conversation_members');
SELECT has_table('robotelos_command_receipts');
SELECT has_table('robotelos_pending_approvals');

SELECT col_is_pk('robotelos_conversations', 'conversation_id', 'a conversation is identified by its id');
SELECT col_is_pk('robotelos_conversation_events', ARRAY['conversation_id', 'seq', 'retention_class', 'partition_month'], 'the journal is keyed by conversation and sequence, plus the placement columns that never change for a conversation');
SELECT col_is_pk('robotelos_conversation_members', ARRAY['conversation_id', 'participant_id'], 'membership is keyed by conversation and participant');
SELECT col_is_pk('robotelos_command_receipts', ARRAY['account_id', 'sender', 'conversation_id', 'command_id'], 'a command id is unique per account, sender and conversation');
SELECT has_index('robotelos_command_receipts', 'robotelos_command_receipts_conversation_idempotency_idx', 'conversation command keys retain global uniqueness');
SELECT is((SELECT indpred IS NOT NULL FROM pg_index WHERE indexrelid = 'robotelos_command_receipts_conversation_idempotency_idx'::regclass), true, 'conversation command uniqueness excludes accountless create rows');
SELECT is((SELECT pg_get_expr(indpred, indrelid) FROM pg_index WHERE indexrelid = 'robotelos_command_receipts_conversation_idempotency_idx'::regclass), '(conversation_id <> ''''::text)', 'conversation uniqueness is limited to nonempty conversation IDs');
SELECT is((SELECT indisunique AND indisvalid AND indisready FROM pg_index WHERE indexrelid = 'robotelos_command_receipts_pkey'::regclass), true, 'account idempotency primary-key index is unique and valid');
SELECT is((SELECT indisunique AND indisvalid AND indisready FROM pg_index WHERE indexrelid = 'robotelos_command_receipts_conversation_idempotency_idx'::regclass), true, 'conversation idempotency index is unique and valid');
SELECT is((SELECT indpred IS NULL FROM pg_index WHERE indexrelid = 'robotelos_command_receipts_pkey'::regclass), true, 'account primary key is not partial');
SELECT is((SELECT string_agg(pg_get_indexdef(i.indexrelid, k.n, false), ',' ORDER BY k.n) FROM pg_index i CROSS JOIN LATERAL generate_series(1, i.indnkeyatts) AS k(n) WHERE i.indexrelid = 'robotelos_command_receipts_pkey'::regclass), 'account_id,sender,conversation_id,command_id', 'account receipt index has exactly the required key columns');
SELECT is((SELECT string_agg(pg_get_indexdef(i.indexrelid, k.n, false), ',' ORDER BY k.n) FROM pg_index i CROSS JOIN LATERAL generate_series(1, i.indnkeyatts) AS k(n) WHERE i.indexrelid = 'robotelos_command_receipts_conversation_idempotency_idx'::regclass), 'sender,conversation_id,command_id', 'conversation receipt index has exactly the original key columns');
SELECT col_is_unique('robotelos_conversation_events', ARRAY['conversation_id', 'event_id', 'retention_class', 'partition_month'], 'an event id is unique within its conversation');

-- Types and storage ---------------------------------------------------------

SELECT col_type_is('robotelos_conversation_events', 'event', 'json', 'events are stored as text json so their bytes survive (not jsonb)');
SELECT col_type_is('robotelos_command_receipts', 'receipt', 'json', 'receipts are stored as json');
SELECT col_type_is('robotelos_conversation_events', 'seq', 'bigint', 'sequence numbers are bigint');
SELECT is(
  (SELECT reloptions::text FROM pg_class WHERE oid = 'robotelos_conversations'::regclass),
  '{fillfactor=70}',
  'the hot conversation row leaves room for heap-only updates'
);

-- Indexes -------------------------------------------------------------------

SELECT matches(
  (SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'robotelos_conversation_events_state_idx'),
  'WHERE \(state_key IS NOT NULL\)',
  'the state-slot index covers state events only'
);
SELECT matches(
  (SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'robotelos_conversation_events_timeline_idx'),
  'WHERE \(state_key IS NULL\)',
  'the timeline index covers timeline events only'
);

-- Every table that row level security filters carries the account -----------

SELECT col_not_null('robotelos_conversations', 'account_id');
SELECT col_not_null('robotelos_conversation_events', 'account_id');
SELECT col_not_null('robotelos_conversation_members', 'account_id');
SELECT col_not_null('robotelos_command_receipts', 'account_id');
SELECT col_not_null('robotelos_pending_approvals', 'account_id');

-- Constraints in action -----------------------------------------------------

INSERT INTO robotelos_conversations (conversation_id, account_id) VALUES ('c1', 'a1'), ('c2', 'a1');

SELECT lives_ok(
  $$ INSERT INTO robotelos_conversation_events (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, event)
     VALUES ('c1', 1, 'content-1y', date_trunc('month', now() AT TIME ZONE 'UTC')::date, 'a1', 'e1', 'robotelos.message', '{}') $$,
  'an event can be appended'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_conversation_events (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, event)
     VALUES ('c1', 1, 'content-1y', date_trunc('month', now() AT TIME ZONE 'UTC')::date, 'a1', 'e2', 'robotelos.message', '{}') $$,
  '23505', NULL,
  'a sequence number cannot be used twice in a conversation'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_conversation_events (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, event)
     VALUES ('c1', 2, 'content-1y', date_trunc('month', now() AT TIME ZONE 'UTC')::date, 'a1', 'e1', 'robotelos.message', '{}') $$,
  '23505', NULL,
  'an event id cannot be used twice in a conversation'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_conversation_events (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, event)
     VALUES ('c2', 1, 'content-1y', date_trunc('month', now() AT TIME ZONE 'UTC')::date, 'a1', 'e1', 'robotelos.message', '{}') $$,
  'the same event id may exist in another conversation'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_conversation_events (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, event)
     VALUES ('nope', 1, 'content-1y', date_trunc('month', now() AT TIME ZONE 'UTC')::date, 'a1', 'e9', 'robotelos.message', '{}') $$,
  '23503', NULL,
  'an event needs an existing conversation'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_conversation_events (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, event)
     VALUES ('c1', 3, 'content-1y', date_trunc('month', now() AT TIME ZONE 'UTC')::date, 'a1', 'e3', 'robotelos.message', '{not json') $$,
  '22P02', NULL,
  'an event must be valid json'
);

-- Receipts ------------------------------------------------------------------

INSERT INTO robotelos_command_receipts (sender, conversation_id, command_id, account_id, payload_digest, receipt)
VALUES ('par_alice', '', 'cmd-1', 'a1', 'sha256:a', '{}');

SELECT throws_ok(
  $$ INSERT INTO robotelos_command_receipts (sender, conversation_id, command_id, account_id, payload_digest, receipt)
     VALUES ('par_alice', '', 'cmd-1', 'a1', 'sha256:b', '{}') $$,
  '23505', NULL,
  'the same command id from the same sender cannot have two receipts'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_command_receipts (sender, conversation_id, command_id, account_id, payload_digest, receipt)
     VALUES ('par_bob', '', 'cmd-1', 'a1', 'sha256:a', '{}') $$,
  'another sender may use the same command id'
);

-- Retention classes and the partitioned journal (migration 20261113120700) ----

SELECT has_table('robotelos_retention_classes');

SELECT throws_ok(
  $$ INSERT INTO robotelos_conversation_events (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, event)
     VALUES ('c1', 10, 'content-30d', date_trunc('month', now() AT TIME ZONE 'UTC')::date, 'a1', 'ec', 'robotelos.message', '{}') $$,
  '23503', NULL,
  'an event whose retention class differs from its conversation is refused'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_conversation_events (conversation_id, seq, retention_class, partition_month, account_id, event_id, event_type, event)
     VALUES ('c1', 10, 'content-1y', '2001-01-01', 'a1', 'em', 'robotelos.message', '{}') $$,
  '23503', NULL,
  'an event whose partition month differs from its conversation is refused'
);
SELECT throws_ok(
  $$ UPDATE robotelos_conversations SET retention_class = 'content-30d' WHERE conversation_id = 'c1' $$,
  '23514', NULL,
  'the retention class of a conversation cannot change'
);
SELECT alike(
  (SELECT tableoid::regclass::text FROM robotelos_conversation_events WHERE conversation_id = 'c1' AND event_id = 'e1'),
  'robotelos_conversation_events_content_1y_2%',
  'an event is stored in the monthly partition of its class'
);
SELECT is_empty(
  'SELECT 1 FROM robotelos_conversation_events_content_1y_default',
  'the default partition is empty: every month has its partition'
);
SELECT lives_ok(
  $$ SELECT robotelos_ensure_event_partitions('content-1y', now()::date, 3); SELECT robotelos_ensure_event_partitions('content-1y', now()::date, 3) $$,
  'creating partitions is repeatable'
);
SELECT throws_ok(
  $$ SELECT robotelos_ensure_event_partitions('no-such-class', now()::date, 1) $$,
  'P0001', NULL,
  'partitions are created only for a defined retention class'
);

SELECT * FROM finish();

ROLLBACK;
