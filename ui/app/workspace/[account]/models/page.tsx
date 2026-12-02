// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { PageBody, PageHeader } from '~/components/app/page';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { ModelList } from './_components/model-list';
import { loadModels, type ModelsSearchParams } from './_lib/server/load-models';

async function ModelsPage(props: {
  params: Promise<{ account: string }>;
  searchParams: Promise<ModelsSearchParams>;
}) {
  const [{ t }, { account }, query] = await Promise.all([
    createI18nServerInstance(),
    props.params,
    props.searchParams,
  ]);
  const list = await loadModels(account, query);

  const heading = t('models:pageTitle', { defaultValue: 'AI Models' });
  const crumbs = [
    {
      label: t('common:routes.home'),
      href: createWorkspaceAccountPath(pathsConfig.app.workspaceHome, account),
    },
    { label: heading },
  ];

  return (
    <>
      <PageHeader
        title={heading}
        description={t('models:pageDescription', { defaultValue: 'Manage your LLM providers and models.' })}
        breadcrumbs={<PageBreadcrumbItems items={crumbs} />}
      />
      <PageBody className="space-y-4">
        <ModelList
          data={list.data}
          page={list.page}
          pageSize={list.pageSize}
          pageCount={list.pageCount}
          total={list.total}
        />
      </PageBody>
    </>
  );
}

export default ModelsPage;
