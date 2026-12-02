-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- What it takes to move a version into an environment is data on the environment: whether a passing
-- evaluation upstream is needed, whether people must approve, which roles may, and how many
-- approvals. Production is gated by default; the others are not. The policy is changed by whoever
-- holds environments.manage, and the change is audited.
ALTER TABLE environments
    ADD COLUMN IF NOT EXISTS promotion_requires_evaluation boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS promotion_requires_approval boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS promotion_approver_roles text[] NOT NULL DEFAULT ARRAY['owner', 'maintainer'],
    ADD COLUMN IF NOT EXISTS promotion_min_approvals integer NOT NULL DEFAULT 1;

ALTER TABLE environments DROP CONSTRAINT IF EXISTS environments_promotion_policy_valid;
ALTER TABLE environments ADD CONSTRAINT environments_promotion_policy_valid CHECK (
    promotion_min_approvals BETWEEN 1 AND 5
    AND cardinality(promotion_approver_roles) BETWEEN 1 AND 5
    AND promotion_approver_roles <@ ARRAY['owner', 'maintainer', 'developer', 'reporter', 'operator']);

UPDATE environments SET promotion_requires_evaluation = true, promotion_requires_approval = true WHERE environment_name = 'prod';

CREATE OR REPLACE FUNCTION robotelos_create_default_environments(p_account_id uuid) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT
AS $$
BEGIN
    PERFORM set_config('robotelos.seed_environments', 'on', true);
    INSERT INTO environments (account_id, environment_name, type, label, enabled, sort_order,
                              promotion_requires_evaluation, promotion_requires_approval) VALUES
        (p_account_id, 'dev', 'sandbox', 'Development', true, 10, false, false),
        (p_account_id, 'stg', 'integration', 'Staging', false, 20, false, false),
        (p_account_id, 'prod', 'live', 'Production', true, 30, true, true)
    ON CONFLICT (account_id, environment_name) DO NOTHING;
    PERFORM set_config('robotelos.seed_environments', 'off', true);
END
$$;
REVOKE ALL ON FUNCTION robotelos_create_default_environments(uuid) FROM PUBLIC;

GRANT UPDATE (promotion_requires_evaluation, promotion_requires_approval, promotion_approver_roles, promotion_min_approvals)
    ON environments TO robotelos_app;
