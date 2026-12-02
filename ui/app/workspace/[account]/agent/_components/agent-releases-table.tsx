'use client';

import { ColumnDef } from '@tanstack/react-table';
import { useTranslation } from 'react-i18next';

import { Badge } from '~/components/ui/badge';
import { DataTable } from '~/components/app/data-table';

import { formatRelativeTime } from '~/lib/format-relative-time';

import type { AgentRelease } from '../_lib/server/load-agent-releases';

interface AgentReleasesTableProps {
  data: AgentRelease[];
  currentReleaseId?: string;
}

export function AgentReleasesTable({
  data,
  currentReleaseId,
}: AgentReleasesTableProps) {
  const columns = useGetColumns(currentReleaseId);

  return <DataTable data={data} columns={columns} />;
}

function useGetColumns(currentReleaseId?: string): ColumnDef<AgentRelease>[] {
  const { t } = useTranslation('agent');

  return [
    {
      header: t('release', { defaultValue: 'Release' }),
      accessorKey: 'version',
      cell: ({ row }) => (
        <Badge
          data-test="agent-release-row"
          data-version={row.original.version}
          variant={row.original.id === currentReleaseId ? 'default' : 'outline'}
          className={`font-mono ${
            row.original.id === currentReleaseId
              ? 'border-green-200 bg-green-100 text-green-700'
              : 'border-gray-200 bg-gray-50 text-gray-700'
          }`}
        >
          v{row.original.version}
          {row.original.id === currentReleaseId && (
            <span className="ml-1 text-xs">Current</span>
          )}
        </Badge>
      ),
    },
    {
      header: t('status', { defaultValue: 'Status' }),
      accessorKey: 'status',
      cell: ({ row }) => (
        <span className="text-sm" data-test="agent-release-status">
          {row.original.status}
        </span>
      ),
    },
    {
      // The content address of the release: what a deployment serves.
      header: t('releaseDigest', { defaultValue: 'Digest' }),
      accessorKey: 'digest',
      cell: ({ row }) => (
        <span
          className="text-muted-foreground font-mono text-xs"
          title={row.original.digest || undefined}
        >
          {row.original.digest
            ? row.original.digest.replace(/^sha256:/, '').slice(0, 12)
            : '—'}
        </span>
      ),
    },
    {
      header: t('createdAt', { defaultValue: 'Created At' }),
      accessorKey: 'created_at',
      cell: ({ row }) => (
        <span className="text-sm text-muted-foreground">
          {formatRelativeTime(row.original.created_at)}
        </span>
      ),
    },
  ];
}
