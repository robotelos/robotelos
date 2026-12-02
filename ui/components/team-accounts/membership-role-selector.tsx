// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  RoleLabel,
} from './role-label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '~/components/ui/select';
import {
  cn,
} from '~/lib/utils';

type MembershipRoleSelectorProps = {
  roles: string[];
  value: string;
  // The signed-in user's own role: it cannot be picked again here.
  currentUserRole?: string;
  onChange: (role: string) => unknown;
  triggerClassName?: string;
};

function RoleOption({ role, disabled }: { role: string; disabled: boolean }) {
  return (
    <SelectItem value={role} disabled={disabled} data-test={`role-option-${role}`}>
      <span className="capitalize text-sm">
        <RoleLabel role={role} />
      </span>
    </SelectItem>
  );
}

// A dropdown of role names; the trigger spans the full width unless the caller overrides it.
export function MembershipRoleSelector(props: MembershipRoleSelectorProps) {
  const { roles, value, currentUserRole, onChange, triggerClassName } = props;

  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger data-test="role-selector-trigger" className={cn('w-full', triggerClassName)}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {roles.map((role) => (
          <RoleOption key={role} role={role} disabled={role === currentUserRole} />
        ))}
      </SelectContent>
    </Select>
  );
}
