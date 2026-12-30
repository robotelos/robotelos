-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: goals are marked for publication at the commit of their change, and clients know them by handles (migration 20270122110000,
-- ADR 0064).

BEGIN;

SELECT plan(13);

SELECT has_table('robotelos_goal_marks');
SELECT has_table('robotelos_goal_handles');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relname IN ('robotelos_goal_marks', 'robotelos_goal_handles')
        AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced'
);
SELECT table_privs_are('robotelos_goal_marks', 'robotelos_app', ARRAY['SELECT', 'INSERT', 'UPDATE'], 'the application marks what it changes');
SELECT table_privs_are('robotelos_goal_handles', 'robotelos_engine', ARRAY['SELECT', 'INSERT'], 'a handle is made once and never changed');
SELECT table_privs_are('robotelos_goal_handles', 'robotelos_app', ARRAY[]::text[], 'the application reads no handle');

INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, owner_environment, owner_agent, owner_principal)
VALUES ('run_a', 'acct_a', 'conv_a', '{}', 'prod', 'assistant', 'alice'),
       ('run_old', 'acct_a', 'conv_a', '{}', NULL, NULL, NULL);
SELECT is_empty('SELECT 1 FROM robotelos_goal_marks', 'nothing is marked before the commit');
SET CONSTRAINTS ALL IMMEDIATE;
SELECT results_eq('SELECT principal, version, published FROM robotelos_goal_marks', $$ VALUES ('alice', 1::bigint, 0::bigint) $$,
  'the owner is marked, work without an owner is not');
UPDATE robotelos_engine_runs SET status = 'PAUSED' WHERE run_id = 'run_a';
SELECT results_eq('SELECT version FROM robotelos_goal_marks', ARRAY[2::bigint], 'a change raises the version');
UPDATE robotelos_engine_runs SET updated_at = now() WHERE run_id = 'run_a';
SELECT results_eq('SELECT version FROM robotelos_goal_marks', ARRAY[2::bigint], 'a heartbeat is no change');

SET LOCAL ROLE robotelos_app;
SELECT set_config('robotelos.account_id', 'acct_b', true);
SELECT is_empty('SELECT 1 FROM robotelos_goal_marks', 'an account sees no mark of another');
RESET ROLE;

-- A role that can change what marks an owner can mark: otherwise the trigger fails its transaction.
SELECT is_empty(
  $$ SELECT r.rolname, t.name FROM pg_roles r
      CROSS JOIN (VALUES ('robotelos_engine_runs'), ('robotelos_goals'), ('robotelos_standing_goals'), ('robotelos_engine_operations'),
        ('robotelos_engine_waits'), ('robotelos_engine_commands'), ('robotelos_standing_slots'), ('robotelos_assistant_instances')) AS t (name)
     WHERE r.rolname LIKE 'robotelos\_%' AND NOT r.rolsuper
       AND (has_any_column_privilege(r.rolname, t.name, 'INSERT') OR has_any_column_privilege(r.rolname, t.name, 'UPDATE'))
       AND NOT (has_table_privilege(r.rolname, 'robotelos_goal_marks', 'INSERT') AND has_table_privilege(r.rolname, 'robotelos_goal_marks', 'UPDATE')
         AND (t.name NOT IN ('robotelos_engine_operations', 'robotelos_engine_waits', 'robotelos_engine_commands')
           OR has_column_privilege(r.rolname, 'robotelos_engine_runs', 'owner_principal', 'SELECT'))
         AND (t.name <> 'robotelos_standing_slots' OR has_column_privilege(r.rolname, 'robotelos_standing_goals', 'owner_principal', 'SELECT'))) $$,
  'every writer of a marked table can mark'
);

SELECT has_trigger('robotelos_conversation_events', 'robotelos_mark_goals_of_segment', 'a successor segment marks the goals');

SELECT * FROM finish();
ROLLBACK;
