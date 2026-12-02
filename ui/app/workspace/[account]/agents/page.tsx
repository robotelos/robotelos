// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { Bot } from 'lucide-react';

import { EntityListPage } from '~/components/entity-list-page';
import { hasActiveListFilters, listFirstPageHref, resolveListState } from '~/components/list-state';
import { listNoMatchesText, ListStateView } from '~/components/list-state-view';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { currentUserId } from '../prompts/_lib/server/current-user';
import { AgentsFilters } from './_components/agents-filters';
import { AgentsPageToolbar } from './_components/agents-page-toolbar';
import { AgentsTable } from './_components/agents-table';
import { AGENTS_FILTER_PARAM_KEYS } from './_lib/agents-filter-params';
import { loadAgents } from './_lib/server/load-agents';

type AgentsQuery = { page?: string; query?: string; scope?: string; category?: string };

const PAGE_SIZE = 10;

async function AgentsPage(props: {
  params: Promise<{ account: string }>;
  searchParams: Promise<AgentsQuery>;
}) {
  const [{ t }, { account }, search] = await Promise.all([
    createI18nServerInstance(),
    props.params,
    props.searchParams,
  ]);

  const page = parseInt(search?.page ?? '1', 10);
  const query = search?.query ?? '';
  const scope = search?.scope;
  const category = search?.category ?? '';

  const { data, pageCount } = await loadAgents(account, { page, pageSize: PAGE_SIZE, query, scope, category });

  // The API ignores a scope it does not know, so it must not count as an active filter.
  const knownScope = scope === 'team' || scope === 'personal' ? scope : undefined;
  const listState = resolveListState({
    rowCount: data.length,
    page,
    hasActiveFilters: hasActiveListFilters({ query, scope: knownScope, category }, AGENTS_FILTER_PARAM_KEYS),
  });
  const isEmpty = listState === 'empty';

  const listHref = createWorkspaceAccountPath(pathsConfig.app.workspaceAgents, account);
  const homeHref = createWorkspaceAccountPath(pathsConfig.app.workspaceHome, account);

  return (
    <EntityListPage
      title={t('common:routes.agents')}
      description="Manage all agents, versions, and dependencies."
      breadcrumbs={[{ label: t('common:agents'), href: homeHref }, { label: t('common:routes.agents') }]}
      filters={isEmpty ? undefined : <AgentsFilters />}
      // An empty list offers the create button inside the empty state instead.
      toolbar={isEmpty ? undefined : <AgentsPageToolbar />}
    >
      <ListStateView
        state={listState}
        empty={{
          icon: Bot,
          title: t('agent:listEmpty.title'),
          description: t('agent:listEmpty.description'),
          action: <AgentsPageToolbar />,
        }}
        noMatches={{
          ...listNoMatchesText(t),
          clearHref: listHref,
          firstPageHref: listFirstPageHref(listHref, { query, scope, category }),
        }}
      >
        <AgentsTable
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

export default AgentsPage;
