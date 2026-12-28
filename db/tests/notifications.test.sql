-- pgTAP: destinations and notifications of messages nobody was connected to read (migration 20261218130000).

BEGIN;

SELECT plan(15);

SELECT has_table('robotelos_notification_destinations');
SELECT has_table('robotelos_notifications');
SELECT col_is_unique('robotelos_notifications', ARRAY['event_id', 'destination_id'], 'one message and one destination store one intent');

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname IN ('robotelos_notification_destinations', 'robotelos_notifications')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on both tables'
);
SELECT policies_are('robotelos_notification_destinations', ARRAY['account_isolation', 'engine_all']);
SELECT policies_are('robotelos_notifications', ARRAY['account_isolation', 'engine_all']);
SELECT table_privs_are('robotelos_notifications', 'robotelos_app', ARRAY['SELECT'], 'the application only reads the notifications of its own account');
SELECT table_privs_are('robotelos_notifications', 'robotelos_engine', ARRAY['SELECT', 'INSERT'], 'the engine plans notifications; it changes only the columns of their progress');
SELECT hasnt_column('robotelos_notifications', 'text', 'a notification holds no text of the message');

INSERT INTO robotelos_notification_destinations (destination_id, account_id, principal_id, channel, address, opted_in_at)
VALUES ('dst_1', 'acct_1', 'par_1', 'whatsapp', '+4915100000000', now());

SELECT lives_ok(
  $$ INSERT INTO robotelos_notifications (notification_id, account_id, conversation_id, event_id, destination_id)
     VALUES ('ntf_1', 'acct_1', 'conv_1', 'reminder:rem_1', 'dst_1') $$,
  'an intent can be stored'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_notifications (notification_id, account_id, conversation_id, event_id, destination_id)
     VALUES ('ntf_2', 'acct_1', 'conv_1', 'reminder:rem_1', 'dst_1') $$,
  '23505', NULL, 'the same message and destination cannot be planned twice'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_notifications (notification_id, account_id, conversation_id, event_id, destination_id, state)
     VALUES ('ntf_3', 'acct_1', 'conv_1', 'reminder:rem_2', 'dst_1', 'DONE') $$,
  '23514', NULL, 'a state that does not exist is refused'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_notifications (notification_id, account_id, conversation_id, event_id, destination_id)
     VALUES ('ntf_4', 'acct_1', 'conv_1', 'reminder:rem_3', 'dst_none') $$,
  '23503', NULL, 'an intent needs a destination'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_notification_destinations (destination_id, account_id, principal_id, channel, address)
     VALUES ('dst_2', 'acct_1', 'par_1', '', 'x') $$,
  '23514', NULL, 'a destination needs a channel'
);
SELECT col_is_null('robotelos_notification_destinations', 'opted_in_at', 'the opt-in is a fact that is recorded, not assumed');

SELECT * FROM finish();
ROLLBACK;
