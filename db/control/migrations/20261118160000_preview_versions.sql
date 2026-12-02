-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- A preview is a test build of an agent's draft: a numbered, immutable version with its own release,
-- that runs in dev and is never promoted. It lets a draft be tested on dev without making an
-- unpublished version the evidence for production. The status is the only difference.
ALTER TABLE agent_versions DROP CONSTRAINT IF EXISTS agent_versions_state_valid;
ALTER TABLE agent_versions ADD CONSTRAINT agent_versions_state_valid CHECK (
    (is_working_draft AND version = 0 AND status = 'draft')
    OR (NOT is_working_draft AND version > 0 AND status IN ('published', 'preview', 'retired')));
