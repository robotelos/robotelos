-- A notification asks whether the approval question it is about is still open (robotelos/robotelos#595, ADR 0053 decision 4). The
-- question names no wait, so the notifier reads the approvals of its conversation; this index keeps that one lookup per notification
-- attempt small however long the conversation runs.

CREATE INDEX IF NOT EXISTS robotelos_engine_waits_conversation_approvals
    ON robotelos_engine_waits (account_id, conversation_id, run_id, node_key) WHERE kind = 'APPROVAL';
