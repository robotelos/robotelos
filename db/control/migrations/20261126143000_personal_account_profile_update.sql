-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Personal account owners may update their own profile fields (name, picture_url) through the application role.

DROP POLICY IF EXISTS accounts_personal_owner_profile ON accounts;
CREATE POLICY accounts_personal_owner_profile ON accounts FOR UPDATE
    USING (
        is_personal_account = true
        AND primary_owner_user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid
    )
    WITH CHECK (
        is_personal_account = true
        AND primary_owner_user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid
    );

GRANT UPDATE ON accounts TO robotelos_app;