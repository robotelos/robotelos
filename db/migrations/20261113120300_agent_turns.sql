-- The agent turn queue (slice 3, step 4).
--
-- A turn is queued in the same transaction that caused it (a committed message, an
-- answered approval), so "persist the dispatch intent before the external
-- execution" holds: if the process dies after the commit, the turn is still
-- queued. A worker claims it with a lease; if the worker dies, the lease expires
-- and another worker claims it again. The result and the completion are written
-- in one transaction, and the unique key below makes a duplicate impossible.

CREATE TABLE IF NOT EXISTS robotelos_agent_turns (
    turn_id text PRIMARY KEY,
    account_id text NOT NULL,
    conversation_id text NOT NULL REFERENCES robotelos_conversations (conversation_id),
    kind text NOT NULL CHECK (kind IN ('reply', 'resume')),
    participant_id text NOT NULL,
    agent_id text NOT NULL,
    trigger_event_id text NOT NULL,
    history_up_to bigint NOT NULL,
    resume json,
    status text NOT NULL DEFAULT 'ENQUEUED' CHECK (status IN ('ENQUEUED', 'CLAIMED', 'DONE')),
    owner text NOT NULL DEFAULT '',
    lease_until timestamptz,             -- the database clock decides, so replicas with skewed clocks agree
    attempts integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (conversation_id, trigger_event_id, kind)
) WITH (fillfactor = 70);

-- The claim query reads only turns that can still be claimed.
CREATE INDEX IF NOT EXISTS robotelos_agent_turns_claim_idx
    ON robotelos_agent_turns (created_at, turn_id)
    WHERE status IN ('ENQUEUED', 'CLAIMED');

-- The application queues and completes turns inside its account-scoped
-- transactions. The worker claims and extends them across accounts.
GRANT SELECT, INSERT, UPDATE ON robotelos_agent_turns TO robotelos_app;
GRANT SELECT, UPDATE ON robotelos_agent_turns TO robotelos_worker;

ALTER TABLE robotelos_agent_turns ENABLE ROW LEVEL SECURITY;
ALTER TABLE robotelos_agent_turns FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS account_isolation ON robotelos_agent_turns;
CREATE POLICY account_isolation ON robotelos_agent_turns FOR ALL TO robotelos_app
    USING (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')))
    WITH CHECK (account_id = (SELECT NULLIF(current_setting('robotelos.account_id', true), '')));
