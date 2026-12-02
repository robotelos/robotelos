'use client';

import { useTranslation } from 'react-i18next';

import { TableFilterSelect, TableFilterText, TableFiltersBar, TableFiltersClear } from '~/components/app/table-filters';

import { MCP_TOOLS_FILTER_PARAM } from '../_lib/mcp-filter-params';

type ServerOption = {
  id: string;
  name: string;
};

interface McpToolsFiltersProps {
  servers: ServerOption[];
}

export function McpToolsFilters({ servers }: McpToolsFiltersProps) {
  const { t } = useTranslation('mcp');

  return (
    <TableFiltersBar className="flex flex-col gap-4 sm:flex-row">
      <TableFilterText
        paramName={MCP_TOOLS_FILTER_PARAM.query}
        placeholder={t('searchTools', { defaultValue: 'Search tools...' })}
        className="max-w-md flex-1"
      />

      <TableFilterSelect
        paramName={MCP_TOOLS_FILTER_PARAM.server_id}
        options={servers.map((s) => ({ value: s.id, label: s.name }))}
        placeholder={t('allServers', { defaultValue: 'All Servers' })}
        className="w-[200px]"
      />

      <TableFiltersClear paramNames={[MCP_TOOLS_FILTER_PARAM.query, MCP_TOOLS_FILTER_PARAM.server_id]} />
    </TableFiltersBar>
  );
}
