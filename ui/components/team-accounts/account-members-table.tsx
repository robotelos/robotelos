'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  useMemo,
  useState,
} from 'react';

import type {
  ColumnDef,
} from '@tanstack/react-table';
import {
  useTranslation,
} from 'react-i18next';

import {
  DataTable,
} from '~/components/app/data-table';
import {
  ProfileAvatar,
} from '~/components/app/profile-avatar';
import {
  Badge,
} from '~/components/ui/badge';
import {
  Input,
} from '~/components/ui/input';
import type {
  MemberRow,
} from '~/lib/accounts/accounts-wire';

import {
  RoleBadge,
} from './role-badge';

// Members of a project: a search box over name and role, then name with avatar (and a "You" badge for
// the signed-in person), address, and role with a marker for the primary owner. There is no join
// date, and no menu to change roles, transfer ownership or remove a member: the Control API has no
// operation for them.
export function AccountMembersTable({ members, currentUserId }: { members: MemberRow[]; currentUserId: string }) {
  const { t } = useTranslation('teams');
  const [query, setQuery] = useState('');
  const columns = useMemberColumns(currentUserId);

  const needle = query.toLowerCase();
  const visible = members.filter(
    ({ displayName, role }) => displayName.toLowerCase().includes(needle) || role.toLowerCase().includes(needle),
  );

  return (
    <div className="flex flex-col space-y-2">
      <Input
        value={query}
        placeholder={t('searchMembersPlaceholder')}
        onInput={(event) => setQuery((event.target as HTMLInputElement).value)}
      />
      <DataTable columns={columns} data={visible} />
    </div>
  );
}

function useMemberColumns(currentUserId: string) {
  const { t } = useTranslation('teams');

  return useMemo<ColumnDef<MemberRow>[]>(
    () => [
      {
        header: t('memberName'),
        size: 200,
        cell: ({ row: { original: member } }) => (
          <span data-test="member-name" className="flex items-center space-x-4 text-left">
            <span>
              <ProfileAvatar displayName={member.displayName} />
            </span>
            <span>{member.displayName}</span>
            {member.userId === currentUserId && <Badge variant="outline">{t('youLabel')}</Badge>}
          </span>
        ),
      },
      {
        header: t('emailLabel'),
        accessorKey: 'email',
        cell: ({ row: { original } }) => original.email || '-',
      },
      {
        header: t('roleLabel'),
        cell: ({ row: { original } }) => (
          <span className="flex items-center space-x-1">
            <RoleBadge role={original.role} />
            {original.isPrimaryOwner && (
              <span className="rounded-md bg-yellow-400 px-2.5 py-1 text-xs font-medium dark:text-black">
                {t('primaryOwnerLabel')}
              </span>
            )}
          </span>
        ),
      },
    ],
    [t, currentUserId],
  );
}
