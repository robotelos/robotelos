import { PageBody, PageHeader } from '~/components/app/page';

import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { SecretVersions } from '~/components/secrets/secret-versions';

import { loadMcpServer } from '../../_lib/server/load-mcp-server';
import { EditServerForm } from '../_components/edit-server-form';

interface PageProps {
  params: Promise<{ account: string; id: string }>;
}

export default async function EditMcpServerPage({ params }: PageProps) {
  const { account, id } = await params;
  const i18n = await createI18nServerInstance();
  const { server, secrets } = await loadMcpServer(account, id);

  const workspaceHomeHref = createWorkspaceAccountPath(
    pathsConfig.app.workspaceHome,
    account,
  );
  const workspaceMcpHref = createWorkspaceAccountPath(
    pathsConfig.app.workspaceMcp,
    account,
  );

  return (
    <>
      <PageHeader
        title={i18n.t('mcp:editServerTitle')}
        description={i18n.t('mcp:editServerDescription')}
        backButton={<PageBackButton href={workspaceMcpHref} />}
        breadcrumbs={
          <PageBreadcrumbItems
            items={[
              {
                label: i18n.t('common:agents'),
                href: workspaceHomeHref,
              },
              {
                label: i18n.t('mcp:pageTitle'),
                href: workspaceMcpHref,
              },
              { label: server.name },
            ]}
          />
        }
      />
      <PageBody className="w-full pb-32">
        <EditServerForm account={account} server={server} />
        {secrets.length > 0 ? <SecretVersions accountId={account} secrets={secrets} /> : null}
      </PageBody>
    </>
  );
}
