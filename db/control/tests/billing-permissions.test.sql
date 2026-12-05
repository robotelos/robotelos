-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- pgTAP: billing.read and billing.manage (migration 20261205090000, ADR 0038 slice S3).

BEGIN;

SELECT plan(3);

SELECT results_eq(
  $$ SELECT role::text FROM role_permissions WHERE permission = 'billing.read' ORDER BY role $$,
  $$ VALUES ('maintainer'), ('owner') $$,
  'billing.read belongs to owners and maintainers only');

SELECT results_eq(
  $$ SELECT role::text FROM role_permissions WHERE permission = 'billing.manage' ORDER BY role $$,
  $$ VALUES ('owner') $$,
  'billing.manage belongs to owners only: a plan change moves money');

SELECT table_privs_are('usage_allowances', 'robotelos_control', ARRAY['SELECT', 'INSERT', 'UPDATE', 'DELETE'],
  'the control role removes the allowance row that a plan replaces');

SELECT * FROM finish();
ROLLBACK;
