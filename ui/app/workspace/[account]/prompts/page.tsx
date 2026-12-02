// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { FileText } from 'lucide-react';

import { EntityFilters } from '~/components/entity-filters';
import { EntityListPage } from '~/components/entity-list-page';
import { hasActiveListFilters, listFirstPageHref, resolveListState } from '~/components/list-state';
import { listNoMatchesText, ListStateView } from '~/components/list-state-view';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { PromptsPageToolbar } from './_components/prompts-page-toolbar';
import { PromptsTable } from './_components/prompts-table';
import { currentUserId } from './_lib/server/current-user';
import { loadPrompts } from './_lib/server/load-prompts';

const PAGE_SIZE = 10;

async function PromptsPage(props: {
  params: Promise<{ account: string }>;
  searchParams: Promise<{ page?: string; query?: string }>;
}) {
  const [{ t }, { account }, search] = await Promise.all([
    createI18nServerInstance(),
    props.params,
    props.searchParams,
  ]);

  const query = search?.query ?? '';
  const { data, page, pageCount } = await loadPrompts(account, {
    page: parseInt(search?.page ?? '1', 10),
    pageSize: PAGE_SIZE,
    query,
  });

  const listState = resolveListState({
    rowCount: data.length,
    page,
    hasActiveFilters: hasActiveListFilters({ query }, ['query']),
  });
  const isEmpty = listState === 'empty';

  const listHref = createWorkspaceAccountPath(pathsConfig.app.workspacePrompts, account);
  const homeHref = createWorkspaceAccountPath(pathsConfig.app.workspaceHome, account);

  return (
    <EntityListPage
      title={t('prompts:pageTitle')}
      description={t('prompts:pageDescription')}
      breadcrumbs={[{ label: t('common:agents'), href: homeHref }, { label: t('prompts:pageTitle') }]}
      filters={isEmpty ? undefined : <EntityFilters searchPlaceholder={t('prompts:searchPlaceholder')} />}
      // An empty list offers the create button inside the empty state instead.
      toolbar={isEmpty ? undefined : <PromptsPageToolbar />}
    >
      <ListStateView
        state={listState}
        empty={{
          icon: FileText,
          title: t('prompts:listEmpty.title'),
          description: t('prompts:listEmpty.description'),
          action: <PromptsPageToolbar />,
        }}
        noMatches={{
          ...listNoMatchesText(t),
          clearHref: listHref,
          firstPageHref: listFirstPageHref(listHref, { query }),
        }}
      >
        <PromptsTable
          data={data}
          page={page}
          pageSize={PAGE_SIZE}
          pageCount={pageCount}
          currentUserId={await currentUserId()}
        />
      </ListStateView>
    </EntityListPage>
  );
}

export default PromptsPage;
