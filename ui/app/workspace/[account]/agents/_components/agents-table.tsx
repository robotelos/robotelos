'use client';

import { useState } from 'react';

import Link from 'next/link';
import { useParams, useRouter } from 'next/navigation';

import { WorkspaceScope } from '@robotelos/domain';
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
import { toast } from 'sonner';

import { EntityTable } from '~/components/entity-table';
import pathsConfig from '~/config/paths.config';
import { timeAgo } from '~/lib/utils/time-ago';
import { useWorkspaceCapabilities } from '~/workspace/[account]/_lib/use-workspace-capabilities';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import {
  deleteAgentAction,
  duplicateAgentAction,
  duplicatePersonalAgentAction,
} from '../_lib/server/actions/agent-actions';
import type { AgentWithVersion } from '../_lib/server/load-agents';

export function AgentsTable(props: {
  data: AgentWithVersion[];
  page: number;
  pageSize: number;
  pageCount: number;
  /** The signed-in user: tells the personal agents of the user from those of another member. */
  currentUserId: string;
}) {
  const router = useRouter();
  const { t } = useTranslation('agent');
  const { account } = useParams<{ account: string }>();
  const { currentUserId, ...tableProps } = props;
  const capabilities = useWorkspaceCapabilities();
  const [nowMs] = useState(() => Date.now());
  const agentsBasePath = useWorkspacePath(pathsConfig.app.workspaceAgents);

  return (
    <EntityTable
      {...tableProps}
      entityType="Agent"
      translationNamespace="agent"
      onDeleteAction={async (id) => {
        const result = await deleteAgentAction(account, { id });
        // A refusal comes back as data; thrown here, its message reaches the dialog.
        if (!result.success) throw new Error(result.message);
        router.refresh();
      }}
      onDuplicateAction={async (id) => {
        const result = await duplicateAgentAction(account, { id });
        if (!result.success) throw new Error(result.message);
      }}
      columns={(actions) =>
        getColumns(
          t,
          router,
          nowMs,
          agentsBasePath,
          actions,
          capabilities,
          currentUserId,
          account,
        )
      }
    />
  );
}

function getColumns(
  t: ReturnType<typeof useTranslation<'agent'>>['t'],
  router: ReturnType<typeof useRouter>,
  nowMs: number,
  agentsBasePath: string,
  {
    onDuplicate: handleDuplicate,
    onDelete: handleDelete,
  }: {
    onDuplicate: (agent: AgentWithVersion) => void;
    onDelete: (agent: AgentWithVersion) => void;
  },
  capabilities: ReturnType<typeof useWorkspaceCapabilities>,
  authUserId: string,
  account: string,
): ColumnDef<AgentWithVersion>[] {
  const hrefFor = (id: string) => `${agentsBasePath}/${id}`;

  const handleRowDoubleClick = (agent: AgentWithVersion) => {
    router.push(hrefFor(agent.id));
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
      header: t('agentScope', { defaultValue: 'Scope' }),
      accessorKey: 'scope',
      cell: ({ row }) => {
        const ownerId = row.original.owner_user_id ?? null;
        const label =
          row.original.scope === WorkspaceScope.Team
            ? t('agentScopeTeam', { defaultValue: 'Team' })
            : ownerId === authUserId
              ? t('agentScopePersonal', { defaultValue: 'Personal' })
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
      header: t('agentCategoryLabel', { defaultValue: 'Category' }),
      accessorKey: 'category',
      cell: ({ row }) => (
        <div
          className="cursor-pointer"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <span className="text-xs text-muted-foreground">
            {row.original.category || '-'}
          </span>
        </div>
      ),
    },
    {
      header: t('releaseCount', { defaultValue: 'Releases' }),
      accessorKey: 'release_count',
      cell: ({ row }) => (
        <div
          className="cursor-pointer"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <span className="text-xs text-muted-foreground">
            {row.original.release_count}
          </span>
        </div>
      ),
    },
    {
      header: t('latestRelease', { defaultValue: 'Latest Release' }),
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
        const agent = row.original;

        if (
          !capabilities.canUpdateAgents &&
          !capabilities.canCreateAgents &&
          !capabilities.canDeleteAgents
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
                  data-test="agent-row-actions-menu"
                  aria-label={t('rowActionsMenuAriaLabel', {
                    name: agent.name,
                    defaultValue: `More options for agent "${agent.name}"`,
                  })}
                >
                  <MoreHorizontal className="size-4" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                {capabilities.canUpdateAgents ? (
                  <DropdownMenuItem asChild>
                    <Link
                      href={hrefFor(agent.id)}
                      className="flex items-center"
                    >
                      <Pencil className="size-4 mr-2" />
                      {t('edit', { defaultValue: 'Edit' })}
                    </Link>
                  </DropdownMenuItem>
                ) : null}
                {capabilities.canCreateAgents ? (
                  <DropdownMenuItem onClick={() => handleDuplicate(agent)}>
                    <Copy className="size-4 mr-2" />
                    {t('duplicate', { defaultValue: 'Duplicate' })}
                  </DropdownMenuItem>
                ) : null}
                {capabilities.canCreateAgents &&
                agent.scope === WorkspaceScope.Team ? (
                  <DropdownMenuItem
                    onClick={async () => {
                      const result = await duplicatePersonalAgentAction(account, {
                        id: agent.id,
                      });

                      if (result.success && result.agentId) {
                        router.push(hrefFor(result.agentId));
                        return;
                      }
                      if (!result.success) {
                        toast.error(result.message);
                        return;
                      }

                      router.refresh();
                    }}
                  >
                    <Copy className="size-4 mr-2" />
                    {t('createPersonalCopy', {
                      defaultValue: 'Create Personal Copy',
                    })}
                  </DropdownMenuItem>
                ) : null}
                {capabilities.canDeleteAgents ? (
                  <DropdownMenuItem
                    onClick={() => handleDelete(agent)}
                    className="text-red-600"
                    data-test="agent-row-delete"
                  >
                    <Trash className="size-4 mr-2" />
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
