-- pgTAP: usage_events, the outbox of one row per model call (docs/architecture/tenant-usage-and-billing-plan.md, U1.1).
-- The table holds counts and identifiers, never content. The platform writes it, the usage reader (the
-- fleet agent) reports it and marks a row reported, and only the retention role deletes.

BEGIN;

SELECT plan(31);

SELECT has_table('robotelos_usage_events');
SELECT col_is_pk('robotelos_usage_events', ARRAY['source_key'], 'one call writes one row: the source key is the key');
SELECT columns_are('robotelos_usage_events', ARRAY[
  'source_key', 'account_id', 'occurred_at', 'conversation_id', 'turn_id', 'attempt',
  'agent_id', 'member_id', 'provider', 'model', 'input_tokens', 'output_tokens', 'cached_input_tokens',
  'reasoning_tokens', 'traffic_class', 'status', 'reported_at', 'environment', 'voice_seconds'
], 'the column list is exact: counts and identifiers, no prompt, answer or fact');
SELECT is_empty(
  $$ SELECT c.conname FROM pg_constraint c
      WHERE c.conrelid = 'robotelos_usage_events'::regclass AND c.contype = 'f' $$,
  'no foreign key: a usage row outlives the conversation that caused it'
);
SELECT has_index('robotelos_usage_events', 'robotelos_usage_events_unreported', 'unreported rows are found by their time');
SELECT has_index('robotelos_usage_events', 'robotelos_usage_events_reported', 'old reported rows are found by their time');

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname = 'robotelos_usage_events'
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on robotelos_usage_events'
);
SELECT policies_are('robotelos_usage_events', ARRAY['app_insert_own_account', 'engine_insert', 'usage_reader', 'retention_all', 'voice_insert_own_account']);

SELECT table_privs_are('robotelos_usage_events', 'robotelos_app', ARRAY['INSERT'], 'the application records usage of its own account and never reads it back');
SELECT table_privs_are('robotelos_usage_events', 'robotelos_engine', ARRAY['INSERT'], 'the engine records usage and never reads or changes it');
SELECT table_privs_are('robotelos_usage_events', 'robotelos_voice', ARRAY['INSERT'], 'the voice gateway inserts and does nothing else');
SELECT table_privs_are('robotelos_usage_events', 'robotelos_usage_reader', ARRAY['SELECT'], 'the reader selects; it may change one column only');
SELECT column_privs_are('robotelos_usage_events', 'reported_at', 'robotelos_usage_reader', ARRAY['SELECT', 'UPDATE'], 'the reader marks a row reported');
SELECT column_privs_are('robotelos_usage_events', 'input_tokens', 'robotelos_usage_reader', ARRAY['SELECT'], 'the reader changes no other column');
SELECT table_privs_are('robotelos_usage_events', 'robotelos_retention', ARRAY['SELECT', 'DELETE'], 'only the retention role deletes');

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', 'acct_1', true);
SELECT lives_ok(
  $$ INSERT INTO robotelos_usage_events (source_key, account_id, occurred_at, conversation_id, turn_id, attempt,
                                          agent_id, provider, model, input_tokens, output_tokens, traffic_class, status)
     VALUES ('turn_1/1/1', 'acct_1', '2026-12-04 10:00:00+00', 'conv_1', 'turn_1', 1, 'agent_1', 'openai', 'gpt-x', 10, 5, 'live', 'ok') $$,
  'a usage row can be written for the own account'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_usage_events (source_key, account_id, occurred_at, conversation_id, turn_id, attempt,
                                          agent_id, provider, model, input_tokens, output_tokens, traffic_class, status)
     VALUES ('turn_1/1/1', 'acct_1', '2026-12-04 10:00:00+00', 'conv_1', 'turn_1', 1, 'agent_1', 'openai', 'gpt-x', 10, 5, 'live', 'ok') $$,
  '23505', NULL, 'the same source key cannot write a second row'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_usage_events (source_key, account_id, occurred_at, conversation_id, turn_id, attempt,
                                          agent_id, provider, model, input_tokens, output_tokens, traffic_class, status)
     VALUES ('turn_2/1/1', 'acct_2', '2026-12-04 10:00:00+00', 'conv_2', 'turn_2', 1, 'agent_1', 'openai', 'gpt-x', 10, 5, 'live', 'ok') $$,
  '42501', NULL, 'a row for another account is refused'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_usage_events (source_key, account_id, occurred_at, conversation_id, turn_id, attempt,
                                          agent_id, provider, model, input_tokens, output_tokens, traffic_class, status)
     VALUES ('turn_1/1/2', 'acct_1', '2026-12-04 10:00:00+00', 'conv_1', 'turn_1', 1, 'agent_1', 'openai', 'gpt-x', -1, 5, 'live', 'ok') $$,
  '23514', NULL, 'negative token counts are refused'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_usage_events (source_key, account_id, occurred_at, conversation_id, turn_id, attempt,
                                          agent_id, provider, model, input_tokens, output_tokens, traffic_class, status)
     VALUES ('turn_1/1/3', 'acct_1', '2026-12-04 10:00:00+00', 'conv_1', 'turn_1', 1, 'agent_1', 'openai', 'gpt-x', 1, 5, 'unknown_class', 'ok') $$,
  '23514', NULL, 'a traffic class that is not defined is refused'
);
RESET ROLE;

SET LOCAL ROLE robotelos_voice;
SELECT set_config('robotelos.account_id', 'acct_1', true);
SELECT lives_ok(
  $$ INSERT INTO robotelos_usage_events (source_key, account_id, occurred_at, conversation_id, turn_id, attempt,
                                          agent_id, provider, model, traffic_class, status, voice_seconds)
     VALUES ('call_1', 'acct_1', '2026-12-04 10:05:00+00', '', '', 0, '', 'robotelos', 'voice-call', 'live', 'ok', 125) $$,
  'a voice call can be written for the own account'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_usage_events (source_key, account_id, occurred_at, conversation_id, turn_id, attempt,
                                          agent_id, provider, model, traffic_class, status, voice_seconds)
     VALUES ('call_2', 'acct_2', '2026-12-04 10:05:00+00', '', '', 0, '', 'robotelos', 'voice-call', 'live', 'ok', 5) $$,
  '42501', NULL, 'a voice call of another account is refused'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_usage_events (source_key, account_id, occurred_at, conversation_id, turn_id, attempt,
                                          agent_id, provider, model, input_tokens, traffic_class, status, voice_seconds)
     VALUES ('call_3', 'acct_1', '2026-12-04 10:05:00+00', '', '', 0, '', 'robotelos', 'voice-call', 3, 'live', 'ok', 5) $$,
  '23514', NULL, 'a voice call with tokens is refused'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_usage_events (source_key, account_id, occurred_at, conversation_id, turn_id, attempt,
                                          agent_id, provider, model, input_tokens, traffic_class, status)
     VALUES ('call_4', 'acct_1', '2026-12-04 10:05:00+00', '', '', 0, '', 'openai', 'gpt-x', 5, 'live', 'ok') $$,
  '42501', NULL, 'the voice role cannot write a model call'
);
SELECT throws_ok($$ SELECT count(*) FROM robotelos_usage_events $$, '42501', NULL, 'the voice role reads nothing');
RESET ROLE;

-- Reads belong to the reader (all accounts, to report them) and never to the application.
SET LOCAL ROLE robotelos_usage_reader;
SELECT is((SELECT count(*)::int FROM robotelos_usage_events WHERE reported_at IS NULL), 2, 'the reader sees the unreported rows, the voice call too');
SELECT lives_ok($$ UPDATE robotelos_usage_events SET reported_at = now() WHERE source_key = 'turn_1/1/1' $$, 'the reader marks it reported');
SELECT is((SELECT count(*)::int FROM robotelos_usage_events WHERE reported_at IS NOT NULL), 1, 'the row is marked reported');
SELECT throws_ok($$ UPDATE robotelos_usage_events SET input_tokens = 0 $$, '42501', NULL, 'the reader changes no count');
SELECT throws_ok($$ DELETE FROM robotelos_usage_events $$, '42501', NULL, 'the reader deletes nothing');
RESET ROLE;
SET LOCAL ROLE robotelos_app;
SELECT throws_ok($$ SELECT 1 FROM robotelos_usage_events $$, '42501', NULL, 'the application cannot read usage rows');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
