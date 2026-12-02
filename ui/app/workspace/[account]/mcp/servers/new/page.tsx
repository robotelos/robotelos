import { PageBody, PageHeader } from '~/components/app/page';

import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { withI18n } from '~/lib/i18n/with-i18n';

import { CreateServerForm } from '../_components/create-server-form';

async function NewMcpServerPage(props: {
  params: Promise<{ account: string }>;
}) {
  const i18n = await createI18nServerInstance();
  const { account } = await props.params;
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
        title={i18n.t('mcp:createServerTitle')}
        description={i18n.t('mcp:createServerDescription')}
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
              { label: i18n.t('common:new') },
            ]}
          />
        }
      />
      <PageBody className="w-full pb-32">
        <CreateServerForm account={account} />
      </PageBody>
    </>
  );
}

export default withI18n(NewMcpServerPage);
