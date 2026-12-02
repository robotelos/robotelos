-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

ALTER TABLE robotelos_users
    ADD COLUMN IF NOT EXISTS active_account_id UUID;

DO $$
BEGIN
    ALTER TABLE robotelos_users
        ADD CONSTRAINT robotelos_users_active_account_fk
        FOREIGN KEY (active_account_id) REFERENCES accounts(id) ON DELETE SET NULL;
EXCEPTION
    WHEN duplicate_object THEN NULL;
END
$$;

UPDATE robotelos_users u
SET active_account_id = a.id,
    updated_at = now()
FROM accounts a
JOIN accounts_memberships m ON m.account_id = a.id
WHERE m.user_id = u.user_id
  AND a.is_personal_account
  AND u.active_account_id IS NULL;
