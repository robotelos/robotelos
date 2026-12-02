-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Membership as a claim (ADR-MA-009). The Control API sets robotelos.claimed_account and robotelos.claimed_role in a transaction
-- only after it has verified a token signed by the control plane. The permission functions then use that role for that account
-- and look nothing up in accounts_memberships. Anything else (no claim, a claim for another account, an empty claim, a role
-- that does not exist) leaves the ordinary membership lookup in force, so a claim never widens authority beyond its account.

BEGIN;

SELECT plan(18);

SELECT has_function('robotelos_claimed_role', ARRAY['uuid'], 'the claimed role of an account is a function');

-- The tests act as a caller who is a member of nothing: whatever is allowed below comes from the claim.
SELECT set_config('robotelos.user_id', '00000000-0000-0000-0000-0000000000e1', true);

-- No claim: the membership lookup decides, and there is no membership.
SELECT is(robotelos_claimed_role('00000000-0000-0000-0000-0000000000a1'), NULL, 'no claim, no claimed role');
SELECT ok(NOT robotelos_has_permission('00000000-0000-0000-0000-0000000000a1', 'agents.create'), 'without a claim a non-member holds nothing');

-- A claim for this account.
SELECT set_config('robotelos.claimed_account', '00000000-0000-0000-0000-0000000000a1', true);
SELECT set_config('robotelos.claimed_role', 'developer', true);
SELECT is(robotelos_claimed_role('00000000-0000-0000-0000-0000000000a1'), 'developer', 'the claimed role is read for the claimed account');
SELECT ok(robotelos_has_permission('00000000-0000-0000-0000-0000000000a1', 'agents.create'), 'a developer claim holds agents.create');
SELECT ok(NOT robotelos_has_permission('00000000-0000-0000-0000-0000000000a1', 'models.manage'), 'a developer claim does not hold models.manage');
SELECT ok(robotelos_has_any_permission('00000000-0000-0000-0000-0000000000a1', 'models.manage', 'agents.create'), 'any-permission: one of them is enough');
SELECT ok(NOT robotelos_has_any_permission('00000000-0000-0000-0000-0000000000a1', 'models.manage', 'promotions.review'), 'any-permission: none held, none allowed');
SELECT ok(NOT robotelos_can_manage_models('00000000-0000-0000-0000-0000000000a1'), 'a developer claim may not manage models');

-- Another account is not covered by the claim.
SELECT is(robotelos_claimed_role('00000000-0000-0000-0000-0000000000a2'), NULL, 'a claim for one account says nothing of another');
SELECT ok(NOT robotelos_has_permission('00000000-0000-0000-0000-0000000000a2', 'agents.create'), 'the claim does not carry to another account');

-- Owner claim: holds more, still only for its account.
SELECT set_config('robotelos.claimed_role', 'owner', true);
SELECT ok(robotelos_can_manage_models('00000000-0000-0000-0000-0000000000a1'), 'an owner claim may manage models');
SELECT ok(NOT robotelos_can_manage_models('00000000-0000-0000-0000-0000000000a2'), 'but not in another account');

-- A role that does not exist holds nothing, and a role without the permission holds nothing.
SELECT set_config('robotelos.claimed_role', 'superuser', true);
SELECT ok(NOT robotelos_has_permission('00000000-0000-0000-0000-0000000000a1', 'agents.read'), 'an unknown role holds nothing');
SELECT set_config('robotelos.claimed_role', 'reporter', true);
SELECT ok(robotelos_has_permission('00000000-0000-0000-0000-0000000000a1', 'agents.read'), 'a reporter claim reads');
SELECT ok(NOT robotelos_has_permission('00000000-0000-0000-0000-0000000000a1', 'agents.create'), 'a reporter claim does not create');

-- An empty claim is no claim.
SELECT set_config('robotelos.claimed_role', '', true);
SELECT is(robotelos_claimed_role('00000000-0000-0000-0000-0000000000a1'), NULL, 'an empty role is no claim');
SELECT ok(NOT robotelos_has_permission('00000000-0000-0000-0000-0000000000a1', 'agents.read'), 'and the membership lookup applies again');

SELECT * FROM finish();
ROLLBACK;
