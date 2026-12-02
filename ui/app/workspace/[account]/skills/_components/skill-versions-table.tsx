'use client';

import { ColumnDef } from '@tanstack/react-table';
import { useTranslation } from 'react-i18next';

import { Badge } from '~/components/ui/badge';
import { DataTable } from '~/components/app/data-table';

import { formatRelativeTime } from '~/lib/format-relative-time';

import { SkillVersionWithEnvironments } from '../_lib/server/load-skill-versions';

interface SkillVersionsTableProps {
  data: SkillVersionWithEnvironments[];
  currentVersionId?: string;
}

export function SkillVersionsTable({
  data,
  currentVersionId,
}: SkillVersionsTableProps) {
  const columns = useGetColumns(currentVersionId);
  return <DataTable data={data} columns={columns} />;
}

function formatEnvironmentUsageTitle(
  environment: SkillVersionWithEnvironments['environments'][number],
) {
  if (environment.used_directly && environment.root_agent_names.length === 0) {
    return `Directly deployed to ${environment.environment_name}`;
  }

  if (environment.used_directly) {
    return `Directly deployed and used via ${environment.root_agent_names.join(', ')}`;
  }

  if (environment.root_agent_names.length === 0) {
    return `Used in ${environment.environment_name}`;
  }

  return `Used via ${environment.root_agent_names.join(', ')}`;
}

function useGetColumns(
  currentVersionId?: string,
): ColumnDef<SkillVersionWithEnvironments>[] {
  const { t } = useTranslation('skills');

  return [
    {
      header: t('version', { defaultValue: 'Version' }),
      accessorKey: 'version',
      cell: ({ row }) => (
        <Badge
          variant={row.original.id === currentVersionId ? 'default' : 'outline'}
          className={`font-mono ${
            row.original.id === currentVersionId
              ? 'border-green-200 bg-green-100 text-green-700'
              : 'border-gray-200 bg-gray-50 text-gray-700'
          }`}
        >
          v{row.original.version}
          {row.original.id === currentVersionId && (
            <span className="ml-1 text-xs">Current</span>
          )}
        </Badge>
      ),
    },
    {
      header: t('tools', { defaultValue: 'Tools' }),
      accessorKey: 'tools_count',
      cell: ({ row }) => {
        const toolsCount = row.original.tools_count || 0;
        return (
          <Badge
            variant="secondary"
            className="border-primary/25 bg-accent text-accent-foreground"
          >
            {toolsCount} tools
          </Badge>
        );
      },
    },
    {
      header: t('environments', { defaultValue: 'Environments' }),
      accessorKey: 'environments',
      cell: ({ row }) => {
        const environments = row.original.environments;

        if (environments.length === 0) {
          return <span className="text-sm text-muted-foreground">—</span>;
        }

        return (
          <div className="flex flex-wrap gap-1">
            {environments.map((environment) => (
              <Badge
                key={`${row.original.id}-${environment.environment_id}`}
                variant="outline"
                title={formatEnvironmentUsageTitle(environment)}
                className="border-amber-200 bg-amber-50 text-amber-800"
              >
                {environment.environment_label ?? environment.environment_name}
                {!environment.used_directly &&
                environment.root_agent_names.length > 0 ? (
                  <span className="ml-1 text-xs">
                    via {environment.root_agent_names.length}
                  </span>
                ) : null}
              </Badge>
            ))}
          </div>
        );
      },
    },
    {
      header: t('status', { defaultValue: 'Status' }),
      accessorKey: 'status',
      cell: ({ row }) => {
        const status = row.original.status;
        const isPublished = status === 'published';
        const isArchived = status === 'archived';

        return (
          <Badge
            variant={isPublished ? 'default' : 'secondary'}
            className={`capitalize ${
              isPublished
                ? 'border-green-200 bg-green-100 text-green-700'
                : isArchived
                  ? 'border-gray-200 bg-gray-100 text-gray-600'
                  : 'border-primary/25 bg-accent text-accent-foreground'
            }`}
          >
            {status}
          </Badge>
        );
      },
    },
    {
      header: t('lastUpdatedBy', { defaultValue: 'Last Updated By' }),
      accessorKey: 'updated_by',
      cell: ({ row }) => (
        <span className="text-sm">
          {row.original.updated_by ? 'User' : '—'}
        </span>
      ),
    },
    {
      header: t('lastUpdated', { defaultValue: 'Last Updated' }),
      accessorKey: 'updated_at',
      cell: ({ row }) => (
        <span className="text-sm text-muted-foreground">
          {formatRelativeTime(row.original.updated_at)}
        </span>
      ),
    },
  ];
}
