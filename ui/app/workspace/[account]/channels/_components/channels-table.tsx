// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useState } from 'react';

import { useParams, useRouter } from 'next/navigation';

import type { ColumnDef } from '@tanstack/react-table';
import { MoreHorizontal, Pencil, Trash } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import { EntityTable } from '~/components/entity-table';
import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '~/components/ui/dropdown-menu';

import type { ChannelRow } from '../_lib/channel-wire';
import { deleteChannelAction } from '../_lib/server/channel-actions';
import { WorkspaceChannelDialog } from './workspace-channel-dialog';

type Translate = ReturnType<typeof useTranslation<'channels'>>['t'];

interface ChannelsTableProps {
  data: ChannelRow[];
  canUpdate: boolean;
  canDelete: boolean;
}

/** All channels of the workspace in one page; edit opens a dialog, delete goes through the entity table. */
export function ChannelsTable({ data, canUpdate, canDelete }: ChannelsTableProps) {
  const router = useRouter();
  const { account } = useParams<{ account: string }>();
  const { t } = useTranslation('channels');
  const [editTarget, setEditTarget] = useState<ChannelRow | null>(null);

  async function removeChannel(id: string, options?: { force?: boolean }) {
    const existing = data.find((item) => item.id === id);
    const outcome = await deleteChannelAction(account, id, existing?.version ?? 1, options?.force ?? false);
    if (!outcome.success) throw new Error(outcome.error);
    toast.success(t('toastDeleted'));
    router.refresh();
  }

  return (
    <>
      <EntityTable<ChannelRow>
        data={data}
        page={1}
        pageSize={Math.max(data.length, 10)}
        pageCount={1}
        entityType="Channel"
        translationNamespace="channels"
        deleteTitleKey="deleteChannelTitle"
        deleteDescriptionKey="deleteChannelDescription"
        getEntityName={(row) => row.display_name}
        onDeleteAction={removeChannel}
        columns={(actions) =>
          buildColumns({ t, canUpdate, canDelete, onDelete: actions.onDelete, onEdit: setEditTarget })
        }
      />

      {editTarget && (
        <WorkspaceChannelDialog
          mode="edit"
          channel={editTarget}
          open
          onOpenChange={(isOpen) => {
            if (!isOpen) setEditTarget(null);
          }}
        />
      )}
    </>
  );
}

interface ColumnOptions {
  t: Translate;
  canUpdate: boolean;
  canDelete: boolean;
  onDelete: (row: ChannelRow) => void;
  onEdit: (row: ChannelRow) => void;
}

function buildColumns({ t, canUpdate, canDelete, onDelete, onEdit }: ColumnOptions): ColumnDef<ChannelRow>[] {
  const keyColumn: ColumnDef<ChannelRow> = {
    header: t('columnKey'),
    accessorKey: 'channel_key',
    cell: ({ row }) => <span className="text-sm font-mono">{row.original.channel_key}</span>,
  };

  const nameColumn: ColumnDef<ChannelRow> = {
    header: t('columnName'),
    accessorKey: 'display_name',
    cell: ({ row }) => (
      <span
        className={canUpdate ? 'cursor-pointer' : undefined}
        onDoubleClick={canUpdate ? () => onEdit(row.original) : undefined}
      >
        {row.original.display_name}
      </span>
    ),
  };

  const enabledColumn: ColumnDef<ChannelRow> = {
    header: t('columnEnabled'),
    accessorKey: 'enabled',
    cell: ({ row }) =>
      row.original.enabled ? (
        <Badge>{t('enabledOn', { defaultValue: 'On' })}</Badge>
      ) : (
        <Badge variant="secondary">{t('enabledOff', { defaultValue: 'Off' })}</Badge>
      ),
  };

  const orderColumn: ColumnDef<ChannelRow> = {
    header: t('columnOrder'),
    accessorKey: 'sort_order',
    cell: ({ row }) => <span className="text-sm text-muted-foreground">{row.original.sort_order}</span>,
  };

  const actionsColumn: ColumnDef<ChannelRow> = {
    id: 'actions',
    header: '',
    size: 50,
    enableSorting: false,
    cell: ({ row }) => {
      if (!canUpdate && !canDelete) return null;
      const channel = row.original;

      return (
        <div className="justify-end flex">
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button size="icon" variant="ghost">
                <MoreHorizontal className="size-4" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              {canUpdate && (
                <DropdownMenuItem onClick={() => onEdit(channel)}>
                  <Pencil className="size-4 mr-2" /> {t('editChannel')}
                </DropdownMenuItem>
              )}
              {canDelete && (
                <DropdownMenuItem className="text-red-600" onClick={() => onDelete(channel)}>
                  <Trash className="size-4 mr-2" /> {t('deleteChannel')}
                </DropdownMenuItem>
              )}
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      );
    },
  };

  return [keyColumn, nameColumn, enabledColumn, orderColumn, actionsColumn];
}
