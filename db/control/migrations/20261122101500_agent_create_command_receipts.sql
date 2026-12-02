-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A receipt is durable evidence that one authenticated subject's create command committed.
-- Deliberately do not reference agents(id): deleting an agent must not erase command history.
CREATE TABLE IF NOT EXISTS agent_create_command_receipts (
    account_id uuid NOT NULL,
    subject_user_id uuid NOT NULL,
    command_id uuid NOT NULL,
    payload_digest text NOT NULL CHECK (payload_digest ~ '^sha256:[0-9a-f]{64}$'),
    agent_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, subject_user_id, command_id)
);

ALTER TABLE agent_create_command_receipts ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_create_command_receipts FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS agent_create_command_receipts_select ON agent_create_command_receipts;
CREATE POLICY agent_create_command_receipts_select ON agent_create_command_receipts FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id())
        AND subject_user_id = (SELECT robotelos_user_id())
        AND robotelos_has_permission(account_id, 'agents.create'));

DROP POLICY IF EXISTS agent_create_command_receipts_insert ON agent_create_command_receipts;
CREATE POLICY agent_create_command_receipts_insert ON agent_create_command_receipts FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT robotelos_account_id())
        AND subject_user_id = (SELECT robotelos_user_id())
        AND robotelos_has_permission(account_id, 'agents.create'));

GRANT SELECT, INSERT ON agent_create_command_receipts TO robotelos_app;
