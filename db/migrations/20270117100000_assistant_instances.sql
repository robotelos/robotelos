-- One assistant per account, environment, agent and verified principal, with one primary conversation (ADR 0063,
-- robotelos/robotelos#593).
--
--   * The row names the first segment of the primary conversation; the server follows its successors (ADR 0004).
--   * The primary key makes concurrent first calls of two devices create one conversation: the second insert waits for
--     the first to commit and then finds its row.
--   * Row level security: the account's rows only, as for the conversations. When the retention role purges a segment it
--     moves the row to the segment's successor, or deletes it when there is none; the store also replaces a row whose
--     conversation is gone.

CREATE TABLE IF NOT EXISTS robotelos_assistant_instances (
    account_id      text        NOT NULL,
    environment     text        NOT NULL,
    agent_id        text        NOT NULL,
    principal       text        NOT NULL,
    conversation_id text        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT robotelos_assistant_instances_pkey PRIMARY KEY (account_id, environment, agent_id, principal),
    CONSTRAINT robotelos_assistant_instances_agent CHECK (char_length(agent_id) BETWEEN 1 AND 256),
    CONSTRAINT robotelos_assistant_instances_principal CHECK (char_length(principal) BETWEEN 1 AND 512),
    CONSTRAINT robotelos_assistant_instances_environment CHECK (char_length(environment) <= 64)
);

GRANT SELECT, INSERT, UPDATE ON robotelos_assistant_instances TO robotelos_app;
GRANT SELECT, UPDATE, DELETE ON robotelos_assistant_instances TO robotelos_retention;

ALTER TABLE robotelos_assistant_instances ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_assistant_instances FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS account_isolation ON robotelos_assistant_instances;
CREATE POLICY account_isolation ON robotelos_assistant_instances FOR ALL TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')))
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
DROP POLICY IF EXISTS retention_all ON robotelos_assistant_instances;
CREATE POLICY retention_all ON robotelos_assistant_instances FOR ALL TO robotelos_retention USING (true) WITH CHECK (true);
