-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- One-time links to the credential intake (ADR 0016, decision 13). A person who may manage models asks for a link; a
-- language model or a script that asked never sees the value, because the value is typed by a person on the page of
-- the link. The link is a random token that only its hash is stored of, it is bound to an account and a secret
-- reference, it expires, and it works once: the row is marked used in the same transaction that stores the value.
--
-- The page of the link is opened by someone who is not signed in, so the policies let a transaction that knows the
-- token (robotelos.link_token_hash, the way an invitation is previewed) see and spend the one row it names, and let an
-- account's own transactions see and create theirs. Nothing here holds a credential value.

CREATE TABLE IF NOT EXISTS credential_links (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    -- Which secret the link writes: the reference, never a value.
    secret_ref text NOT NULL,
    token_hash bytea NOT NULL UNIQUE,
    -- The member who asked. Spending the link acts as this user, with the permission checked again at that moment.
    created_by uuid REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    used_at timestamptz,
    CONSTRAINT credential_links_token_hash_length CHECK (octet_length(token_hash) = 32),
    CONSTRAINT credential_links_secret_ref_is_a_reference CHECK (secret_ref ~ '^secret://[a-z0-9][a-z0-9._/-]{0,200}$'),
    CONSTRAINT credential_links_expiry_after_creation CHECK (expires_at > created_at)
);
CREATE INDEX IF NOT EXISTS ix_credential_links_account ON credential_links (account_id, created_at DESC);

ALTER TABLE credential_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE credential_links FORCE ROW LEVEL SECURITY;

-- The token's hash, as the transaction that opens the link states it.
CREATE OR REPLACE FUNCTION robotelos_link_token_hash() RETURNS bytea
    LANGUAGE sql STABLE
AS $$ SELECT decode(NULLIF(current_setting('robotelos.link_token_hash', true), ''), 'hex') $$;

DROP POLICY IF EXISTS credential_links_select ON credential_links;
CREATE POLICY credential_links_select ON credential_links FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) OR token_hash = (SELECT robotelos_link_token_hash()));
-- A link is created for an account by a member who may manage what the reference names; today that is models.
DROP POLICY IF EXISTS credential_links_insert ON credential_links;
CREATE POLICY credential_links_insert ON credential_links FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT robotelos_account_id())
                AND created_by = NULLIF(current_setting('robotelos.user_id', true), '')::uuid
                AND robotelos_has_permission(account_id, 'models.manage'));
-- Only the holder of the token spends a link, and only used_at changes (the column grant).
DROP POLICY IF EXISTS credential_links_spend ON credential_links;
CREATE POLICY credential_links_spend ON credential_links FOR UPDATE TO robotelos_app
    USING (token_hash = (SELECT robotelos_link_token_hash()) AND used_at IS NULL)
    WITH CHECK (token_hash = (SELECT robotelos_link_token_hash()));

GRANT SELECT, INSERT ON credential_links TO robotelos_app;
GRANT UPDATE (used_at) ON credential_links TO robotelos_app;
