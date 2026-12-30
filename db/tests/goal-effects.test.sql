-- pgTAP: effects of achieved goals and the goal a successor follows (migration 20261230100000).

BEGIN;

SELECT plan(9);

SELECT has_table('robotelos_goal_effects');
SELECT has_column('robotelos_goals', 'follows_goal_id', 'a successor names the goal it follows');
SELECT col_is_pk('robotelos_goal_effects', ARRAY['account_id', 'key', 'goal_id'], 'an effect of a goal is kept once');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relname = 'robotelos_goal_effects'
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced on the effects'
);
SELECT policies_are('robotelos_goal_effects', ARRAY['account_isolation', 'engine_all', 'retention_read']);
SELECT table_privs_are('robotelos_goal_effects', 'robotelos_app', ARRAY['SELECT'], 'the application only reads the effects of its own account');

INSERT INTO robotelos_goals (goal_id, account_id, conversation_id, objective, criteria, status, revision, definition_revision)
VALUES ('goal_1', 'acct_1', 'conv_1', 'Reserve a table', '[]', 'ACHIEVED', 3, 1);

SELECT lives_ok(
  $$ INSERT INTO robotelos_goal_effects (account_id, key, goal_id, run_id, capability, valid_until, undone_when)
     VALUES ('acct_1', 'booking/R-1', 'goal_1', 'run_1', 'restaurant.reserve', now() + interval '1 day', '{"field":"status","op":"equals","value":"cancelled"}') $$,
  'an effect is kept'
);
SELECT throws_ok(
  $$ UPDATE robotelos_goal_effects SET undone_at = now() WHERE key = 'booking/R-1' $$,
  '23514', NULL, 'an effect is undone only together with its successor'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_goal_effects (account_id, key, goal_id, run_id, capability, valid_until, undone_when)
     VALUES ('acct_1', 'booking/R-2', 'goal_none', 'run_1', 'restaurant.reserve', now(), '{}') $$,
  '23503', NULL, 'an effect belongs to a goal that exists'
);

SELECT * FROM finish();
ROLLBACK;
