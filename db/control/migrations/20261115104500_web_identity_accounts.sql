-- Robotelos-owned OIDC identity records, reusing the SaaS account and membership
-- columns as closely as possible while replacing auth.users with robotelos_users.

CREATE TABLE IF NOT EXISTS robotelos_web_sessions (
    token TEXT PRIMARY KEY,
    data BYTEA NOT NULL,
    expiry TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS robotelos_web_sessions_expiry_idx ON robotelos_web_sessions (expiry);

CREATE TABLE IF NOT EXISTS robotelos_users (
    user_id UUID PRIMARY KEY,
    email VARCHAR(320) NOT NULL,
    display_name TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS robotelos_external_identities (
    issuer TEXT NOT NULL,
    subject TEXT NOT NULL,
    user_id UUID NOT NULL REFERENCES robotelos_users(user_id) ON DELETE CASCADE,
    email VARCHAR(320) NOT NULL,
    email_verified BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_authenticated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (issuer, subject)
);
CREATE INDEX IF NOT EXISTS robotelos_external_identities_user_idx ON robotelos_external_identities (user_id);

CREATE TABLE IF NOT EXISTS roles (
    name VARCHAR(50) PRIMARY KEY,
    hierarchy_level INT NOT NULL CHECK (hierarchy_level > 0),
    UNIQUE (hierarchy_level)
);
INSERT INTO roles (name, hierarchy_level) VALUES
    ('owner', 1),
    ('maintainer', 2),
    ('developer', 3),
    ('reporter', 4),
    ('operator', 5)
ON CONFLICT (name) DO NOTHING;

CREATE TABLE IF NOT EXISTS accounts (
    id UUID PRIMARY KEY,
    primary_owner_user_id UUID NOT NULL REFERENCES robotelos_users(user_id) ON DELETE CASCADE,
    name VARCHAR(255) NOT NULL,
    slug TEXT UNIQUE,
    email VARCHAR(320) UNIQUE,
    is_personal_account BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    updated_by UUID REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    picture_url VARCHAR(1000),
    public_data JSONB NOT NULL DEFAULT '{}'::jsonb,
    CHECK ((is_personal_account AND slug IS NULL) OR (NOT is_personal_account AND slug IS NOT NULL))
);
CREATE INDEX IF NOT EXISTS ix_accounts_primary_owner_user_id ON accounts (primary_owner_user_id);
CREATE INDEX IF NOT EXISTS ix_accounts_is_personal_account ON accounts (is_personal_account);
CREATE UNIQUE INDEX IF NOT EXISTS unique_personal_account ON accounts (primary_owner_user_id)
    WHERE is_personal_account = true;

CREATE TABLE IF NOT EXISTS accounts_memberships (
    user_id UUID NOT NULL REFERENCES robotelos_users(user_id) ON DELETE CASCADE,
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    account_role VARCHAR(50) NOT NULL REFERENCES roles(name),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    updated_by UUID REFERENCES robotelos_users(user_id) ON DELETE SET NULL,
    PRIMARY KEY (user_id, account_id)
);
CREATE INDEX IF NOT EXISTS ix_accounts_memberships_account_id ON accounts_memberships (account_id);
CREATE INDEX IF NOT EXISTS ix_accounts_memberships_user_id ON accounts_memberships (user_id);
CREATE INDEX IF NOT EXISTS ix_accounts_memberships_account_role ON accounts_memberships (account_role);

ALTER TABLE robotelos_users ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_users FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS robotelos_users_self ON robotelos_users;
CREATE POLICY robotelos_users_self ON robotelos_users
    USING (user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid)
    WITH CHECK (user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid);
DROP POLICY IF EXISTS robotelos_users_project_members ON robotelos_users;
CREATE POLICY robotelos_users_project_members ON robotelos_users FOR SELECT
    USING (
        EXISTS (
            SELECT 1 FROM accounts_memberships m
            WHERE m.user_id = robotelos_users.user_id
              AND m.account_id = NULLIF(current_setting('robotelos.account_id', true), '')::uuid
        )
    );

ALTER TABLE robotelos_external_identities ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_external_identities FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS robotelos_external_identities_self ON robotelos_external_identities;
CREATE POLICY robotelos_external_identities_self ON robotelos_external_identities
    USING (
        user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid
        OR (issuer = NULLIF(current_setting('robotelos.oidc_issuer', true), '')
            AND subject = NULLIF(current_setting('robotelos.oidc_subject', true), ''))
    )
    WITH CHECK (
        user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid
        AND issuer = NULLIF(current_setting('robotelos.oidc_issuer', true), '')
        AND subject = NULLIF(current_setting('robotelos.oidc_subject', true), '')
    );

ALTER TABLE accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE accounts FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS accounts_member_read ON accounts;
CREATE POLICY accounts_member_read ON accounts FOR SELECT
    USING (
        primary_owner_user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid
        OR EXISTS (
            SELECT 1 FROM accounts_memberships m
            WHERE m.account_id = accounts.id
              AND m.user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid
        )
    );
DROP POLICY IF EXISTS accounts_owner_create ON accounts;
CREATE POLICY accounts_owner_create ON accounts FOR INSERT
    WITH CHECK (primary_owner_user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid);

ALTER TABLE accounts_memberships ENABLE ROW LEVEL SECURITY;
ALTER TABLE accounts_memberships FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS accounts_memberships_self_read ON accounts_memberships;
CREATE POLICY accounts_memberships_self_read ON accounts_memberships FOR SELECT
    USING (user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid);
DROP POLICY IF EXISTS accounts_memberships_selected_account_read ON accounts_memberships;
CREATE POLICY accounts_memberships_selected_account_read ON accounts_memberships FOR SELECT
    USING (account_id = NULLIF(current_setting('robotelos.account_id', true), '')::uuid);
DROP POLICY IF EXISTS accounts_memberships_owner_create ON accounts_memberships;
CREATE POLICY accounts_memberships_owner_create ON accounts_memberships FOR INSERT
    WITH CHECK (
        user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid
        AND EXISTS (
            SELECT 1 FROM accounts a
            WHERE a.id = accounts_memberships.account_id
              AND a.primary_owner_user_id = NULLIF(current_setting('robotelos.user_id', true), '')::uuid
        )
    );

GRANT SELECT, INSERT, UPDATE ON robotelos_users TO robotelos_app;
GRANT SELECT, INSERT, UPDATE ON robotelos_external_identities TO robotelos_app;
GRANT SELECT ON roles TO robotelos_app;
GRANT SELECT, INSERT ON accounts TO robotelos_app;
GRANT SELECT, INSERT ON accounts_memberships TO robotelos_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON robotelos_web_sessions TO robotelos_app;
