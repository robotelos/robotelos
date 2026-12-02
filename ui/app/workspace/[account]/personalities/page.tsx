// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { Drama } from 'lucide-react';

import { EntityFilters } from '~/components/entity-filters';
import { EntityListPage } from '~/components/entity-list-page';
import { listFirstPageHref } from '~/components/list-state';
import { listNoMatchesText, ListStateView } from '~/components/list-state-view';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { currentUserId } from '../prompts/_lib/server/current-user';
import { PersonalitiesPageToolbar } from './_components/personalities-page-toolbar';
import { PersonalitiesTable } from './_components/personalities-table';
import { personalitiesListState } from './_lib/personalities-list-state';
import { loadPersonalitiesList } from './_lib/server/load-personalities';

async function PersonalitiesPage(props: {
  params: Promise<{ account: string }>;
  searchParams: Promise<{ page?: string; query?: string }>;
}) {
  const [{ t }, { account }, search] = await Promise.all([
    createI18nServerInstance(),
    props.params,
    props.searchParams,
  ]);

  const page = parseInt(search?.page ?? '1', 10);
  const query = search?.query ?? '';

  const list = await loadPersonalitiesList(account, { page, query });
  const listState = personalitiesListState({
    rowCount: list.data.length,
    page,
    searchParams: { query },
  });
  const isEmpty = listState === 'empty';

  const listHref = createWorkspaceAccountPath(pathsConfig.app.workspacePersonalities, account);
  const homeHref = createWorkspaceAccountPath(pathsConfig.app.workspaceHome, account);

  return (
    <EntityListPage
      title={t('personalities:pageTitle')}
      description={t('personalities:pageDescription')}
      breadcrumbs={[{ label: t('common:routes.agents'), href: homeHref }, { label: t('personalities:pageTitle') }]}
      filters={isEmpty ? undefined : <EntityFilters searchPlaceholder={t('personalities:searchPlaceholder')} />}
      // An empty list offers the create button inside the empty state instead.
      toolbar={isEmpty ? undefined : <PersonalitiesPageToolbar />}
    >
      <ListStateView
        state={listState}
        empty={{
          icon: Drama,
          title: t('personalities:listEmpty.title'),
          description: t('personalities:listEmpty.description'),
          action: <PersonalitiesPageToolbar />,
        }}
        noMatches={{
          ...listNoMatchesText(t),
          clearHref: listHref,
          firstPageHref: listFirstPageHref(listHref, { query }),
        }}
      >
        <PersonalitiesTable
          data={list.data}
          page={list.page}
          pageSize={list.pageSize}
          pageCount={list.pageCount}
          currentUserId={await currentUserId()}
        />
      </ListStateView>
    </EntityListPage>
  );
}

export default PersonalitiesPage;
