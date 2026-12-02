import { Server, Wrench } from 'lucide-react';

import { PageBody } from '~/components/app/page';

import {
  hasActiveListFilters,
  listFirstPageHref,
  resolveListState,
} from '~/components/list-state';
import { ListStateView, listNoMatchesText } from '~/components/list-state-view';
import {
  createWorkspaceAccountPath,
  default as pathsConfig,
} from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { withI18n } from '~/lib/i18n/with-i18n';

import { McpPageHeader } from './_components/mcp-page-header';
import { McpServersFilters } from './_components/mcp-servers-filters';
import { MCPServersTable } from './_components/mcp-servers-table';
import { McpTabs } from './_components/mcp-tabs';
import { McpToolsFilters } from './_components/mcp-tools-filters';
import { McpToolsTable } from './_components/mcp-tools-table';
import {
  MCP_SERVERS_FILTER_PARAM_KEYS,
  MCP_TOOLS_FILTER_PARAM_KEYS,
} from './_lib/mcp-filter-params';
import { loadMcpServersTabData } from './_lib/server/load-mcp-servers';
import { loadMcpToolsTabData } from './_lib/server/load-mcp-tools';

interface SearchParams {
  page?: string;
  tab?: string;
  query?: string;
  category?: string;
  server_id?: string;
  status?: string;
}

export const generateMetadata = async () => {
  const i18n = await createI18nServerInstance();
  const title = i18n.t('mcp:pageTitle');
  return { title };
};

async function McpPage(props: {
  params: Promise<{ account: string }>;
  searchParams: Promise<SearchParams>;
}) {
  const { account } = await props.params;
  const searchParams = await props.searchParams;

  const page = parseInt(searchParams.page ?? '1', 10);
  const activeTab = searchParams.tab === 'tools' ? 'tools' : 'servers';
  const query = searchParams.query ?? '';
  const serverId = searchParams.server_id;
  const status = searchParams.status;
  return (
    <>
      {/* Every control is shown; the database refuses what the role may not do (see use-workspace-capabilities). */}
      <McpPageHeader canManage />

      <PageBody className={'space-y-4'}>
        <McpTabs activeTab={activeTab} />

        {activeTab === 'servers' ? (
          <McpServersSection
            account={account}
            page={page}
            query={query}
            status={status}
          />
        ) : (
          <McpToolsSection
            account={account}
            page={page}
            query={query}
            serverId={serverId}
          />
        )}
      </PageBody>
    </>
  );
}

export default withI18n(McpPage);

async function McpServersSection(props: {
  account: string;
  page: number;
  query: string;
  status?: string;
}) {
  const { account, page, query, status } = props;
  const i18n = await createI18nServerInstance();
  const result = await loadMcpServersTabData(account, {
    page,
    query,
    status,
  });

  const listState = resolveListState({
    rowCount: result.data.length,
    page,
    hasActiveFilters: hasActiveListFilters(
      { query, status },
      MCP_SERVERS_FILTER_PARAM_KEYS,
    ),
  });

  return (
    <>
      {listState === 'empty' ? null : <McpServersFilters />}
      <ListStateView
        state={listState}
        empty={{
          icon: Server,
          title: i18n.t('mcp:listEmptyServers.title'),
          description: i18n.t('mcp:listEmptyServers.description'),
          // The header carries "Connect server" on both tabs (#1287 review).
        }}
        noMatches={{
          ...listNoMatchesText(i18n.t),
          clearHref: createWorkspaceAccountPath(
            pathsConfig.app.workspaceMcp,
            account,
          ),
          firstPageHref: listFirstPageHref(
            createWorkspaceAccountPath(pathsConfig.app.workspaceMcp, account),
            { query, status },
          ),
        }}
      >
        <MCPServersTable
          data={result.data}
          page={result.page}
          pageSize={result.pageSize}
          pageCount={result.pageCount}
          account={account}
        />
      </ListStateView>
    </>
  );
}

async function McpToolsSection(props: {
  account: string;
  page: number;
  query: string;
  serverId?: string;
}) {
  const { account, page, query, serverId } = props;
  const i18n = await createI18nServerInstance();
  const { toolsResult, serverOptions } = await loadMcpToolsTabData(account, {
    page,
    query,
    serverId,
  });

  const listState = resolveListState({
    rowCount: toolsResult.data.length,
    page,
    hasActiveFilters: hasActiveListFilters(
      { query, server_id: serverId },
      MCP_TOOLS_FILTER_PARAM_KEYS,
    ),
  });

  return (
    <>
      {listState === 'empty' ? null : (
        <McpToolsFilters servers={serverOptions} />
      )}
      <ListStateView
        state={listState}
        empty={{
          icon: Wrench,
          title: i18n.t('mcp:listEmptyTools.title'),
          // With servers connected, the next step is their tool discovery,
          // not connecting another one.
          description:
            serverOptions.length > 0
              ? i18n.t('mcp:listEmptyTools.descriptionWithServers')
              : i18n.t('mcp:listEmptyTools.description'),
        }}
        noMatches={{
          ...listNoMatchesText(i18n.t),
          clearHref: `${createWorkspaceAccountPath(
            pathsConfig.app.workspaceMcp,
            account,
          )}?tab=tools`,
          firstPageHref: listFirstPageHref(
            createWorkspaceAccountPath(pathsConfig.app.workspaceMcp, account),
            { tab: 'tools', query, server_id: serverId },
          ),
        }}
      >
        <McpToolsTable
          data={toolsResult.data}
          page={toolsResult.page}
          pageSize={toolsResult.pageSize}
          pageCount={toolsResult.pageCount}
        />
      </ListStateView>
    </>
  );
}
