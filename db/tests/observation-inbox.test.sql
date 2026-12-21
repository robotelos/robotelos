-- pgTAP: the inbox of signed observations (migration 20261229100000).

BEGIN;

SELECT plan(9);

SELECT has_table('robotelos_observation_inbox');
SELECT col_is_pk('robotelos_observation_inbox', ARRAY['account_id', 'source', 'delivery_id'], 'a delivery of a source is stored once per account');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relname = 'robotelos_observation_inbox'
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on the inbox'
);
SELECT policies_are('robotelos_observation_inbox', ARRAY['account_insert', 'engine_all']);
SELECT table_privs_are('robotelos_observation_inbox', 'robotelos_app', ARRAY['INSERT'], 'the application only puts deliveries in, it never reads them');
SELECT table_privs_are('robotelos_observation_inbox', 'robotelos_engine', ARRAY['SELECT', 'UPDATE', 'DELETE'], 'the engine takes and forgets deliveries');

SELECT lives_ok(
  $$ INSERT INTO robotelos_observation_inbox (account_id, source, delivery_id, key, version) VALUES ('acct_1', 'shop', 'd-1', 'price/camera', 1) $$,
  'a delivery is stored'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_observation_inbox (account_id, source, delivery_id, key, version) VALUES ('acct_1', 'shop', 'd-1', 'price/camera', 2) $$,
  '23505', NULL, 'the same delivery is not stored twice'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_observation_inbox (account_id, source, delivery_id, key, version) VALUES ('acct_1', '', 'd-2', 'price/camera', 1) $$,
  '23514', NULL, 'a delivery without a source is refused'
);

SELECT * FROM finish();
ROLLBACK;
