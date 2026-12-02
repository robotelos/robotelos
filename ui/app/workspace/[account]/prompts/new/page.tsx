// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { PageBody, PageHeader } from '~/components/app/page';
import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { PromptWizard } from '../_components/prompt-wizard';

export default async function NewPromptPage({ params }: { params: Promise<{ account: string }> }) {
  const [{ account }, { t }] = await Promise.all([params, createI18nServerInstance()]);

  const listHref = createWorkspaceAccountPath(pathsConfig.app.workspacePrompts, account);
  const crumbs = [
    { label: t('common:agents'), href: createWorkspaceAccountPath(pathsConfig.app.workspaceHome, account) },
    { label: t('common:routes.prompts'), href: listHref },
    { label: t('common:new') },
  ];

  return (
    <>
      <PageHeader
        title={t('prompts:createPrompt')}
        description={t('prompts:createPromptDescription')}
        backButton={<PageBackButton href={listHref} />}
        breadcrumbs={<PageBreadcrumbItems items={crumbs} />}
      />
      <PageBody className="w-full pb-4">
        <PromptWizard />
      </PageBody>
    </>
  );
}
