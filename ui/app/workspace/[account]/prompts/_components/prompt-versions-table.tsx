'use client';

import React from 'react';

import { ColumnDef } from '@tanstack/react-table';
import { useTranslation } from 'react-i18next';

import { Badge } from '~/components/ui/badge';
import { DataTable } from '~/components/app/data-table';

import { formatRelativeTime } from '~/lib/format-relative-time';

import { PromptVersionWithDetails } from '../_lib/server/load-prompt-versions';

interface PromptVersionsTableProps {
  data: PromptVersionWithDetails[];
  currentVersionId?: string;
}

export function PromptVersionsTable({ data }: PromptVersionsTableProps) {
  const columns = useGetColumns();
  return <DataTable data={data} columns={columns} />;
}

function useGetColumns(): ColumnDef<PromptVersionWithDetails>[] {
  const { t } = useTranslation('prompts');

  return [
    {
      header: t('version', { defaultValue: 'Version' }),
      accessorKey: 'version',
      cell: ({ row }) => (
        <Badge
          variant={row.original.is_current ? 'default' : 'outline'}
          className={`font-mono ${
            row.original.is_current
              ? 'border-green-200 bg-green-100 text-green-700'
              : 'border-gray-200 bg-gray-50 text-gray-700'
          }`}
        >
          v{row.original.version}
          {row.original.is_current && (
            <span className="ml-1 text-xs">Current</span>
          )}
        </Badge>
      ),
    },
    {
      header: t('status', { defaultValue: 'Status' }),
      accessorKey: 'status',
      cell: ({ row }) => {
        const status = row.original.status;
        const isActive = status === 'active';
        const isArchived = status === 'archived';

        return (
          <Badge
            variant={isActive ? 'default' : 'secondary'}
            className={`capitalize ${
              isActive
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
      header: t('visibility', { defaultValue: 'Visibility' }),
      accessorKey: 'visibility',
      cell: ({ row }) => {
        const visibility = row.original.visibility;
        const isPublic = visibility === 'public';

        return (
          <Badge
            variant={isPublic ? 'default' : 'outline'}
            className={`capitalize ${
              isPublic
                ? 'border-primary/25 bg-accent text-accent-foreground'
                : 'border-gray-200 bg-gray-50 text-gray-700'
            }`}
          >
            {visibility}
          </Badge>
        );
      },
    },
    {
      header: t('usedByAgents', { defaultValue: 'Used by agents' }),
      accessorKey: 'used_by_agents',
      cell: ({ row }) => {
        const usages = row.original.used_by_agents;
        const environments = row.original.environments;

        return (
          <div className="space-y-1">
            {usages.length > 0 ? (
              <div className="flex flex-wrap gap-1">
                {usages.map((usage) => (
                  <Badge
                    key={`${usage.agent_release_id}-${usage.slot}`}
                    variant="outline"
                    title={`${usage.agent_name} v${usage.agent_release} · ${formatUsageSlot(usage.slot)}`}
                    className="border-amber-200 bg-amber-50 text-amber-800"
                  >
                    {usage.agent_name}
                    <span className="ml-1 text-xs">v{usage.agent_release}</span>
                  </Badge>
                ))}
              </div>
            ) : (
              <span className="text-sm text-muted-foreground">—</span>
            )}

            {environments.length > 0 ? (
              <div className="text-muted-foreground flex flex-wrap items-center gap-1 text-xs">
                <span>Deployed:</span>
                {environments.map((environment) => (
                  <Badge
                    key={environment.environment_id}
                    variant="outline"
                    title={formatEnvironmentUsageTitle(environment)}
                    className="border-gray-200 bg-gray-50 text-gray-700"
                  >
                    {formatEnvironmentLabel(environment)}
                  </Badge>
                ))}
              </div>
            ) : null}
          </div>
        );
      },
    },
    {
      header: t('lastUpdatedBy', { defaultValue: 'Last Updated By' }),
      accessorKey: 'updated_by',
      cell: ({ row }) => (
        <span className="text-sm" title={row.original.updated_by ?? undefined}>
          {row.original.updated_by_label}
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

function formatUsageSlot(
  slot: PromptVersionWithDetails['used_by_agents'][number]['slot'],
) {
  if (slot === 'personality') {
    return 'personality prompt';
  }

  if (slot === 'linked') {
    return 'linked prompt';
  }

  return 'primary prompt';
}

function formatEnvironmentLabel(
  environment: PromptVersionWithDetails['environments'][number],
) {
  return environment.environment_label ?? environment.environment_name;
}

function formatEnvironmentUsageTitle(
  environment: PromptVersionWithDetails['environments'][number],
) {
  const agentCount = environment.root_agent_names.length;

  if (agentCount === 0) {
    return `${formatEnvironmentLabel(environment)} deployment`;
  }

  return `${formatEnvironmentLabel(environment)} · ${environment.root_agent_names.join(', ')}`;
}
