import { PageBody, PageHeader } from '~/components/app/page';

import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import {
  createWorkspaceAccountPath,
  default as pathsConfig,
} from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { EditPersonalityForm } from '../_components/edit-personality-form';
import { loadPersonality } from '../_lib/server/load-personality';

interface PersonalityPageProps {
  params: Promise<{ account: string; id: string }>;
}

export default async function PersonalityDetailPage({
  params,
}: PersonalityPageProps) {
  const { account, id } = await params;
  const [personality, i18n] = await Promise.all([
    loadPersonality(account, id),
    createI18nServerInstance(),
  ]);

  return (
    <>
      <PageHeader
        title={personality.name}
        description={i18n.t('personalities:editPersonalityDescription')}
        breadcrumbs={
          <PageBreadcrumbItems
            items={[
              {
                label: i18n.t('common:routes.agents'),
                href: createWorkspaceAccountPath(
                  pathsConfig.app.workspaceHome,
                  account,
                ),
              },
              {
                label: i18n.t('personalities:pageTitle'),
                href: createWorkspaceAccountPath(
                  pathsConfig.app.workspacePersonalities,
                  account,
                ),
              },
              { label: personality.name },
            ]}
          />
        }
        backButton={
          <PageBackButton
            href={createWorkspaceAccountPath(
              pathsConfig.app.workspacePersonalities,
              account,
            )}
          />
        }
      />
      <PageBody className="mx-auto w-full max-w-4xl pb-8">
        <EditPersonalityForm personality={personality} />
      </PageBody>
    </>
  );
}
