// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { PageBody, PageHeader } from '~/components/app/page';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { withI18n } from '~/lib/i18n/with-i18n';

import { ProjectSettingsContent } from './_components/project-settings-content';

export async function generateMetadata() {
  const { t } = await createI18nServerInstance();
  return { title: t('teams:settings.pageTitle') };
}

// Workspace settings: header plus the settings container. Features the Control API
// cannot do yet are left out (see project-settings-content.tsx).
async function WorkspaceSettingsPage({ params }: { params: Promise<{ account: string }> }) {
  const [{ t }, { account }] = await Promise.all([createI18nServerInstance(), params]);

  const crumbs = [
    {
      label: t('common:routes.dashboard'),
      href: createWorkspaceAccountPath(pathsConfig.app.workspaceHome, account),
    },
    { label: t('teams:settings.pageTitle') },
  ];

  return (
    <>
      <PageHeader
        title={t('teams:settings.pageTitle')}
        description={t('teams:settings.pageDescription')}
        breadcrumbs={<PageBreadcrumbItems items={crumbs} />}
      />
      <PageBody>
        <section className="flex flex-col flex-1 gap-6 max-w-2xl">
          <ProjectSettingsContent accountId={account} />
        </section>
      </PageBody>
    </>
  );
}

export default withI18n(WorkspaceSettingsPage);
