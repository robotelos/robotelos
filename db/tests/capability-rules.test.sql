-- pgTAP: which person may use which capability (migration 20270120100000).

BEGIN;

SELECT plan(11);

SELECT col_is_pk('robotelos_capability_policies', 'account_id', 'an account has one policy');
SELECT col_is_pk('robotelos_capability_rules', ARRAY['account_id', 'version', 'rule_id'], 'a rule belongs to a version of the policy');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relname IN ('robotelos_capability_policies', 'robotelos_capability_rules')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced'
);
SELECT table_privs_are('robotelos_capability_policies', 'robotelos_engine', ARRAY['SELECT'], 'the engine only reads the policy');
SELECT table_privs_are('robotelos_capability_rules', 'robotelos_engine', ARRAY['SELECT'], 'the engine only reads the rules');
SELECT table_privs_are('robotelos_capability_rules', 'robotelos_app', ARRAY[]::text[], 'the application does not see the rules');

INSERT INTO robotelos_capability_policies (account_id, version) VALUES ('acct_1', 2);
INSERT INTO robotelos_capability_rules (account_id, version, rule_id, effect) VALUES ('acct_1', 2, 'everyone', 'ALLOW');

SELECT throws_ok($$ UPDATE robotelos_capability_policies SET version = 1 WHERE account_id = 'acct_1' $$, '23514', NULL, 'a policy never goes back');
SELECT lives_ok($$ UPDATE robotelos_capability_policies SET version = 3 WHERE account_id = 'acct_1' $$, 'a policy goes on');
SELECT throws_ok($$ UPDATE robotelos_capability_rules SET effect = 'DENY' $$, '23514', NULL, 'a rule is never changed');
SELECT throws_ok(
  $$ INSERT INTO robotelos_capability_rules (account_id, version, rule_id, effect, tool) VALUES ('acct_1', 3, 'half', 'ALLOW', 't') $$,
  '23514', NULL, 'a rule that names a tool names its server'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_capability_rules (account_id, version, rule_id, effect) VALUES ('acct_1', 3, 'default:tool', 'ALLOW') $$,
  '23514', NULL, 'a stored rule cannot take the name of a default'
);

SELECT * FROM finish();
ROLLBACK;
