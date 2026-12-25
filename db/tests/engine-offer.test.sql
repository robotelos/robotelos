-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: what the engine offers (migration 20270111100000).

BEGIN;

SELECT plan(8);

SELECT has_table('robotelos_engine_offer');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname = 'robotelos_engine_offer' AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced'
);
SELECT table_privs_are('robotelos_engine_offer', 'robotelos_app', ARRAY['SELECT'], 'the application only reads the offer');
SELECT table_privs_are('robotelos_engine_offer', 'robotelos_engine', ARRAY['SELECT', 'INSERT', 'UPDATE'], 'the engine writes the offer');
SELECT policies_are('robotelos_engine_offer', ARRAY['engine_all', 'app_reads']);

INSERT INTO robotelos_engine_offer (capabilities) VALUES ('["reminder.create"]');
SELECT throws_ok(
  $$ INSERT INTO robotelos_engine_offer (capabilities) VALUES ('[]') $$,
  '23505', NULL, 'there is one offer'
);
SELECT throws_ok(
  $$ UPDATE robotelos_engine_offer SET capabilities = '{}' $$,
  '23514', NULL, 'the offer is a list'
);

SET LOCAL ROLE robotelos_app;
SELECT results_eq('SELECT capabilities->>0 FROM robotelos_engine_offer', ARRAY['reminder.create'], 'the application reads the offer without an account');
RESET ROLE;

SELECT * FROM finish();
ROLLBACK;
