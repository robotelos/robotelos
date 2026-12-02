-- pgTAP: presence (migration 20261114120000).

BEGIN;

SELECT plan(10);

SELECT has_table('robotelos_presence');
SELECT col_is_pk('robotelos_presence', ARRAY['conversation_id', 'connection_id'], 'a connection has one presence row per conversation');
SELECT has_index('robotelos_presence', 'robotelos_presence_lease', 'expired rows are found by their lease');
SELECT is(
  (SELECT relpersistence::text FROM pg_class WHERE relname = 'robotelos_presence' AND relnamespace = current_schema()::regnamespace),
  'u', 'presence is unlogged: renewals do not write the WAL'
);

SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname = 'robotelos_presence'
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on robotelos_presence'
);
SELECT policies_are('robotelos_presence', ARRAY['account_isolation', 'engine_read']);

SELECT table_privs_are('robotelos_presence', 'robotelos_engine', ARRAY['SELECT'], 'the engine may only read presence');
SELECT table_privs_are('robotelos_presence', 'robotelos_app', ARRAY['SELECT', 'INSERT', 'UPDATE', 'DELETE'], 'the application keeps its own presence rows');

SELECT lives_ok(
  $$ INSERT INTO robotelos_presence (conversation_id, connection_id, account_id, ephemeral, lease_until)
     VALUES ('c1', 'k1', 'a', true, now() + interval '30 seconds') $$,
  'a presence row can be written'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_presence (conversation_id, connection_id, account_id, ephemeral, lease_until)
     VALUES ('c1', 'k1', 'a', true, now() + interval '30 seconds') $$,
  '23505', NULL, 'a connection cannot appear twice in one conversation'
);

SELECT * FROM finish();
ROLLBACK;
