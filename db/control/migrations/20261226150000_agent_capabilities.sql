-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The product capabilities of an agent version that a pinned MCP tool carries out (ADR 0058, robotelos/robotelos#954): a
-- list of {capability, serverId, tool, access, input, output}. NULL means none, which is every version written before.
-- The column is part of the version like execution_strategy: the guard keeps a published version immutable, and a change
-- of it moves the draft revision.

ALTER TABLE agent_versions ADD COLUMN IF NOT EXISTS capabilities jsonb;

ALTER TABLE agent_versions DROP CONSTRAINT IF EXISTS agent_versions_capabilities_list;
ALTER TABLE agent_versions ADD CONSTRAINT agent_versions_capabilities_list
    CHECK (capabilities IS NULL OR jsonb_typeof(capabilities) = 'array');
