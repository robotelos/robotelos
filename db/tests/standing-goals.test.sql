-- pgTAP: standing goals and their slots (migrations 20261219100000 to 20261231100000).

BEGIN;

SELECT plan(27);

SELECT has_table('robotelos_standing_goals');
SELECT has_table('robotelos_standing_slots');
SELECT col_is_pk('robotelos_standing_slots', ARRAY['standing_id', 'slot'], 'a slot is decided once');

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname IN ('robotelos_standing_goals', 'robotelos_standing_slots')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on both tables'
);
SELECT policies_are('robotelos_standing_goals', ARRAY['account_isolation', 'engine_all', 'retention_read']);
SELECT policies_are('robotelos_standing_slots', ARRAY['account_isolation', 'engine_all']);
SELECT table_privs_are('robotelos_standing_slots', 'robotelos_app', ARRAY['SELECT'], 'the application only reads the slots of its own account');

INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, request, every_seconds, next_slot_at, until_at)
VALUES ('std_1', 'acct_1', 'conv_1', '{}', 60, now(), now() + interval '1 day');

SELECT lives_ok(
  $$ INSERT INTO robotelos_standing_slots (standing_id, slot, account_id, due_at, decision, run_id)
     VALUES ('std_1', 1, 'acct_1', now(), 'SPAWNED', 'run_1') $$,
  'a slot can be decided'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_standing_slots (standing_id, slot, account_id, due_at, decision)
     VALUES ('std_1', 1, 'acct_1', now(), 'SKIPPED_OVERLAP') $$,
  '23505', NULL, 'a slot is not decided twice'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_standing_slots (standing_id, slot, account_id, due_at, decision)
     VALUES ('std_1', 2, 'acct_1', now(), 'LATER') $$,
  '23514', NULL, 'a decision that does not exist is refused'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, request, every_seconds, next_slot_at, until_at)
     VALUES ('std_2', 'acct_1', 'conv_1', '{}', 0, now(), now() + interval '1 day') $$,
  '23514', NULL, 'a period of no time is refused'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, request, every_seconds, next_slot_at, until_at, catch_up)
     VALUES ('std_3', 'acct_1', 'conv_1', '{}', 60, now(), now() + interval '1 day', 'never') $$,
  '23514', NULL, 'a catch-up policy that does not exist is refused'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, request, every_seconds, calendar, next_slot_at, until_at)
     VALUES ('std_4', 'acct_1', 'conv_1', '{}', 60, '{"at":"07:00","zone":"UTC"}', now(), now() + interval '1 day') $$,
  '23514', NULL, 'a period and a calendar together are refused'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, request, next_slot_at, until_at)
     VALUES ('std_5', 'acct_1', 'conv_1', '{}', now(), now() + interval '1 day') $$,
  '23514', NULL, 'a standing goal with no schedule is refused'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, request, calendar, next_slot_at, until_at)
     VALUES ('std_6', 'acct_1', 'conv_1', '{}', '{"at":"07:00","days":[1,2,3,4,5],"zone":"Europe/Berlin"}', now(), now() + interval '1 day') $$,
  'a standing goal on a calendar is stored'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, request, every_seconds, next_slot_at, until_at, catch_up_window_seconds)
     VALUES ('std_7', 'acct_1', 'conv_1', '{}', 60, now(), now() + interval '1 day', -1) $$,
  '23514', NULL, 'a negative catch-up window is refused'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_standing_slots (standing_id, slot, account_id, due_at, decision)
     VALUES ('std_6', 1, 'acct_1', now(), 'SKIPPED_LATE'), ('std_6', 2, 'acct_1', now(), 'SKIPPED_FAILED') $$,
  'a slot can be skipped as late or after a failed round'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_standing_slots (standing_id, slot, account_id, due_at, decision)
     VALUES ('std_6', 1, 'acct_1', now(), 'SPAWNED') $$,
  '23505', NULL, 'a slot is decided once'
);
SELECT col_is_null('robotelos_standing_slots', 'run_id', 'a slot that was skipped has no run');
SELECT col_default_is('robotelos_standing_goals', 'failure_seen_slot', '0', 'a new standing goal has seen no failed round');
SELECT col_default_is('robotelos_standing_goals', 'last_change_key', '', 'a new standing goal has no change of a person yet');

-- Event-triggered standing goals (20261231100000): keys instead of a time, one slot per event, a firing limit.
SELECT lives_ok(
  $$ INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, request, trigger_keys, next_slot_at, until_at)
     VALUES ('std_8', 'acct_1', 'conv_1', '{}', ARRAY['permit/42'], now() + interval '1 day', now() + interval '1 day') $$,
  'a standing goal that events start is stored'
);
SELECT lives_ok(
  $$ INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, request, every_seconds, trigger_keys, next_slot_at, until_at)
     VALUES ('std_9', 'acct_1', 'conv_1', '{}', 60, ARRAY['permit/42'], now(), now() + interval '1 day') $$,
  'a period and keys together are stored (ADR 0056 decision 5)'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, request, trigger_keys, next_slot_at, until_at, max_per_period)
     VALUES ('std_10', 'acct_1', 'conv_1', '{}', ARRAY['permit/42'], now(), now() + interval '1 day', 97) $$,
  '23514', NULL, 'a firing limit above the platform maximum is refused'
);
SELECT col_default_is('robotelos_standing_goals', 'max_per_period', '4', 'the firing limit is four a day by default');
SELECT lives_ok(
  $$ INSERT INTO robotelos_standing_slots (standing_id, slot, account_id, due_at, decision, run_id, event_key, event_version)
     VALUES ('std_8', 1, 'acct_1', now(), 'SPAWNED', 'run_8', 'permit/42', 3), ('std_8', 2, 'acct_1', now(), 'SKIPPED_LIMIT', NULL, 'permit/42', 4) $$,
  'an event decides a slot, and one beyond the limit is skipped'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_standing_slots (standing_id, slot, account_id, due_at, decision, event_key, event_version)
     VALUES ('std_8', 3, 'acct_1', now(), 'SPAWNED', 'permit/42', 3) $$,
  '23505', NULL, 'an event decides one slot'
);

SELECT * FROM finish();
ROLLBACK;
