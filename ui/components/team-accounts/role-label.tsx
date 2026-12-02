// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  Trans,
} from '~/components/app/trans';

// The display name of a role: the translation of common:roles.<role>.label, or the role name itself
// when the role is custom and has no translation.
export function RoleLabel({ role }: { role: string }) {
  const key = ['common', ':roles.', role, '.label'].join('');
  return <Trans defaults={role} i18nKey={key} />;
}
