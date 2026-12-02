-- pgTAP: reminders, the first domain capability (migration 20261117100000).

BEGIN;

SELECT plan(11);

SELECT has_table('robotelos_reminders');
SELECT col_is_pk('robotelos_reminders', ARRAY['reminder_id']);
SELECT col_is_unique('robotelos_reminders', ARRAY['idempotency_key'], 'one request creates one reminder: the key is unique');
SELECT has_index('robotelos_reminders', 'robotelos_reminders_due', 'due reminders are found by their time');

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname = 'robotelos_reminders'
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on robotelos_reminders'
);
SELECT policies_are('robotelos_reminders', ARRAY['account_isolation', 'engine_all']);
SELECT table_privs_are('robotelos_reminders', 'robotelos_engine', ARRAY['SELECT', 'INSERT'], 'the engine creates and reads reminders; it never changes or deletes one');
SELECT table_privs_are('robotelos_reminders', 'robotelos_app', ARRAY['SELECT'], 'the application only reads reminders of its own account');

SELECT lives_ok(
  $$ INSERT INTO robotelos_reminders (reminder_id, account_id, idempotency_key, text, remind_at, zone)
     VALUES ('rem_1', 'acct_1', 'run_1/c/remind', 'Call Anna', '2026-11-17 08:00:00+00', 'Europe/Berlin') $$,
  'a reminder can be written'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_reminders (reminder_id, account_id, idempotency_key, text, remind_at, zone)
     VALUES ('rem_2', 'acct_1', 'run_1/c/remind', 'Call Anna again', '2026-11-17 08:00:00+00', 'Europe/Berlin') $$,
  '23505', NULL, 'the same key cannot create a second reminder'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_reminders (reminder_id, account_id, idempotency_key, text, remind_at, zone)
     VALUES ('rem_3', 'acct_1', 'run_2/c/remind', '', '2026-11-17 08:00:00+00', 'Europe/Berlin') $$,
  '23514', NULL, 'a reminder without a text is refused'
);

SELECT * FROM finish();
ROLLBACK;
