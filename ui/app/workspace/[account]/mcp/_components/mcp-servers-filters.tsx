'use client';

import { useTranslation } from 'react-i18next';

import { TableFilterSelect, TableFilterText, TableFiltersBar, TableFiltersClear } from '~/components/app/table-filters';

import { MCP_SERVERS_FILTER_PARAM } from '../_lib/mcp-filter-params';

export function McpServersFilters() {
  const { t } = useTranslation('mcp');

  return (
    <TableFiltersBar className="flex flex-col gap-4 sm:flex-row">
      <TableFilterText
        paramName={MCP_SERVERS_FILTER_PARAM.query}
        placeholder={t('searchServers', { defaultValue: 'Search servers...' })}
        className="max-w-md flex-1"
      />

      <TableFilterSelect
        paramName={MCP_SERVERS_FILTER_PARAM.status}
        options={[
          {
            value: 'connected',
            label: t('statusConnected', { defaultValue: 'Connected' }),
          },
          {
            value: 'healthy',
            label: t('statusHealthy', { defaultValue: 'Healthy' }),
          },
          {
            value: 'degraded',
            label: t('statusDegraded', { defaultValue: 'Degraded' }),
          },
          {
            value: 'unhealthy',
            label: t('statusUnhealthy', { defaultValue: 'Unhealthy' }),
          },
          {
            value: 'unknown',
            label: t('statusUnknown', { defaultValue: 'Not checked yet' }),
          },
          {
            value: 'disconnected',
            label: t('statusDisconnected', { defaultValue: 'Disconnected' }),
          },
        ]}
        placeholder={t('allStatuses', { defaultValue: 'All Statuses' })}
        className="w-[180px]"
      />
      <TableFiltersClear paramNames={[MCP_SERVERS_FILTER_PARAM.query, MCP_SERVERS_FILTER_PARAM.status]} />
    </TableFiltersBar>
  );
}
