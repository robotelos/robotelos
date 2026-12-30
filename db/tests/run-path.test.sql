-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: a run records the path its person came by, and the broker reads who the one run set on its transaction acts for (migration
-- 20270122110000, ADR 0060).

BEGIN;

SELECT plan(14);

SELECT has_column('robotelos_engine_runs', 'owner_via');
SELECT has_role('robotelos_broker');
SELECT is((SELECT rolcanlogin OR rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = 'robotelos_broker'), false, 'the broker role cannot log in or pass row level security');
SELECT table_privs_are('robotelos_engine_runs', 'robotelos_broker', ARRAY[]::text[], 'the broker has no right on the whole table');
SELECT column_privs_are('robotelos_engine_runs', 'owner_via', 'robotelos_broker', ARRAY['SELECT'], 'the broker reads the path');
SELECT column_privs_are('robotelos_engine_runs', 'request', 'robotelos_broker', ARRAY[]::text[], 'the broker does not read what was asked');
SELECT column_privs_are('robotelos_engine_runs', 'plan', 'robotelos_broker', ARRAY[]::text[], 'the broker does not read the plan');

SELECT lives_ok($$INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, owner_environment, owner_agent, owner_principal, owner_via)
                 VALUES ('run_path_a', 'acct_p', 'conv_p', '{}', 'dev', 'concierge', 'user:ada', 'direct'),
                        ('run_path_b', 'acct_p', 'conv_p', '{}', 'dev', 'concierge', 'user:bob', 'gateway:portal'),
                        ('run_path_old', 'acct_p', 'conv_p', '{}', 'dev', 'concierge', 'user:cleo', NULL)$$, 'a run records the path, or that it is not known');
SELECT throws_ok($$INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, owner_environment, owner_agent, owner_principal, owner_via)
                 VALUES ('run_path_empty', 'acct_p', 'conv_p', '{}', 'dev', 'concierge', 'user:ada', '')$$, '23514', NULL, 'an empty path is refused');
SELECT throws_ok($$INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, owner_via)
                 VALUES ('run_path_nobody', 'acct_p', 'conv_p', '{}', 'direct')$$, '23514', NULL, 'a path without a person is refused');

SET LOCAL ROLE robotelos_broker;
SELECT is((SELECT count(*)::int FROM robotelos_engine_runs), 0, 'without a run on the transaction the broker sees none');
SELECT set_config('robotelos.run_id', 'run_path_b', true);
SELECT results_eq($$SELECT owner_principal, owner_via FROM robotelos_engine_runs$$, $$VALUES ('user:bob', 'gateway:portal')$$, 'the broker sees the run that is set and no other');
SELECT throws_ok($$SELECT request FROM robotelos_engine_runs$$, '42501', NULL, 'the broker cannot select a request');
SELECT throws_ok($$UPDATE robotelos_engine_runs SET owner_via = 'direct'$$, '42501', NULL, 'the broker cannot change a run');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
