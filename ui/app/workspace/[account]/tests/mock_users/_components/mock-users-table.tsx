'use client';

import { AppRouterInstance } from 'next/dist/shared/lib/app-router-context.shared-runtime';
import { useParams, useRouter } from 'next/navigation';
import Link from 'next/link';
import { ColumnDef } from '@tanstack/react-table';
import { TFunction } from 'i18next';
import { Copy, MoreHorizontal, Pencil, Trash } from 'lucide-react';
import { Badge } from '~/components/ui/badge';
import { useTranslation } from 'react-i18next';
import { Button } from '~/components/ui/button';
import pathsConfig from '~/config/paths.config';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '~/components/ui/dropdown-menu';
import { EntityTable } from '~/components/entity-table';
import { formatUtcTimestamp } from '~/lib/format-timestamp';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';
import { deleteMockUserAction } from '../_lib/server/actions/delete-mock-user-action';
import { duplicateMockUserAction } from '../_lib/server/actions/duplicate-mock-user-action';
import type { MockUserRow } from '../_lib/mock-user-wire';

type MockUser = MockUserRow;

export function MockUsersTable(props: {
  data: MockUser[];
  page: number;
  pageSize: number;
  pageCount: number;
  currentUserId: string;
}) {
  const router = useRouter();
  const params = useParams<{ account: string }>();
  const { t } = useTranslation('mock_users');
  const mockUserPath = useWorkspacePath(pathsConfig.app.workspaceMockUser);
  const resolveMockUserPath = (id: string) => mockUserPath.replace(':id', id);

  return (
    <EntityTable
      {...props}
      entityType="Mock User"
      translationNamespace="mock_users"
      deleteTitleKey="deleteTitle"
      deleteDescriptionKey="deleteDescription"
      onDeleteAction={async (id, options) => {
        const row = props.data.find((item) => item.id === id);
        const result = await deleteMockUserAction(params.account, id, row?.version ?? 1, options?.force ?? false);
        if (!result.success) throw new Error(result.error);
        router.refresh();
      }}
      onDuplicateAction={async (id) => {
        const result = await duplicateMockUserAction(params.account, id);
        if (!result.success) throw new Error(result.error);
      }}
      columns={(actions) =>
        getColumns(
          t,
          router,
          actions,
          props.currentUserId,
          resolveMockUserPath,
        )
      }
    />
  );
}

function getColumns(
  t: TFunction,
  router: AppRouterInstance,
  {
    onDuplicate: handleDuplicate,
    onDelete: handleDelete,
  }: {
    onDuplicate: (mockUser: MockUser) => void;
    onDelete: (mockUser: MockUser) => void;
  },
  authUserId: string | undefined,
  resolveMockUserPath: (id: string) => string,
): ColumnDef<MockUser>[] {
  const handleRowDoubleClick = (mockUser: MockUser) => {
    router.push(resolveMockUserPath(mockUser.id));
  };

  return [
    {
      header: t('name', { defaultValue: 'Name' }),
      accessorKey: 'name',
      cell: ({ row }) => (
        <div onDoubleClick={() => handleRowDoubleClick(row.original)}>
          <Link
            className="font-medium hover:underline"
            href={resolveMockUserPath(row.original.id)}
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
        const isTeam = row.original.scope !== 'personal';
        const label = isTeam
          ? t('common:workspaceScopeTeamShared', {
              defaultValue: 'Team',
            })
          : ownerId === authUserId
            ? t('common:workspaceScopePersonal', { defaultValue: 'Personal' })
            : t('common:workspaceScopePersonalOther', {
                defaultValue: 'Personal (member)',
              });
        return (
          <div onDoubleClick={() => handleRowDoubleClick(row.original)}>
            <Badge variant="outline">{label}</Badge>
          </div>
        );
      },
    },
    {
      header: t('user_id', { defaultValue: 'User ID' }),
      accessorKey: 'user_id',
      cell: ({ row }) => (
        <div onDoubleClick={() => handleRowDoubleClick(row.original)}>
          <span className="text-sm text-muted-foreground">
            {row.original.user_id}
          </span>
        </div>
      ),
    },
    {
      header: t('description', { defaultValue: 'Description' }),
      accessorKey: 'description',
      cell: ({ row }) => (
        <div onDoubleClick={() => handleRowDoubleClick(row.original)}>
          <span className="text-sm text-muted-foreground">
            {row.original.description || '-'}
          </span>
        </div>
      ),
    },
    {
      header: t('version', { defaultValue: 'Version' }),
      accessorKey: 'version',
      cell: ({ row }) => (
        <div
          data-test="mock-user-row-version"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <span className="text-xs text-muted-foreground">
            {row.original.version}
          </span>
        </div>
      ),
    },
    {
      header: t('created_at', { defaultValue: 'Created At' }),
      accessorKey: 'created_at',
      cell: ({ row }) => (
        <div onDoubleClick={() => handleRowDoubleClick(row.original)}>
          <span className="text-xs text-muted-foreground">
            {formatUtcTimestamp(row.original.created_at, '-')}
          </span>
        </div>
      ),
    },
    {
      header: t('updated_at', { defaultValue: 'Updated At' }),
      accessorKey: 'updated_at',
      cell: ({ row }) => (
        <div onDoubleClick={() => handleRowDoubleClick(row.original)}>
          <span className="text-xs text-muted-foreground">
            {formatUtcTimestamp(row.original.updated_at, '-')}
          </span>
        </div>
      ),
    },
    {
      header: '',
      id: 'actions',
      cell: ({ row }) => {
        const mockUser = row.original;
        const canMutate =
          mockUser.scope !== 'personal' ||
          (!!mockUser.owner_user_id && mockUser.owner_user_id === authUserId);
        if (!canMutate) {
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
                <DropdownMenuItem asChild>
                  <Link
                    href={resolveMockUserPath(mockUser.id)}
                    className="flex items-center"
                  >
                    <Pencil className="size-4 mr-2" />{' '}
                    {t('edit', { defaultValue: 'Edit' })}
                  </Link>
                </DropdownMenuItem>
                <DropdownMenuItem onClick={() => handleDuplicate(mockUser)}>
                  <Copy className="size-4 mr-2" />{' '}
                  {t('duplicate', { defaultValue: 'Duplicate' })}
                </DropdownMenuItem>
                <DropdownMenuItem
                  onClick={() => handleDelete(mockUser)}
                  className="text-red-600"
                >
                  <Trash className="size-4 mr-2" />{' '}
                  {t('delete', { defaultValue: 'Delete' })}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        );
      },
    },
  ];
}
