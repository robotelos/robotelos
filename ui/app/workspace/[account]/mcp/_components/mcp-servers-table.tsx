'use client';

import Link from 'next/link';
import { useState, useTransition } from 'react';
import { isActionRefusal } from '~/lib/action-refusal';
import { useRouter } from 'next/navigation';
import { Badge } from '~/components/ui/badge';
import { ColumnDef } from '@tanstack/react-table';
import { Button } from '~/components/ui/button';
import { HeartPulse, LinkIcon, MoreVertical, RefreshCw, Trash, Unplug, Zap } from 'lucide-react';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '~/components/ui/dropdown-menu';
import { useTranslation } from 'react-i18next';
import { DataTable } from '~/components/app/data-table';
import { toast } from 'sonner';
import { timeAgo } from '~/lib/utils/time-ago';
import pathsConfig from '~/config/paths.config';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';
import type { McpServerRow } from '../_lib/mcp-wire';
import { checkMcpServerHealthAction, syncMcpServerToolsAction, unarchiveMcpServerAction } from '../_lib/server/mcp-server-actions';
import { ConfirmDeleteServerModal } from './confirm-delete-server-modal';
import { ConfirmDisconnectConnectionModal } from './confirm-disconnect-connection-modal';

interface MCPServersTableProps {
  data: McpServerRow[];
  page: number;
  pageSize: number;
  pageCount: number;
  /** The account of the page URL; every action works in it. */
  account: string;
}

export function MCPServersTable({ account, page, ...props }: MCPServersTableProps) {
  const [serverToDelete, setServerToDelete] = useState<{
    id: string;
    name: string;
    version: number;
  } | null>(null);
  const [connectionToDisconnect, setConnectionToDisconnect] = useState<{
    id: string;
    name: string;
    version: number;
  } | null>(null);

  const columns = useGetColumns({
    account,
    onDisconnect: (server) =>
      setConnectionToDisconnect({
        id: server.id,
        name: server.title || server.name,
        version: server.version,
      }),
    onDeleteServer: (server) =>
      setServerToDelete({
        id: server.id,
        name: server.name,
        version: server.version,
      }),
  });

  return (
    <>
      <DataTable {...props} pageIndex={page - 1} columns={columns} />
      {serverToDelete ? (
        <ConfirmDeleteServerModal
          key={serverToDelete.id}
          account={account}
          server={serverToDelete}
          onOpenChangeAction={(open) => {
            // By id: a dialog closed mid-flight must not close the next one.
            const { id } = serverToDelete;
            if (!open) setServerToDelete((s) => (s?.id === id ? null : s));
          }}
        />
      ) : null}
      {connectionToDisconnect ? (
        <ConfirmDisconnectConnectionModal
          key={connectionToDisconnect.id}
          account={account}
          connection={connectionToDisconnect}
          onOpenChangeAction={(open) => {
            const { id } = connectionToDisconnect;
            if (!open)
              setConnectionToDisconnect((c) => (c?.id === id ? null : c));
          }}
        />
      ) : null}
    </>
  );
}

function useGetColumns({
  account,
  onDisconnect,
  onDeleteServer,
}: {
  account: string;
  onDisconnect: (server: McpServerRow) => void;
  onDeleteServer: (server: McpServerRow) => void;
}): ColumnDef<McpServerRow>[] {
  const { t } = useTranslation('mcp');
  const [pending, startTransition] = useTransition();
  const router = useRouter();
  const [nowMs] = useState(() => Date.now());
  const workspaceMcpPath = useWorkspacePath(pathsConfig.app.workspaceMcp);
  const workspaceMcpServerPath = useWorkspacePath(
    pathsConfig.app.workspaceMcpServer,
  );

  const hrefForServer = (serverId: string) =>
    workspaceMcpServerPath.replace(':id', serverId);

  const handleViewTools = (serverId: string) => {
    router.push(`${workspaceMcpPath}?tab=tools&server_id=${serverId}`);
  };

  const handleSync = (server: McpServerRow) => {
    startTransition(async () => {
      try {
        const result = await syncMcpServerToolsAction(account, server.id, server.environment);
        // A refusal comes back as data (a thrown message is masked in production builds).
        if (isActionRefusal(result)) {
          toast.error(result.message);
          return;
        }
        toast.success(
          t('syncSuccess', { defaultValue: 'MCP tools synced successfully' }),
        );
        router.refresh();
      } catch (error) {
        toast.error(
          error instanceof Error
            ? error.message
            : t('syncError', { defaultValue: 'Failed to sync MCP tools' }),
        );
      }
    });
  };

  const handleCheckHealth = (server: McpServerRow) => {
    startTransition(async () => {
      try {
        const result = await checkMcpServerHealthAction(account, server.id, server.environment);
        if (isActionRefusal(result)) {
          toast.error(result.message);
          return;
        }
        toast.success(
          t('healthChecked', {
            defaultValue: 'Health checked: {{status}}',
            status: result.status,
          }),
        );
        router.refresh();
      } catch (error) {
        toast.error(
          error instanceof Error
            ? error.message
            : t('healthError', { defaultValue: 'Failed to check health' }),
        );
      }
    });
  };

  const handleReconnect = (server: McpServerRow) => {
    startTransition(async () => {
      try {
        const result = await unarchiveMcpServerAction(account, server.id, server.version);
        if (isActionRefusal(result)) {
          toast.error(result.message);
          return;
        }
        toast.success(
          t('serverReconnected', { defaultValue: 'MCP server reconnected' }),
        );
        router.refresh();
      } catch (error) {
        toast.error(
          error instanceof Error
            ? error.message
            : t('reconnectError', {
                defaultValue: 'Failed to reconnect MCP server',
              }),
        );
      }
    });
  };

  return [
    {
      header: t('name'),
      accessorKey: 'name',
      cell: ({ row }) => {
        const server = row.original;
        const primary = server.title || server.name;
        const secondary = server.title ? server.name : server.url;

        return (
          <div className="flex flex-col gap-1">
            <Link
              href={hrefForServer(server.id)}
              className="font-medium hover:underline"
            >
              {primary || t('unnamed', { defaultValue: 'Unnamed server' })}
            </Link>
            <span className="text-sm text-muted-foreground">{secondary}</span>
          </div>
        );
      },
    },
    {
      header: t('status'),
      accessorKey: 'status',
      cell: ({ row }) => {
        const { status, archived, healthPercentage } = row.original;
        if (archived) {
          return (
            <Badge variant="outline">
              {t('statusDisconnected', { defaultValue: 'Disconnected' })}
            </Badge>
          );
        }
        const variant =
          status === 'healthy'
            ? 'default'
            : status === 'degraded'
              ? 'secondary'
              : status === 'unhealthy'
                ? 'destructive'
                : 'outline';

        return (
          <Badge variant={variant} className="capitalize">
            {status || t('unknown', { defaultValue: 'unknown' })}
            {healthPercentage === null ? '' : ` ${healthPercentage}%`}
          </Badge>
        );
      },
    },
    {
      header: t('transportType'),
      accessorKey: 'transport',
      cell: ({ row }) => (
        <span className="text-sm text-muted-foreground">
          {row.original.transport === 'sse'
            ? t('transportSseShort', { defaultValue: 'SSE' })
            : t('transportHttpShort', { defaultValue: 'Streamable HTTP' })}
        </span>
      ),
    },
    {
      header: t('tools'),
      id: 'toolsCount',
      cell: ({ row }) => {
        const server = row.original;

        return (
          <button
            onClick={() => handleViewTools(server.id)}
            className="hover:text-foreground text-muted-foreground flex cursor-pointer items-center gap-1 transition-colors"
            title={t('viewTools', {
              defaultValue: 'View tools for this server',
            })}
          >
            <Zap className="size-4" />
            <span className="text-xs hover:underline">{server.toolCount}</span>
          </button>
        );
      },
    },
    {
      header: t('lastSync', { defaultValue: 'Last Sync' }),
      id: 'lastSyncedAt',
      cell: ({ row }) => {
        const at = row.original.lastSyncedAt;

        if (!at) {
          return (
            <span className="text-xs text-muted-foreground">
              {t('never', { defaultValue: 'Never' })}
            </span>
          );
        }

        return (
          <span
            className="text-xs text-muted-foreground"
            suppressHydrationWarning
          >
            {timeAgo(at, nowMs)}
          </span>
        );
      },
    },
    {
      header: '',
      id: 'actions',
      cell: ({ row }) => {
        const server = row.original;

        return (
          <div className="justify-end flex">
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="ghost" size="icon" disabled={pending}>
                  <MoreVertical className="size-4" />
                  <span className="sr-only">{t('actions')}</span>
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem asChild>
                  <Link
                    href={hrefForServer(server.id)}
                    className="flex items-center"
                  >
                    <LinkIcon className="size-4 mr-2" />
                    {t('openServer', {
                      defaultValue: 'Open server catalog entry',
                    })}
                  </Link>
                </DropdownMenuItem>
                <DropdownMenuItem onClick={() => handleViewTools(server.id)}>
                  <Zap className="size-4 mr-2" />
                  {t('viewTools')}
                </DropdownMenuItem>
                {server.archived ? (
                  <DropdownMenuItem onClick={() => handleReconnect(server)}>
                    <RefreshCw className="size-4 mr-2" />
                    {t('reconnect', { defaultValue: 'Reconnect' })}
                  </DropdownMenuItem>
                ) : (
                  <>
                    <DropdownMenuItem onClick={() => handleSync(server)}>
                      <RefreshCw className="size-4 mr-2" />
                      {t('syncTools')}
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      onClick={() => handleCheckHealth(server)}
                    >
                      <HeartPulse className="size-4 mr-2" />
                      {t('checkHealth', { defaultValue: 'Check health' })}
                    </DropdownMenuItem>
                  </>
                )}
                <DropdownMenuSeparator />
                {server.archived ? null : (
                  <DropdownMenuItem
                    onClick={() => onDisconnect(server)}
                    className="text-destructive"
                  >
                    <Unplug className="size-4 mr-2" />
                    {t('disconnect', { defaultValue: 'Disconnect' })}
                  </DropdownMenuItem>
                )}
                <DropdownMenuItem
                  onClick={() => onDeleteServer(server)}
                  className="text-destructive"
                  data-testid="mcp-delete-server"
                >
                  <Trash className="size-4 mr-2" />
                  {t('deleteServerMenuItem', {
                    defaultValue: 'Delete server…',
                  })}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        );
      },
    },
  ];
}
