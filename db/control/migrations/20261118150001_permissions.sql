-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- What each account role may do, as data. The control plane asks for a permission by name
-- (`promotions.review`), and a role has it when role_permissions says so. The names follow
-- the predecessor where the meaning is the same (agents.read, agents.create, agents.update,
-- agents.deploy, deployments.manage, environments.manage). The first seeding reproduces the
-- three fixed levels that were in the code: everyone reads, owners, maintainers and developers
-- author, and owners and maintainers approve and administer.

INSERT INTO role_permissions (role, permission) VALUES
    -- read: every role
    ('owner', 'agents.read'), ('maintainer', 'agents.read'), ('developer', 'agents.read'), ('reporter', 'agents.read'), ('operator', 'agents.read'),
    ('owner', 'deployments.read'), ('maintainer', 'deployments.read'), ('developer', 'deployments.read'), ('reporter', 'deployments.read'), ('operator', 'deployments.read'),
    ('owner', 'promotions.read'), ('maintainer', 'promotions.read'), ('developer', 'promotions.read'), ('reporter', 'promotions.read'), ('operator', 'promotions.read'),
    -- author: owner, maintainer, developer
    ('owner', 'agents.create'), ('maintainer', 'agents.create'), ('developer', 'agents.create'),
    ('owner', 'agents.update'), ('maintainer', 'agents.update'), ('developer', 'agents.update'),
    ('owner', 'versions.publish'), ('maintainer', 'versions.publish'), ('developer', 'versions.publish'),
    ('owner', 'agents.deploy'), ('maintainer', 'agents.deploy'), ('developer', 'agents.deploy'),
    ('owner', 'evaluations.record'), ('maintainer', 'evaluations.record'), ('developer', 'evaluations.record'),
    ('owner', 'promotions.request'), ('maintainer', 'promotions.request'), ('developer', 'promotions.request'),
    -- approve and administer: owner, maintainer
    ('owner', 'promotions.review'), ('maintainer', 'promotions.review'),
    ('owner', 'deployments.manage'), ('maintainer', 'deployments.manage'),
    ('owner', 'environments.manage'), ('maintainer', 'environments.manage')
ON CONFLICT (role, permission) DO NOTHING;
