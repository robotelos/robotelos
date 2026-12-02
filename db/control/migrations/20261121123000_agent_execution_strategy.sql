-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

ALTER TABLE agent_versions ADD COLUMN IF NOT EXISTS execution_strategy text;

ALTER TABLE agent_versions DROP CONSTRAINT IF EXISTS agent_versions_execution_strategy_check;
ALTER TABLE agent_versions ADD CONSTRAINT agent_versions_execution_strategy_check
    CHECK (execution_strategy IS NULL OR execution_strategy IN ('goal_task', 'react'));
