-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

BEGIN;

SELECT plan(2);

SELECT has_column('robotelos_users', 'active_account_id', 'users store their preferred active account');
SELECT ok(
    EXISTS (
        SELECT 1
        FROM pg_constraint c
        JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY(c.conkey)
        WHERE c.conrelid = 'robotelos_users'::regclass
          AND c.contype = 'f'
          AND a.attname = 'active_account_id'
          AND c.confrelid = 'accounts'::regclass
    ),
    'active account preference references a Robotelos account'
);

SELECT * FROM finish();
ROLLBACK;
