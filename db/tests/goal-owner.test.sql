-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: every run, goal and standing goal records its owner (migration 20270119100000, ADR 0065).

BEGIN;

SELECT plan(19);

SELECT has_column('robotelos_engine_runs', 'owner_environment');
SELECT has_column('robotelos_engine_runs', 'owner_agent');
SELECT has_column('robotelos_engine_runs', 'owner_principal');
SELECT has_column('robotelos_goals', 'owner_principal');
SELECT has_column('robotelos_standing_goals', 'owner_principal');
SELECT has_index('robotelos_engine_runs', 'robotelos_engine_runs_by_owner', 'runs are found by owner');
SELECT has_index('robotelos_goals', 'robotelos_goals_by_owner', 'goals are found by owner');
SELECT has_index('robotelos_standing_goals', 'robotelos_standing_goals_by_owner', 'standing goals are found by owner');

SELECT lives_ok($$INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request)
                 VALUES ('run_owner_none', 'acct_o', 'conv_o', '{}')$$, 'work asked without a principal has no owner');
SELECT lives_ok($$INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, owner_environment, owner_agent, owner_principal)
                 VALUES ('run_owner_all', 'acct_o', 'conv_o', '{}', 'prod', 'concierge', 'user:ada')$$, 'an owner has environment, agent and principal');
SELECT lives_ok($$INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, owner_environment, owner_agent, owner_principal)
                 VALUES ('run_owner_noenv', 'acct_o', 'conv_o', '{}', '', 'concierge', 'user:ada')$$, 'an installation may state no environment');
SELECT lives_ok($$INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, owner_agent, owner_principal)
                 VALUES ('run_owner_old', 'acct_o', 'conv_o', '{}', 'concierge', 'user:ada')$$,
                'an owner filled before its environment is known waits for the engine to fill it');
SELECT throws_ok($$INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, owner_principal)
                 VALUES ('run_owner_half', 'acct_o', 'conv_o', '{}', 'user:ada')$$, '23514', NULL, 'a principal without an agent is no owner');
SELECT throws_ok($$INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, owner_environment, owner_agent)
                 VALUES ('run_owner_noprincipal', 'acct_o', 'conv_o', '{}', 'prod', 'concierge')$$, '23514', NULL, 'an agent without a principal is no owner');
SELECT throws_ok($$INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, owner_environment, owner_agent, owner_principal)
                 VALUES ('run_owner_empty', 'acct_o', 'conv_o', '{}', 'prod', 'concierge', '')$$, '23514', NULL, 'an empty principal is no owner');
SELECT throws_ok($$INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, owner_environment, owner_agent, owner_principal)
                 VALUES ('run_owner_longenv', 'acct_o', 'conv_o', '{}', repeat('e', 65), 'concierge', 'user:ada')$$, '23514', NULL,
                 'the environment has the limit of the instance table');
SELECT throws_ok($$INSERT INTO robotelos_goals (goal_id, account_id, conversation_id, objective, criteria, status, revision, definition_revision, owner_principal)
                 VALUES ('goal_owner_half', 'acct_o', 'conv_o', 'x', '[]', 'PROPOSED', 1, 1, 'user:ada')$$, '23514', NULL, 'a goal checks its owner too');
SELECT throws_ok($$INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, request, every_seconds, next_slot_at, until_at, owner_principal)
                 VALUES ('standing_owner_half', 'acct_o', 'conv_o', '{}', 60, now(), now() + interval '1 day', 'user:ada')$$, '23514', NULL,
                 'a standing goal checks its owner too');
SELECT is((SELECT count(*)::int FROM robotelos_engine_runs WHERE account_id = 'acct_o' AND owner_principal = 'user:ada'), 3,
          'the runs of one owner are found by the owner');

SELECT * FROM finish();
ROLLBACK;
