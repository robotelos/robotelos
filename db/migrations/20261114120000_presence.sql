-- Presence: who is listening to a conversation right now
-- (docs/architecture/protocol-slice-multimodal.md, part A).
--
-- A protocol server writes one row per live subscription of a client that can receive
-- ephemeral frames, renews it while the subscription lives and removes it when it ends.
-- A row that is not renewed expires: lease_until is in the past and readers ignore it.
-- The engine reads the rows before it spends a model call on a progress message, so
-- that nothing is written when nobody listens.
--
-- The table is UNLOGGED: it is not written to the write-ahead log, which makes the steady
-- renewal of leases cheap. A crash of the database empties it, and the servers write
-- their listeners again at the next renewal. It is not replicated to standbys, so
-- presence is always read from the primary (ADR 0003, replica read rules).
--
-- Rows hold ids and flags only, no content. They are transient, so they are not part
-- of any retention class. account_id is the conversation's home account, as everywhere:
-- the application sees its own account's rows, the engine reads across accounts.

CREATE UNLOGGED TABLE IF NOT EXISTS robotelos_presence (
    conversation_id text NOT NULL,
    connection_id text NOT NULL,
    account_id text NOT NULL,
    client_kind text NOT NULL DEFAULT '',
    ephemeral boolean NOT NULL DEFAULT false,
    lease_until timestamptz NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (conversation_id, connection_id)
);

CREATE INDEX IF NOT EXISTS robotelos_presence_lease ON robotelos_presence (lease_until);

GRANT SELECT, INSERT, UPDATE, DELETE ON robotelos_presence TO robotelos_app;
GRANT SELECT ON robotelos_presence TO robotelos_engine;

ALTER TABLE robotelos_presence ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_presence FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS account_isolation ON robotelos_presence;
CREATE POLICY account_isolation ON robotelos_presence FOR ALL TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')))
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));

-- The engine only reads presence: it never writes it.
DROP POLICY IF EXISTS engine_read ON robotelos_presence;
CREATE POLICY engine_read ON robotelos_presence FOR SELECT TO robotelos_engine USING (true);
