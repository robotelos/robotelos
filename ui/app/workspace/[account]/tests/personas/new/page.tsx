// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { PageBody, PageHeader } from '~/components/app/page';
import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { CreatePersonaForm } from '../_components/create-persona-form';

export default async function NewPersonaPage({ params }: { params: Promise<{ account: string }> }) {
  const [{ account }, { t }] = await Promise.all([params, createI18nServerInstance()]);

  const listHref = createWorkspaceAccountPath(pathsConfig.app.workspacePersonas, account);
  const crumbs = [
    {
      label: t('common:areas.resources.testData'),
      href: createWorkspaceAccountPath(pathsConfig.app.workspaceHome, account),
    },
    { label: t('personas:pageTitle'), href: listHref },
    { label: t('personas:createPersonaTitle') },
  ];

  return (
    <>
      <PageHeader
        title={t('personas:createPersonaTitle')}
        description={t('personas:createPersonaDescription')}
        breadcrumbs={<PageBreadcrumbItems items={crumbs} />}
        backButton={<PageBackButton href={listHref} />}
      />
      <PageBody className="mx-auto w-full max-w-4xl pb-8">
        <CreatePersonaForm />
      </PageBody>
    </>
  );
}
