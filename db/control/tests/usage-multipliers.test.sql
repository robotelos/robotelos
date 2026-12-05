-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: usage_multipliers (migration 20261204140000, ADR 0038, plan task U3.1).

BEGIN;

SELECT plan(9);

SELECT has_table('usage_multipliers');
SELECT col_is_pk('usage_multipliers', ARRAY['provider', 'model']);
SELECT results_eq($$ SELECT provider, model, num, den FROM usage_multipliers $$, $$ VALUES ('*', '*', 1::bigint, 1000::bigint) $$,
  'an installation starts with one credit per thousand tokens');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
      AND c.relname = 'usage_multipliers' AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced');
SELECT policies_are('usage_multipliers', ARRAY['control_all']);
SELECT table_privs_are('usage_multipliers', 'robotelos_app', ARRAY[]::text[], 'an account login reaches no multiplier');

SET LOCAL ROLE robotelos_control;
SELECT lives_ok($$ INSERT INTO usage_multipliers (provider, model, num, den) VALUES ('openai', 'gpt-x', 5, 1000) $$, 'the control role sets a multiplier');
SELECT throws_ok($$ INSERT INTO usage_multipliers (provider, model, num, den) VALUES ('openai', 'gpt-y', 1, 0) $$, '23514', NULL, 'a denominator of zero is refused');
SELECT throws_ok($$ INSERT INTO usage_multipliers (provider, model, num, den) VALUES ('openai', '', 1, 1) $$, '23514', NULL, 'an empty model is refused');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
