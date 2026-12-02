// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { PageBody, PageHeader } from '~/components/app/page';
import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { CreateMockUserForm } from '../_components/create-mock-user-form';

async function NewMockUserPage({ params }: { params: Promise<{ account: string }> }) {
  const [{ account }, { t }] = await Promise.all([params, createI18nServerInstance()]);

  const listHref = createWorkspaceAccountPath(pathsConfig.app.workspaceMockUsers, account);
  const crumbs = [
    {
      label: t('common:areas.resources.testData'),
      href: createWorkspaceAccountPath(pathsConfig.app.workspaceHome, account),
    },
    { label: t('mock_users:pageTitle'), href: listHref },
    { label: t('mock_users:createMockUserTitle') },
  ];

  return (
    <>
      <PageHeader
        title={t('mock_users:createMockUserTitle')}
        description={t('mock_users:createMockUserDescription', {
          defaultValue: 'Create a new mock user for testing purposes',
        })}
        breadcrumbs={<PageBreadcrumbItems items={crumbs} />}
        backButton={<PageBackButton href={listHref} />}
      />
      <PageBody className="mx-auto w-full max-w-4xl pb-8">
        <CreateMockUserForm />
      </PageBody>
    </>
  );
}

export default NewMockUserPage;
