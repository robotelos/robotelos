'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';

import { ColumnDef } from '@tanstack/react-table';
import { Code, FlaskConical } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import { DataTable } from '~/components/app/data-table';

import pathsConfig from '~/config/paths.config';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import type { McpToolRow } from '../_lib/mcp-wire';

interface McpToolsTableProps {
  data: McpToolRow[];
  page: number;
  pageSize: number;
  pageCount: number;
}

export function McpToolsTable(props: McpToolsTableProps) {
  const columns = useGetColumns();

  const { page, ...table } = props;

  return <DataTable {...table} pageIndex={page - 1} columns={columns} />;
}

function useGetColumns(): ColumnDef<McpToolRow>[] {
  const { t } = useTranslation('mcp');
  const router = useRouter();
  const workspaceMcpToolTestBasePath = useWorkspacePath(
    pathsConfig.app.workspaceMcpToolTest,
  );

  const hrefFor = (id: string | number) =>
    workspaceMcpToolTestBasePath.replace(':id', String(id));

  const handleRowDoubleClick = (tool: McpToolRow) => {
    router.push(hrefFor(String(tool.id)));
  };

  return [
    {
      header: t('toolName'),
      accessorKey: 'name',
      cell: ({ row }) => (
        <div
          className="flex cursor-pointer flex-col"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          <div className="flex items-center gap-2">
            <Code className="text-muted-foreground h-4 w-4" />
            <span className="font-medium">{row.original.name}</span>
          </div>
          {row.original.title && row.original.title !== row.original.name && (
            <span className="text-muted-foreground ml-6 text-sm">
              {row.original.title}
            </span>
          )}
        </div>
      ),
    },
    {
      header: t('description'),
      accessorKey: 'description',
      cell: ({ row }) => (
        <div
          className="max-w-md cursor-pointer truncate"
          onDoubleClick={() => handleRowDoubleClick(row.original)}
        >
          {row.original.description || (
            <span className="text-muted-foreground italic">
              {t('noDescription')}
            </span>
          )}
        </div>
      ),
    },
    {
      header: t('approvalStatus', { defaultValue: 'Approval' }),
      accessorKey: 'needsApproval',
      cell: ({ row }) => {
        const needsApproval = row.original.needsApproval;

        return (
          <div
            className="cursor-pointer"
            onDoubleClick={() => handleRowDoubleClick(row.original)}
          >
            <Badge variant={needsApproval ? 'destructive' : 'secondary'}>
              {needsApproval
                ? t('approvalRequired', { defaultValue: 'Requires approval' })
                : t('approvalNotRequired', { defaultValue: 'Auto-approved' })}
            </Badge>
          </div>
        );
      },
    },
    {
      header: t('server'),
      accessorKey: 'serverName',
      cell: ({ row }) => {
        const serverName = row.original.serverName;

        return (
          <div
            className="cursor-pointer"
            onDoubleClick={() => handleRowDoubleClick(row.original)}
          >
            <span className="text-sm text-muted-foreground">
              {serverName || 'Unknown Server'}
            </span>
          </div>
        );
      },
    },
    {
      header: '',
      id: 'actions',
      cell: ({ row }) => {
        const tool = row.original;

        return (
          <div className="flex justify-end gap-2">
            <Button asChild variant="ghost" size="icon">
              <Link href={hrefFor(String(tool.id))}>
                <FlaskConical className="size-4" />
                <span className="sr-only">
                  {t('testTool', { defaultValue: 'Test Tool' })}
                </span>
              </Link>
            </Button>
          </div>
        );
      },
    },
  ];
}
