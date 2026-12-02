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
  Ellipsis,
} from 'lucide-react';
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
  Trans,
} from '~/components/app/trans';
import {
  Badge,
} from '~/components/ui/badge';
import {
  Button,
} from '~/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '~/components/ui/dropdown-menu';
import {
  Input,
} from '~/components/ui/input';
import type {
  InvitationRow,
} from '~/lib/accounts/accounts-wire';
import {
  formatUtcDate,
} from '~/lib/format-timestamp';

import {
  DeleteInvitationDialog,
} from './delete-invitation-dialog';
import {
  RenewInvitationDialog,
} from './renew-invitation-dialog';
import {
  RoleBadge,
} from './role-badge';

type RowActions = {
  accountId: string;
  /** The person may invite, which is also what renews and revokes an invitation. */
  canManage: boolean;
  /** Called after an invitation was renewed or revoked, to read the list again. */
  onChanged: () => void;
};

type AccountInvitationsTableProps = RowActions & { invitations: InvitationRow[] };

// Pending invitations: a search box over address and role, then address with avatar, role, expiry,
// status and a row menu. There is no creation date (none is sent), no "copy link" (a token is
// returned once, at creation) and no "update role" (inviting the same address again does that).
// Renew is the same address and role invited again.
export function AccountInvitationsTable({ invitations, ...actions }: AccountInvitationsTableProps) {
  const { t } = useTranslation('teams');
  const [query, setQuery] = useState('');
  const columns = useInvitationColumns(actions);

  const needle = query.toLowerCase();
  const visible = invitations.filter(
    ({ email, role }) => email.toLowerCase().includes(needle) || role.toLowerCase().includes(needle),
  );

  return (
    <div className="flex flex-col space-y-2">
      <Input
        value={query}
        placeholder={t('searchInvitations')}
        onInput={(event) => setQuery((event.target as HTMLInputElement).value)}
      />
      <DataTable data-cy={'invitations-table'} columns={columns} data={visible} />
    </div>
  );
}

function useInvitationColumns(actions: RowActions): ColumnDef<InvitationRow>[] {
  const { t } = useTranslation('teams');

  return useMemo<ColumnDef<InvitationRow>[]>(
    () => [
      {
        header: t('emailLabel'),
        size: 200,
        cell: ({ row: { original } }) => (
          <span data-test="invitation-email" className="flex items-center space-x-4 text-left">
            <span>
              <ProfileAvatar text={original.email} />
            </span>
            <span>{original.email}</span>
          </span>
        ),
      },
      {
        header: t('roleLabel'),
        cell: ({ row: { original } }) => <RoleBadge role={original.role} />,
      },
      {
        header: t('expiresAtLabel'),
        cell: ({ row: { original } }) => (original.expiresAt ? formatUtcDate(original.expiresAt) : '-'),
      },
      {
        header: t('inviteStatus'),
        cell: ({ row: { original } }) =>
          original.isExpired ? (
            <Badge variant="warning">{t('expired')}</Badge>
          ) : (
            <Badge variant="success">{t('active')}</Badge>
          ),
      },
      {
        id: 'actions',
        header: '',
        cell: ({ row: { original } }) => <RowMenu {...actions} invitation={original} />,
      },
    ],
    [actions, t],
  );
}

function RowMenu({ accountId, canManage, onChanged, invitation }: RowActions & { invitation: InvitationRow }) {
  const [dialog, setDialog] = useState<'renew' | 'delete' | null>(null);

  if (!canManage) return null;

  const closeDialog = (open: boolean) => {
    if (!open) setDialog(null);
  };

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon" aria-label={invitation.email} data-test="invitation-actions">
            <Ellipsis className="h-5 w-5" />
          </Button>
        </DropdownMenuTrigger>

        <DropdownMenuContent>
          {invitation.isExpired && (
            <DropdownMenuItem data-test="renew-invitation-trigger" onClick={() => setDialog('renew')}>
              <Trans i18nKey="teams:renewInvitation" />
            </DropdownMenuItem>
          )}
          <DropdownMenuItem data-test="remove-invitation-trigger" onClick={() => setDialog('delete')}>
            <Trans i18nKey="teams:removeInvitation" />
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      {dialog === 'delete' && (
        <DeleteInvitationDialog
          isOpen
          setIsOpen={closeDialog}
          accountId={accountId}
          invitationId={invitation.id}
          onDone={onChanged}
        />
      )}
      {dialog === 'renew' && (
        <RenewInvitationDialog
          isOpen
          setIsOpen={closeDialog}
          accountId={accountId}
          email={invitation.email}
          role={invitation.role}
          onDone={onChanged}
        />
      )}
    </>
  );
}
