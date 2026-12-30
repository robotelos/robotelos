-- pgTAP: things and their links (migration 20270115100000).

BEGIN;

SELECT plan(28);

SELECT has_table('robotelos_things');
SELECT has_table('robotelos_thing_links');
SELECT has_column('robotelos_goal_effects', 'thing_id', 'an effect names the thing that its operation made');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relname IN ('robotelos_things', 'robotelos_thing_links')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on things and links'
);
SELECT policies_are('robotelos_things', ARRAY['account_isolation', 'engine_all', 'retention_all']);
SELECT policies_are('robotelos_thing_links', ARRAY['account_isolation', 'engine_all', 'retention_all']);
SELECT table_privs_are('robotelos_things', 'robotelos_app', ARRAY['SELECT'], 'the application only reads things');
SELECT table_privs_are('robotelos_things', 'robotelos_engine', ARRAY['SELECT', 'INSERT'], 'the engine changes and deletes no thing');
SELECT table_privs_are('robotelos_thing_links', 'robotelos_app', ARRAY['SELECT'], 'the application only reads links');
SELECT table_privs_are('robotelos_thing_links', 'robotelos_engine', ARRAY['SELECT', 'INSERT'], 'the engine deletes no link');
SELECT table_privs_are('robotelos_things', 'robotelos_retention', ARRAY['SELECT', 'DELETE'], 'the retention command changes no thing');
SELECT table_privs_are('robotelos_thing_links', 'robotelos_retention', ARRAY['SELECT', 'DELETE'], 'the retention command changes no link');
SELECT table_privs_are('robotelos_facts', 'robotelos_retention', ARRAY['SELECT', 'DELETE'], 'the retention command changes no fact');
SELECT column_privs_are('robotelos_thing_links', 'ended_at', 'robotelos_engine', ARRAY['SELECT', 'INSERT', 'UPDATE'], 'the engine ends a link');

CREATE FUNCTION pg_temp.thing(n int, account text, owner text, src text, kind text, ext text) RETURNS void LANGUAGE sql AS $$
  INSERT INTO robotelos_things (thing_id, account_id, owner_id, agent_id, source, type, external_id, starts_at, run_id, op_key)
  VALUES ('thing_' || lpad(n::text, 32, '0'), account, owner, 'concierge', src, kind, ext, now(), 'run_1', 'c/1') $$;
CREATE FUNCTION pg_temp.link(a int, rel text, b int, who text) RETURNS void LANGUAGE sql AS $$
  INSERT INTO robotelos_thing_links (account_id, owner_id, from_thing_id, relation, to_thing_id, basis, run_id, op_key)
  VALUES ('acct_1', who, 'thing_' || lpad(a::text, 32, '0'), rel, 'thing_' || lpad(b::text, 32, '0'), 'chosen', 'run_1', 'c/1') $$;

SELECT lives_ok($$ SELECT pg_temp.thing(1, 'acct_1', 'alice', 'bistro', 'reservation', 'R-1') $$, 'a thing is kept');
SELECT throws_ok($$ SELECT pg_temp.thing(2, 'acct_1', 'alice', 'bistro', 'reservation', 'R-1') $$, '23505', NULL, 'the same identity is one thing');
SELECT lives_ok($$ SELECT pg_temp.thing(3, 'acct_1', 'alice', 'trattoria', 'reservation', 'R-1') $$, 'another source with the same identifier is another thing');
SELECT lives_ok($$ SELECT pg_temp.thing(4, 'acct_1', 'bob', 'bistro', 'reservation', 'R-1') $$, 'another person has a thing of their own');
SELECT lives_ok($$ SELECT pg_temp.thing(5, 'acct_2', 'alice', 'bistro', 'reservation', 'R-1') $$, 'another account has a thing of its own');
SELECT throws_ok($$ SELECT pg_temp.thing(6, 'acct_1', '', 'bistro', 'reservation', 'R-6') $$, '23514', NULL, 'a thing belongs to somebody');

SELECT lives_ok($$ SELECT pg_temp.link(3, 'for', 1, 'alice') $$, 'a thing rests on another one');
SELECT throws_ok($$ SELECT pg_temp.link(3, 'for', 1, 'alice') $$, '23505', NULL, 'a relation holds once at a time');
SELECT throws_ok($$ SELECT pg_temp.link(3, 'near', 1, 'alice') $$, '23514', NULL, 'the relations are a closed set');
SELECT throws_ok($$ SELECT pg_temp.link(1, 'for', 1, 'alice') $$, '23514', NULL, 'nothing rests on itself');
SELECT throws_ok($$ SELECT pg_temp.link(1, 'for', 4, 'alice') $$, '23503', NULL, 'no link leads to the thing of another person');

INSERT INTO robotelos_facts (account_id, scope_kind, scope_id, key, value, source)
VALUES ('acct_1', 'resource', 'thing_1', 'name', '1', 's'), ('acct_1', 'goal', 'goal_1', 'name', '1', 's');
SET LOCAL ROLE robotelos_retention;
SELECT results_eq($$ SELECT scope_kind FROM robotelos_facts $$, ARRAY['resource'], 'the retention command reaches only the values of things');
RESET ROLE;

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', 'acct_2', true);
SELECT results_eq($$ SELECT account_id FROM robotelos_things $$, ARRAY['acct_2'], 'an account reads its own things only');
SELECT is_empty($$ SELECT 1 FROM robotelos_thing_links $$, 'an account reads no link of another');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
