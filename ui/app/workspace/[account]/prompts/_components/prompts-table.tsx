'use client';

import { useState } from 'react';

import Link from 'next/link';
import { useParams, useRouter } from 'next/navigation';

import { ColumnDef } from '@tanstack/react-table';
import { Copy, MoreHorizontal, Pencil, Trash } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { isActionRefusal } from '~/lib/action-refusal';
import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '~/components/ui/dropdown-menu';

import { EntityTable } from '~/components/entity-table';
import pathsConfig from '~/config/paths.config';
import { timeAgo } from '~/lib/utils/time-ago';
import { useWorkspaceCapabilities } from '~/workspace/[account]/_lib/use-workspace-capabilities';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { duplicatePromptAction } from '../_lib/server/duplicate-prompt-action';
import type { PromptWithVersion } from '../_lib/server/load-prompts';
import { deletePromptAction } from '../_lib/server/prompt-actions';

export function PromptsTable({
  currentUserId,
  ...props
}: {
  currentUserId: string;
  data: PromptWithVersion[];
  page: number;
  pageSize: number;
  pageCount: number;
}) {
  const router = useRouter();
  const { t } = useTranslation('prompts');
  const capabilities = useWorkspaceCapabilities();
  const { account } = useParams<{ account: string }>();
  const [nowMs] = useState(() => Date.now());
  const promptsBasePath = useWorkspacePath(pathsConfig.app.workspacePrompts);

  return (
    <EntityTable
      {...props}
      entityType="Prompt"
      translationNamespace="prompts"
      onDeleteAction={async (id) => {
        const version = Number(props.data.find((prompt) => prompt.id === id)?.version);
        const result = await deletePromptAction(account, id, version);
        // A refusal comes back as data; thrown here, its message reaches the dialog.
        if (isActionRefusal(result)) throw new Error(result.message);
        router.refresh();
      }}
      onDuplicateAction={async (id) => {
        const result = await duplicatePromptAction(account, id);
        if (isActionRefusal(result)) throw new Error(result.message);
      }}
      columns={(actions) =>
        getColumns(
          t,
          router,
          nowMs,
          promptsBasePath,
          actions,
          capabilities,
          currentUserId,
        )
      }
    />
  );
}

function getColumns(
  t: ReturnType<typeof useTranslation<'prompts'>>['t'],
  router: ReturnType<typeof useRouter>,
  nowMs: number,
  promptsBasePath: string,
  {
    onDuplicate: handleDuplicate,
    onDelete: handleDelete,
  }: {
    onDuplicate: (prompt: PromptWithVersion) => void;
    onDelete: (prompt: PromptWithVersion) => void;
  },
  capabilities: ReturnType<typeof useWorkspaceCapabilities>,
  authUserId: string | undefined,
): ColumnDef<PromptWithVersion>[] {
  // Navigate to edit page on double-click
  const hrefFor = (id: string) => `${promptsBasePath}/${id}`;
  const handleRowDoubleClick = (prompt: PromptWithVersion) => {
    router.push(hrefFor(prompt.id));
  };

  return [
    {
      header: t('name', { defaultValue: 'Name' }),
      accessorKey: 'name',
      cell: ({ row }) => (
        <div
          className="cursor-pointer"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <Link
            href={hrefFor(row.original.id)}
            className="font-medium hover:underline"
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
          : ownerId === authUserId
            ? t('common:workspaceScopePersonal', { defaultValue: 'Personal' })
            : t('common:workspaceScopePersonalOther', {
                defaultValue: 'Personal (member)',
              });
        return (
          <div
            className="cursor-pointer"
            onDoubleClick={() => handleRowDoubleClick(row.original)}
          >
            <Badge variant="outline">{label}</Badge>
          </div>
        );
      },
    },
    {
      header: t('description', { defaultValue: 'Description' }),
      accessorKey: 'description',
      cell: ({ row }) => (
        <div
          className="cursor-pointer"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <span className="text-muted-foreground line-clamp-2 text-sm">
            {row.original.description || '-'}
          </span>
        </div>
      ),
    },
    {
      header: t('promptType', { defaultValue: 'Type' }),
      accessorKey: 'prompt_type',
      cell: ({ row }) => {
        const type = (row.original.prompt_type as string) || 'completion';
        return (
          <div
            className="cursor-pointer"
            onDoubleClick={() => handleRowDoubleClick(row.original)}
          >
            <Badge
              variant={type === 'chat' ? 'default' : 'secondary'}
              className="text-xs"
            >
              {type}
            </Badge>
          </div>
        );
      },
    },
    {
      header: t('versionCount', { defaultValue: 'Versions' }),
      accessorKey: 'version_count',
      cell: ({ row }) => (
        <div
          className="cursor-pointer"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <span className="text-xs text-muted-foreground">
            {row.original.version_count}
          </span>
        </div>
      ),
    },
    {
      header: t('latestVersion', { defaultValue: 'Latest Version' }),
      accessorKey: 'version',
      cell: ({ row }) => (
        <div
          className="cursor-pointer"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <span className="text-xs text-muted-foreground">
            {row.original.version}
          </span>
        </div>
      ),
    },
    {
      header: t('updated_at', { defaultValue: 'Last Updated' }),
      accessorKey: 'updated_at',
      cell: ({ row }) => (
        <div
          className="cursor-pointer"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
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
      cell: ({ row }) => {
        const prompt = row.original;

        // The COPY action is not one of these three. It is a capability of its own
        // (`assets.copy_across_projects`), independently decided by the server, so a role
        // that may copy a visible asset into another project but not edit or delete it
        // here must still be offered the menu. Today the capability is owner-only and an
        // owner holds all three, so this condition never fires -- but the permission was
        // built to be grantable to other roles, and on the day it is, this early return
        // would silently remove the entry point in five of the six lists.
        if (
          !capabilities.canUpdatePrompts &&
          !capabilities.canCreatePrompts &&
          !capabilities.canDeletePrompts &&
          !capabilities.canCopyAssetsAcrossProjects
        ) {
          return null;
        }

        return (
          <div className="justify-end flex">
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  variant="ghost"
                  size="icon"
                  type="button"
                  data-test="prompt-row-actions-menu"
                  aria-label={t('rowActionsMenuAriaLabel', {
                    name: prompt.name,
                    defaultValue: `More options for prompt "${prompt.name}"`,
                  })}
                >
                  <MoreHorizontal className="size-4" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                {capabilities.canUpdatePrompts ? (
                  <DropdownMenuItem asChild>
                    <Link
                      href={hrefFor(prompt.id)}
                      className="flex items-center"
                    >
                      <Pencil className="size-4 mr-2" />{' '}
                      {t('edit', { defaultValue: 'Edit' })}
                    </Link>
                  </DropdownMenuItem>
                ) : null}
                {capabilities.canCreatePrompts ? (
                  <DropdownMenuItem onClick={() => handleDuplicate(prompt)}>
                    <Copy className="size-4 mr-2" />{' '}
                    {t('duplicate', { defaultValue: 'Duplicate' })}
                  </DropdownMenuItem>
                ) : null}
                {capabilities.canDeletePrompts ? (
                  <DropdownMenuItem
                    onClick={() => handleDelete(prompt)}
                    className="text-red-600"
                    data-test="prompt-row-delete"
                  >
                    <Trash className="size-4 mr-2" />{' '}
                    {t('delete', { defaultValue: 'Delete' })}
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
