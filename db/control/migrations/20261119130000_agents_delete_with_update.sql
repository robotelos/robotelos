-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Whoever may update an agent may delete it (decided by the owner on 2026-11-19). The separate permission agents.delete
-- goes. A version and a release are removed only as part of deleting their agent: the policy also requires that the
-- deletion of this agent is marked in the transaction (robotelos.deleting_agent, set by the agents service).

DELETE FROM role_permissions WHERE permission = 'agents.delete';

DROP POLICY IF EXISTS agents_delete ON agents;
CREATE POLICY agents_delete ON agents FOR DELETE TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'agents.update')
        AND (scope = 'team' OR owner_user_id = (SELECT robotelos_user_id())));

DROP POLICY IF EXISTS agent_versions_delete ON agent_versions;
CREATE POLICY agent_versions_delete ON agent_versions FOR DELETE TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'agents.update')
        AND agent_id::text = current_setting('robotelos.deleting_agent', true));

DROP POLICY IF EXISTS agent_releases_delete ON agent_releases;
CREATE POLICY agent_releases_delete ON agent_releases FOR DELETE TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id()) AND robotelos_has_permission(account_id, 'agents.update')
        AND agent_id::text = current_setting('robotelos.deleting_agent', true));
