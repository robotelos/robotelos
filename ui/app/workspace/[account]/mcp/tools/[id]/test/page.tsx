import { PageBody, PageHeader } from '~/components/app/page';

import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { withI18n } from '~/lib/i18n/with-i18n';

import { McpToolTestView } from '../../../_components/mcp-tool-test-view';
import { loadMcpTool } from '../../../_lib/server/load-mcp-tool';

export const generateMetadata = async () => {
  const i18n = await createI18nServerInstance();
  const title = i18n.t('mcp:toolTestTitle');
  return { title };
};

interface PageProps {
  params: Promise<{ account: string; id: string }>;
}

async function McpToolTestPage({ params }: PageProps) {
  const { account, id } = await params;

  // A tool that is not there is a missing page (the loader answers notFound).
  const toolData = await loadMcpTool(account, id);

  const tool = toolData.tool;
  const i18n = await createI18nServerInstance();

  const workspaceHomeHref = createWorkspaceAccountPath(
    pathsConfig.app.workspaceHome,
    account,
  );
  const workspaceMcpHref = createWorkspaceAccountPath(
    pathsConfig.app.workspaceMcp,
    account,
  );
  const workspaceMcpToolsHref = `${workspaceMcpHref}/tools`;

  const breadcrumbs = (
    <PageBreadcrumbItems
      items={[
        { label: i18n.t('common:agents'), href: workspaceHomeHref },
        { label: i18n.t('mcp:pageTitle'), href: workspaceMcpHref },
        {
          label: i18n.t('mcp:toolsTitle'),
          href: workspaceMcpToolsHref,
        },
        { label: tool.title ?? tool.name },
      ]}
    />
  );

  return (
    <>
      <PageHeader
        title={tool.title ?? tool.name}
        description={i18n.t('mcp:toolTestDescription')}
        backButton={<PageBackButton href={workspaceMcpToolsHref} />}
        breadcrumbs={breadcrumbs}
      />

      <PageBody className="space-y-6">
        <McpToolTestView
          account={account}
          tool={tool}
          server={toolData.server}
        />
      </PageBody>
    </>
  );
}

export default withI18n(McpToolTestPage);
