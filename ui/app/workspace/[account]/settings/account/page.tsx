// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { PageBody, PageHeader } from '~/components/app/page';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { withI18n } from '~/lib/i18n/with-i18n';

import { PersonalAccountSettings } from './_components/personal-account-settings';

export async function generateMetadata() {
  const { t } = await createI18nServerInstance();
  return { title: t('account:settingsTab') };
}

// Personal profile settings, shown inside the workspace frame and opened from the profile menu.
async function PersonalAccountSettingsPage({ params }: { params: Promise<{ account: string }> }) {
  const [{ t }, { account }] = await Promise.all([createI18nServerInstance(), params]);

  const homeHref = createWorkspaceAccountPath(pathsConfig.app.workspaceHome, account);
  const crumbs = [
    { label: t('common:routes.dashboard'), href: homeHref },
    { label: t('common:routes.profile') },
  ];

  return (
    <>
      <PageHeader
        title={t('common:routes.profile')}
        description={t('account:accountTabDescription')}
        breadcrumbs={<PageBreadcrumbItems items={crumbs} />}
      />
      <PageBody>
        <section className="flex flex-col flex-1 gap-6 max-w-2xl">
          <PersonalAccountSettings />
        </section>
      </PageBody>
    </>
  );
}

export default withI18n(PersonalAccountSettingsPage);
