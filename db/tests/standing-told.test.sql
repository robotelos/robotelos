-- pgTAP: what a standing goal told (migration 20270112100000).

BEGIN;

SELECT plan(8);

SELECT has_table('robotelos_standing_told');
SELECT col_is_pk('robotelos_standing_told', ARRAY['standing_id', 'entry_key'], 'an entry is told once by a standing goal');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relname = 'robotelos_standing_told'
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on what was told'
);
SELECT policies_are('robotelos_standing_told', ARRAY['account_isolation', 'engine_all']);
SELECT table_privs_are('robotelos_standing_told', 'robotelos_app', ARRAY['SELECT'], 'the application only reads what was told in its own account');

INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, request, every_seconds, next_slot_at, until_at)
VALUES ('std_1', 'acct_1', 'conv_1', '{}', 604800, now(), now() + interval '90 days');

SELECT lives_ok(
  $$ INSERT INTO robotelos_standing_told (account_id, standing_id, entry_key, run_id)
     VALUES ('acct_1', 'std_1', repeat('a', 64), 'run_1') $$,
  'an entry that was told is kept'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_standing_told (account_id, standing_id, entry_key, run_id)
     VALUES ('acct_1', 'std_1', 'Ausflug in den Zoo', 'run_1') $$,
  '23514', NULL, 'only the hash of an entry is kept, never its words'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_standing_told (account_id, standing_id, entry_key, run_id)
     VALUES ('acct_1', 'std_none', repeat('b', 64), 'run_1') $$,
  '23503', NULL, 'what was told belongs to a standing goal that exists'
);

SELECT * FROM finish();
ROLLBACK;
