-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: allowances (migrations 20261221110000 and 20270101100000).

BEGIN;

SELECT plan(14);

SELECT has_table('robotelos_allowances');
SELECT has_table('robotelos_allowance_uses');
SELECT is_empty(
  $$ SELECT c.relname FROM pg_class c
      WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r'
        AND c.relname IN ('robotelos_allowances', 'robotelos_allowance_uses') AND NOT (c.relrowsecurity AND c.relforcerowsecurity) $$,
  'row level security is enabled and forced'
);
SELECT table_privs_are('robotelos_allowances', 'robotelos_app', ARRAY['SELECT'], 'the application reads and does not write an allowance');
SELECT column_privs_are('robotelos_allowances', 'revoked_at', 'robotelos_app', ARRAY['SELECT', 'UPDATE'], 'the application may revoke, and only revoke');
SELECT table_privs_are('robotelos_allowance_uses', 'robotelos_app', ARRAY['SELECT'], 'the application only reads the uses');

INSERT INTO robotelos_allowances (allowance_id, account_id, principal_id, capability, conds, valid_until, max_uses)
VALUES ('alw_1', 'acct_1', 'p_1', 'shop.order.place', '[{"field":"price","op":"lte","value":800}]', now() + interval '1 day', 1);

SELECT throws_ok(
  $$ INSERT INTO robotelos_allowances (allowance_id, account_id, principal_id, capability, valid_until, max_uses)
     VALUES ('alw_far', 'acct_1', 'p_1', 'x', now() + interval '500 days', 1) $$,
  '23514', NULL, 'an allowance cannot reach further than the horizon'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_allowances (allowance_id, account_id, principal_id, capability, valid_until, max_uses)
     VALUES ('alw_none', 'acct_1', 'p_1', 'x', now() + interval '1 day', 0) $$,
  '23514', NULL, 'an allowance has at least one use'
);

UPDATE robotelos_allowances SET revoked_at = now() WHERE allowance_id = 'alw_1';
SELECT isnt((SELECT revoked_at FROM robotelos_allowances WHERE allowance_id = 'alw_1'), NULL, 'an allowance can be revoked');
SELECT throws_ok(
  $$ UPDATE robotelos_allowances SET revoked_at = NULL WHERE allowance_id = 'alw_1' $$,
  '23514', NULL, 'a revocation cannot be cleared'
);

INSERT INTO robotelos_allowance_uses (allowance_id, run_id, node_key, fingerprint, account_id) VALUES ('alw_1', 'run_1', 'await:order', 'f', 'acct_1');
SELECT throws_ok(
  $$ INSERT INTO robotelos_allowance_uses (allowance_id, run_id, node_key, fingerprint, account_id) VALUES ('alw_1', 'run_1', 'await:order', 'f', 'acct_1') $$,
  '23505', NULL, 'a use is counted once for a step and its fingerprint'
);

-- An allowance may name a standing goal whose rounds alone use it (20270101100000).
SELECT has_column('robotelos_allowances', 'standing_id', 'an allowance can name a standing goal');
INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, request, trigger_keys, next_slot_at, until_at)
VALUES ('std_alw', 'acct_1', 'conv_1', '{}', ARRAY['price/camera'], now() + interval '1 day', now() + interval '1 day');
SELECT lives_ok(
  $$ INSERT INTO robotelos_allowances (allowance_id, account_id, principal_id, capability, conds, valid_until, max_uses, standing_id)
     VALUES ('alw_std', 'acct_1', 'p_1', 'shop.order.place', '[]', now() + interval '1 day', 1, 'std_alw') $$,
  'an allowance names a standing goal'
);
SELECT throws_ok(
  $$ INSERT INTO robotelos_allowances (allowance_id, account_id, principal_id, capability, conds, valid_until, max_uses, standing_id)
     VALUES ('alw_nostd', 'acct_1', 'p_1', 'shop.order.place', '[]', now() + interval '1 day', 1, 'std_none') $$,
  '23503', NULL, 'an allowance cannot name a standing goal that does not exist'
);

SELECT * FROM finish();
ROLLBACK;
