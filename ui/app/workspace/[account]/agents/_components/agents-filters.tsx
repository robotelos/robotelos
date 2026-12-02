'use client';

import { WorkspaceScope } from '@robotelos/domain';
import { useTranslation } from 'react-i18next';

import { TableFilterSelect, TableFilterText, TableFiltersBar, TableFiltersClear } from '~/components/app/table-filters';

import { AGENTS_FILTER_PARAM } from '../_lib/agents-filter-params';

export function AgentsFilters() {
  const { t } = useTranslation('agent');

  return (
    <TableFiltersBar className="flex flex-col gap-4 sm:flex-row">
      <TableFilterText
        paramName={AGENTS_FILTER_PARAM.query}
        placeholder={t('searchPlaceholder', {
          defaultValue: 'Search agents...',
        })}
        className="max-w-md flex-1"
      />

      <TableFilterSelect
        paramName={AGENTS_FILTER_PARAM.scope}
        options={[
          {
            value: WorkspaceScope.Team,
            label: t('agentScopeTeam', { defaultValue: 'Team' }),
          },
          {
            value: WorkspaceScope.Personal,
            label: t('agentScopePersonal', { defaultValue: 'Personal' }),
          },
        ]}
        placeholder={t('agentScope', { defaultValue: 'Scope' })}
        className="w-[200px]"
      />

      <TableFilterText
        paramName={AGENTS_FILTER_PARAM.category}
        placeholder={t('agentCategoryPlaceholder', {
          defaultValue: 'e.g. testing, support',
        })}
        className="w-full sm:w-[220px]"
      />
      <TableFiltersClear paramNames={[AGENTS_FILTER_PARAM.query, AGENTS_FILTER_PARAM.scope, AGENTS_FILTER_PARAM.category]} />
    </TableFiltersBar>
  );
}
