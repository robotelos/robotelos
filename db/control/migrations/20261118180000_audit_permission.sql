-- SPDX-FileCopyrightText: 2026 Robotelos contributors
-- SPDX-License-Identifier: Apache-2.0

-- Reading the audit trail is its own permission: it shows who did what, so it is held by owners and
-- maintainers and not by everyone who may read agents.
INSERT INTO role_permissions (role, permission) VALUES
    ('owner', 'audit.read'),
    ('maintainer', 'audit.read')
ON CONFLICT (role, permission) DO NOTHING;
