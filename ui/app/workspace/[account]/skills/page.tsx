// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { Sparkles } from 'lucide-react';

import { EntityFilters } from '~/components/entity-filters';
import { EntityListPage } from '~/components/entity-list-page';
import { hasActiveListFilters, listFirstPageHref, resolveListState } from '~/components/list-state';
import { listNoMatchesText, ListStateView } from '~/components/list-state-view';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { SkillsPageToolbar } from './_components/skills-page-toolbar';
import { SkillsTable } from './_components/skills-table';
import { loadSkills } from './_lib/server/load-skills';
import { SKILLS_FILTER_PARAM_KEYS } from './_lib/skills-filter-params';

const PAGE_SIZE = 10;

async function SkillsPage(props: {
  params: Promise<{ account: string }>;
  searchParams: Promise<{ page?: string; query?: string }>;
}) {
  const [{ t }, { account }, search] = await Promise.all([
    createI18nServerInstance(),
    props.params,
    props.searchParams,
  ]);

  const query = search?.query ?? '';
  const { data, page, pageCount } = await loadSkills(account, {
    page: parseInt(search?.page ?? '1', 10),
    pageSize: PAGE_SIZE,
    query,
  });

  const listState = resolveListState({
    rowCount: data.length,
    page,
    hasActiveFilters: hasActiveListFilters({ query }, SKILLS_FILTER_PARAM_KEYS),
  });
  const isEmpty = listState === 'empty';

  const listHref = createWorkspaceAccountPath(pathsConfig.app.workspaceSkills, account);
  const homeHref = createWorkspaceAccountPath(pathsConfig.app.workspaceHome, account);

  return (
    <EntityListPage
      title={t('skills:pageTitle')}
      description={t('skills:pageDescription')}
      breadcrumbs={[{ label: t('common:agents'), href: homeHref }, { label: t('skills:pageTitle') }]}
      filters={isEmpty ? undefined : <EntityFilters searchPlaceholder={t('skills:searchSkills')} filters={[]} />}
      // An empty list offers the create button inside the empty state instead.
      toolbar={isEmpty ? undefined : <SkillsPageToolbar />}
    >
      <ListStateView
        state={listState}
        empty={{
          icon: Sparkles,
          title: t('skills:listEmpty.title'),
          description: t('skills:listEmpty.description'),
          action: <SkillsPageToolbar />,
        }}
        noMatches={{
          ...listNoMatchesText(t),
          clearHref: listHref,
          firstPageHref: listFirstPageHref(listHref, { query }),
        }}
      >
        <SkillsTable data={data} page={page} pageSize={PAGE_SIZE} pageCount={pageCount} />
      </ListStateView>
    </EntityListPage>
  );
}

export default SkillsPage;
