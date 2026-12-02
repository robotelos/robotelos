-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- The trail of an account is shown to the members who may read it (audit.read), but the entries about a personal agent
-- belong to its owner: another member does not see that the agent was created, versioned or rolled out. An agent's
-- scope never changes, so the test is the agent as it is.
--
-- The question is about an agent the reader may not see, so the helper runs as the function's owner, as the pin guard of
-- the agents does (robotelos_agent_pin_scope_guard). Its answer is one boolean, and it reads no other column.

CREATE OR REPLACE FUNCTION robotelos_hidden_personal_entry(p_account uuid, p_resource_id text, p_detail jsonb)
    RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT
AS $$
    SELECT EXISTS (
        SELECT 1 FROM agents a
        WHERE a.account_id = p_account
          AND a.scope = 'personal'
          AND a.owner_user_id IS DISTINCT FROM (SELECT robotelos_user_id())
          AND (a.id::text = p_resource_id OR a.id::text = p_detail ->> 'agentId')
    )
$$;

-- Reading the trail is what the policy decides; appending to it is what the application always did. The account_isolation
-- policy of the table covered both, and it is replaced so that a read can be narrower than the write.
DROP POLICY IF EXISTS account_isolation ON audit_events;

DROP POLICY IF EXISTS audit_append ON audit_events;
CREATE POLICY audit_append ON audit_events FOR INSERT TO robotelos_app
    WITH CHECK (account_id = (SELECT robotelos_account_id()));

DROP POLICY IF EXISTS audit_read ON audit_events;
CREATE POLICY audit_read ON audit_events FOR SELECT TO robotelos_app
    USING (account_id = (SELECT robotelos_account_id())
           AND NOT robotelos_hidden_personal_entry(account_id, resource_id, detail));
