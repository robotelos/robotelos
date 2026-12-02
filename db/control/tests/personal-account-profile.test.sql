-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

BEGIN;

SELECT plan(2);

SELECT ok(
    EXISTS (
        SELECT 1 FROM pg_policies
        WHERE tablename = 'accounts' AND policyname = 'accounts_personal_owner_profile'
    ),
    'personal account owners may update their profile'
);

SELECT ok(
    has_table_privilege('robotelos_app', 'accounts', 'UPDATE'),
    'robotelos_app may update accounts'
);

SELECT * FROM finish();
ROLLBACK;