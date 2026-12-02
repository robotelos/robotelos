'use client';

import Link from 'next/link';
import { useState } from 'react';
import { WorkspaceScope } from '@robotelos/domain';
import { useParams, useRouter } from 'next/navigation';
import type { TFunction } from 'i18next';
import type { ColumnDef } from '@tanstack/react-table';
import { isActionRefusal } from '~/lib/action-refusal';
import { Copy, MoreHorizontal, Pencil, Trash } from 'lucide-react';
import { Badge } from '~/components/ui/badge';
import { useTranslation } from 'react-i18next';
import { Button } from '~/components/ui/button';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '~/components/ui/dropdown-menu';
import { EntityTable } from '~/components/entity-table';
import { timeAgo } from '~/lib/utils/time-ago';
import { useWorkspaceCapabilities } from '~/workspace/[account]/_lib/use-workspace-capabilities';
import { deletePersonalityAction } from '../_lib/server/delete-personality-action';
import { duplicatePersonalityAction } from '../_lib/server/duplicate-personality-action';
import type { PersonalityListItem } from '../_lib/server/load-personalities';

export function PersonalitiesTable(props: {
  data: PersonalityListItem[];
  page: number;
  pageSize: number;
  pageCount: number;
  /** The signed-in user: tells the personal personalities of the user from those of another member. */
  currentUserId: string;
}) {
  const router = useRouter();
  const params = useParams<{ account: string }>();
  const { t } = useTranslation('personalities');
  const capabilities = useWorkspaceCapabilities();
  const [nowMs] = useState(() => Date.now());

  const personalityHref = (id: string) =>
    createWorkspaceAccountPath(
      pathsConfig.app.workspacePersonality.replace(':id', id),
      params.account,
    );

  return (
    <EntityTable
      data={props.data}
      page={props.page}
      pageSize={props.pageSize}
      pageCount={props.pageCount}
      entityType="Personality"
      translationNamespace="personalities"
      deleteTitleKey="deletePersonalityTitle"
      deleteDescriptionKey="deletePersonalityDescription"
      onDeleteAction={async (id) => {
        const version = props.data.find((personality) => personality.id === id)?.version ?? 0;
        const result = await deletePersonalityAction(params.account, id, version);
        // A refusal comes back as data; thrown here, its message reaches the dialog.
        if (isActionRefusal(result)) throw new Error(result.message);
        router.refresh();
      }}
      onDuplicateAction={async (id) => {
        const result = await duplicatePersonalityAction(params.account, id);
        if (isActionRefusal(result)) throw new Error(result.message);
        router.refresh();
      }}
      columns={(actions) =>
        getColumns(
          t,
          router,
          nowMs,
          actions,
          personalityHref,
          capabilities,
          props.currentUserId,
        )
      }
    />
  );
}

function getColumns(
  t: TFunction,
  router: { push: (path: string) => void },
  nowMs: number,
  {
    onDuplicate,
    onDelete,
  }: {
    onDuplicate: (item: PersonalityListItem) => void;
    onDelete: (item: PersonalityListItem) => void;
  },
  personalityHref: (id: string) => string,
  capabilities: ReturnType<typeof useWorkspaceCapabilities>,
  userId: string,
): ColumnDef<PersonalityListItem>[] {
  return [
    {
      header: t('name'),
      accessorKey: 'name',
      cell: ({ row }) => (
        <div
          onDoubleClick={() => router.push(personalityHref(row.original.id))}
        >
          <Link
            className="font-medium hover:underline"
            href={personalityHref(row.original.id)}
          >
            {row.original.name}
          </Link>
        </div>
      ),
    },
    {
      header: t('common:workspaceScopeColumn', {
        defaultValue: 'Scope',
      }),
      accessorKey: 'owner_user_id',
      cell: ({ row }) => {
        const ownerId = row.original.owner_user_id ?? null;
        const isTeam = ownerId == null;
        const label = isTeam
          ? t('common:workspaceScopeTeamShared', {
              defaultValue: 'Team',
            })
          : ownerId === userId
            ? t('common:workspaceScopePersonal', { defaultValue: 'Personal' })
            : t('common:workspaceScopePersonalOther', {
                defaultValue: 'Personal (member)',
              });
        return (
          <div
            onDoubleClick={() => router.push(personalityHref(row.original.id))}
          >
            <Badge variant="outline">{label}</Badge>
          </div>
        );
      },
    },
    {
      header: t('description'),
      accessorKey: 'description',
      cell: ({ row }) => (
        <div
          onDoubleClick={() => router.push(personalityHref(row.original.id))}
        >
          <span className="text-sm text-muted-foreground">
            {row.original.description ?? '-'}
          </span>
        </div>
      ),
    },
    {
      header: t('version'),
      accessorKey: 'version',
      cell: ({ row }) => (
        <div
          onDoubleClick={() => router.push(personalityHref(row.original.id))}
        >
          <span className="text-xs text-muted-foreground">
            {row.original.version > 0 ? row.original.version : '–'}
          </span>
        </div>
      ),
    },
    {
      header: t('lastUpdated'),
      accessorKey: 'updated_at',
      cell: ({ row }) => (
        <div
          onDoubleClick={() => router.push(personalityHref(row.original.id))}
        >
          <span
            className="text-xs text-muted-foreground"
            suppressHydrationWarning
          >
            {timeAgo(row.original.updated_at, nowMs)}
          </span>
        </div>
      ),
    },
    {
      header: '',
      id: 'actions',
      size: 50,
      enableSorting: false,
      cell: ({ row }) => {
        const item = row.original;
        const isPersonal = item.scope === WorkspaceScope.Personal;
        const isOwner = item.owner_user_id === userId;
        const showEdit =
          (isPersonal && isOwner) ||
          (!isPersonal && capabilities.canUpdatePrompts);
        const showDuplicate =
          (isPersonal && isOwner) ||
          (!isPersonal && capabilities.canCreatePrompts);
        const showDelete =
          (isPersonal && isOwner) ||
          (!isPersonal && capabilities.canDeletePrompts);

        if (!showEdit && !showDuplicate && !showDelete) {
          return null;
        }

        return (
          <div className="justify-end flex">
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button size="icon" variant="ghost">
                  <MoreHorizontal className="size-4" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                {showEdit ? (
                  <DropdownMenuItem asChild>
                    <Link
                      href={personalityHref(item.id)}
                      className="flex items-center"
                    >
                      <Pencil className="size-4 mr-2" /> {t('edit')}
                    </Link>
                  </DropdownMenuItem>
                ) : null}
                {showDuplicate ? (
                  <DropdownMenuItem onClick={() => onDuplicate(item)}>
                    <Copy className="size-4 mr-2" /> {t('duplicate')}
                  </DropdownMenuItem>
                ) : null}
                {showDelete ? (
                  <DropdownMenuItem
                    onClick={() => onDelete(item)}
                    className="text-red-600"
                  >
                    <Trash className="size-4 mr-2" /> {t('delete')}
                  </DropdownMenuItem>
                ) : null}
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        );
      },
    },
  ];
}
