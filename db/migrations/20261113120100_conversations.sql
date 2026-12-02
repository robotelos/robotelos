-- Conversation protocol store (slice 3). One row per conversation; its journal is
-- append-only. A command locks the conversation row, writes the next contiguous
-- sequence numbers, saves its receipt and commits, so commit order equals sequence
-- order and a reader never sees a gap. Events are stored as `json` (text), not
-- `jsonb`, so the bytes of an event survive a round trip.
--
-- Every table carries account_id, the home account of the conversation. Row level
-- security (migration 20261113120200) filters on it, so a connection that is working for one
-- account cannot read or write the rows of another, even if a query forgets a
-- condition.

-- head_seq changes with every command, so this row is updated constantly. A
-- fillfactor below 100 leaves room on the page for heap-only tuple updates, which
-- avoid index writes and are cleaned up cheaply.
CREATE TABLE IF NOT EXISTS robotelos_conversations (
    conversation_id text PRIMARY KEY,
    account_id text NOT NULL,
    head_seq bigint NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
) WITH (fillfactor = 70);

-- Which account a conversation belongs to. It is deliberately outside row level
-- security: to open a transaction in the right account, the store must first learn
-- the account from the conversation id. It reveals only that mapping.
CREATE TABLE IF NOT EXISTS robotelos_conversation_homes (
    conversation_id text PRIMARY KEY,
    account_id text NOT NULL
);

CREATE TABLE IF NOT EXISTS robotelos_conversation_events (
    conversation_id text NOT NULL REFERENCES robotelos_conversations (conversation_id),
    seq bigint NOT NULL,
    account_id text NOT NULL,
    event_id text NOT NULL,
    event_type text NOT NULL,
    state_key text,                      -- null for timeline events
    event json NOT NULL,                 -- the full protocol event
    origin text NOT NULL DEFAULT '',     -- principal that issued the command, empty for server events
    command_id text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (conversation_id, seq),
    UNIQUE (conversation_id, event_id)
);

-- The newest event of a state slot, and the tail of the timeline, are found through these.
CREATE INDEX IF NOT EXISTS robotelos_conversation_events_state_idx
    ON robotelos_conversation_events (conversation_id, event_type, state_key, seq DESC)
    WHERE state_key IS NOT NULL;
CREATE INDEX IF NOT EXISTS robotelos_conversation_events_timeline_idx
    ON robotelos_conversation_events (conversation_id, seq DESC)
    WHERE state_key IS NULL;

-- Authorization projection of participant state events.
CREATE TABLE IF NOT EXISTS robotelos_conversation_members (
    conversation_id text NOT NULL REFERENCES robotelos_conversations (conversation_id),
    participant_id text NOT NULL,
    account_id text NOT NULL,
    kind text NOT NULL,
    role text NOT NULL,
    membership text NOT NULL,
    agent_id text NOT NULL DEFAULT '',
    owner text NOT NULL DEFAULT '',
    PRIMARY KEY (conversation_id, participant_id)
);

-- Command idempotency: command_id is unique per (sender, conversation). The
-- conversation is the empty string for create_conversation. A receipt is
-- written in the same transaction as the events it describes. account_id is the
-- account the command ran in: the conversation's home account.
CREATE TABLE IF NOT EXISTS robotelos_command_receipts (
    sender text NOT NULL,
    conversation_id text NOT NULL,
    command_id text NOT NULL,
    account_id text NOT NULL,
    payload_digest text NOT NULL,
    receipt json NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (sender, conversation_id, command_id)
);

-- Agent turns waiting for a human decision.
CREATE TABLE IF NOT EXISTS robotelos_pending_approvals (
    conversation_id text NOT NULL REFERENCES robotelos_conversations (conversation_id),
    obligation_id text NOT NULL,
    account_id text NOT NULL,
    pending json NOT NULL,
    PRIMARY KEY (conversation_id, obligation_id)
);
