// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  RoleLabel,
} from './role-label';
import {
  Badge,
} from '~/components/ui/badge';
import {
  cn,
} from '~/lib/utils';

// Extra classes of the built-in roles; any other role name is a custom role and gets an outline.
const BUILT_IN_ROLE_STYLE: Record<string, string> = {
  owner: '',
  member: 'bg-primary/10 text-primary hover:bg-primary/10',
};

export function RoleBadge({ role }: { role: string }) {
  const builtIn = Object.hasOwn(BUILT_IN_ROLE_STYLE, role);

  return (
    <Badge
      variant={builtIn ? 'default' : 'outline'}
      className={cn('capitalize shadow-none font-medium', builtIn && BUILT_IN_ROLE_STYLE[role])}
    >
      <span data-test="member-role-badge">
        <RoleLabel role={role} />
      </span>
    </Badge>
  );
}
