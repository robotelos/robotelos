-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: one assistant per account, environment, agent and verified principal (migration 20270117100000, ADR 0063).

BEGIN;

SELECT plan(10);

SELECT has_table('robotelos_assistant_instances');
SELECT col_is_pk('robotelos_assistant_instances', ARRAY['account_id', 'environment', 'agent_id', 'principal']);
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname = 'robotelos_assistant_instances' AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced'
);
SELECT table_privs_are('robotelos_assistant_instances', 'robotelos_app', ARRAY['SELECT', 'INSERT', 'UPDATE'], 'the application finds and records assistants');
SELECT table_privs_are('robotelos_assistant_instances', 'robotelos_retention', ARRAY['SELECT', 'UPDATE', 'DELETE'], 'retention moves or forgets an assistant');
SELECT policies_are('robotelos_assistant_instances', ARRAY['account_isolation', 'retention_all']);

INSERT INTO robotelos_assistant_instances (account_id, environment, agent_id, principal, conversation_id) VALUES
  ('acct_a', 'prod', 'assistant', 'alice', 'conv_a'),
  ('acct_b', 'prod', 'assistant', 'alice', 'conv_b');
SELECT throws_ok(
  $$ INSERT INTO robotelos_assistant_instances (account_id, environment, agent_id, principal, conversation_id)
     VALUES ('acct_a', 'prod', 'assistant', 'alice', 'conv_other') $$,
  '23505', NULL, 'one assistant has one conversation'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_assistant_instances (account_id, environment, agent_id, principal, conversation_id)
     VALUES ('acct_a', 'prod', '', 'alice', 'conv_c') $$,
  '23514', NULL, 'an assistant names its agent'
);

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', 'acct_a', true);
SELECT results_eq('SELECT conversation_id FROM robotelos_assistant_instances', ARRAY['conv_a'], 'an account sees its own assistants only');
SELECT throws_ok(
  $$ INSERT INTO robotelos_assistant_instances (account_id, environment, agent_id, principal, conversation_id)
     VALUES ('acct_b', 'prod', 'assistant', 'bob', 'conv_d') $$,
  '42501', NULL, 'an account cannot record an assistant of another'
);
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
