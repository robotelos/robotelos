// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { PageBody, PageHeader } from '~/components/app/page';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { withI18n } from '~/lib/i18n/with-i18n';

import { McpToolsFilters } from '../_components/mcp-tools-filters';
import { McpToolsTable } from '../_components/mcp-tools-table';
import { loadMcpToolsTabData, TOOLS_PAGE_SIZE } from '../_lib/server/load-mcp-tools';

type ToolsQuery = {
  page?: string;
  query?: string;
  server?: string;
  server_id?: string;
};

export async function generateMetadata() {
  const { t } = await createI18nServerInstance();
  return { title: t('mcp:toolsPageTitle') };
}

async function McpToolsPage(props: {
  params: Promise<{ account: string }>;
  searchParams: Promise<ToolsQuery>;
}) {
  const [{ t }, { account }, search] = await Promise.all([
    createI18nServerInstance(),
    props.params,
    props.searchParams,
  ]);

  const { toolsResult, serverOptions } = await loadMcpToolsTabData(account, {
    page: parseInt(search.page ?? '1', 10),
    query: search.query ?? '',
    serverId: search.server_id ?? search.server,
  });

  const crumbs = [
    {
      label: t('common:agents'),
      href: createWorkspaceAccountPath(pathsConfig.app.workspaceHome, account),
    },
    {
      label: t('mcp:pageTitle'),
      href: createWorkspaceAccountPath(pathsConfig.app.workspaceMcp, account),
    },
    { label: t('mcp:toolsTitle') },
  ];

  return (
    <>
      <PageHeader
        title={t('mcp:toolsTitle')}
        description={t('mcp:toolsDescription')}
        breadcrumbs={<PageBreadcrumbItems items={crumbs} />}
      />

      <PageBody className="space-y-4">
        <McpToolsFilters servers={serverOptions} />
        <McpToolsTable
          data={toolsResult.data}
          page={toolsResult.page}
          pageCount={toolsResult.pageCount}
          pageSize={TOOLS_PAGE_SIZE}
        />
      </PageBody>
    </>
  );
}

export default withI18n(McpToolsPage);
