import Link from 'next/link';
import { PlusCircle, UserRound } from 'lucide-react';
import { EntityFilters } from '~/components/entity-filters';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { TableFilterText } from '~/components/app/table-filters';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { EntityListPage } from '~/components/entity-list-page';
import { listFirstPageHref } from '~/components/list-state';
import { ListStateView, listNoMatchesText } from '~/components/list-state-view';
import { currentUserId } from '../../prompts/_lib/server/current-user';
import { Button } from '~/components/ui/button';
import { PersonasTable } from './_components/personas-table';
import { PERSONAS_FILTER_PARAM, PERSONAS_ORDER_OPTIONS, PERSONAS_ORDER_PARAM, parseOrderBy, parseScope, personasListState } from './_lib/personas-list-state';
import { loadPersonas } from './_lib/server/load-personas';

interface SearchParams {
  page?: string;
  query?: string;
  tone?: string;
  knowledge_level?: string;
  emotional_state?: string;
  behavior_modifiers?: string;
  scope?: string;
  order_by?: string;
}

async function PersonasPage(props: {
  searchParams: Promise<SearchParams>;
  params: Promise<{ account: string }>;
}) {
  const [i18n, { account }, searchParams] = await Promise.all([
    createI18nServerInstance(),
    props.params,
    props.searchParams,
  ]);
  const page = parseInt(searchParams?.page ?? '1', 10);

  const query = searchParams?.query ?? '';
  const tone = searchParams?.tone ?? '';
  const knowledgeLevel = searchParams?.knowledge_level ?? '';
  const emotionalState = searchParams?.emotional_state ?? '';
  const behaviorModifiers = searchParams?.behavior_modifiers ?? '';
  const scope = parseScope(searchParams?.scope);
  const orderBy = parseOrderBy(searchParams?.order_by);
  const pageSize = 10;
  const [result, userId] = await Promise.all([loadPersonas(account, {
    page,
    pageSize,
    query,
    tone,
    knowledgeLevel,
    emotionalState,
    behaviorModifier: behaviorModifiers,
    scope,
    orderBy,
  }), currentUserId()]);
  const currentPage = result.page;

  const listParams = {
    [PERSONAS_FILTER_PARAM.query]: query,
    [PERSONAS_FILTER_PARAM.tone]: tone,
    [PERSONAS_FILTER_PARAM.knowledgeLevel]: knowledgeLevel,
    [PERSONAS_FILTER_PARAM.emotionalState]: emotionalState,
    [PERSONAS_FILTER_PARAM.behaviorModifiers]: behaviorModifiers,
    [PERSONAS_FILTER_PARAM.scope]: scope,
  };
  const listHref = createWorkspaceAccountPath(
    pathsConfig.app.workspacePersonas,
    account,
  );

  const filters = (
    <EntityFilters
      searchPlaceholder={i18n.t('personas:searchPlaceholder', {
        defaultValue: 'Search personas...',
      })}
      className="flex-wrap sm:flex-wrap"
      filters={[
        {
          paramName: PERSONAS_FILTER_PARAM.tone,
          options: [
            {
              value: 'Aggressive',
              label: i18n.t('personas:aggressive', {
                defaultValue: 'Aggressive',
              }),
            },
            {
              value: 'Professional',
              label: i18n.t('personas:professional', {
                defaultValue: 'Professional',
              }),
            },
            {
              value: 'Polite',
              label: i18n.t('personas:polite', { defaultValue: 'Polite' }),
            },
            {
              value: 'Direct',
              label: i18n.t('personas:direct', { defaultValue: 'Direct' }),
            },
          ],
          placeholder: i18n.t('personas:allTones', {
            defaultValue: 'All Tones',
          }),
        },
        {
          paramName: PERSONAS_FILTER_PARAM.knowledgeLevel,
          options: [
            {
              value: 'Beginner',
              label: i18n.t('personas:beginner', { defaultValue: 'Beginner' }),
            },
            {
              value: 'Intermediate',
              label: i18n.t('personas:intermediate', {
                defaultValue: 'Intermediate',
              }),
            },
            {
              value: 'Expert',
              label: i18n.t('personas:expert', { defaultValue: 'Expert' }),
            },
          ],
          placeholder: i18n.t('personas:allKnowledgeLevels', {
            defaultValue: 'All Knowledge',
          }),
        },
        {
          paramName: PERSONAS_FILTER_PARAM.emotionalState,
          options: [
            {
              value: 'Frustrated',
              label: i18n.t('personas:frustrated', {
                defaultValue: 'Frustrated',
              }),
            },
            {
              value: 'Neutral',
              label: i18n.t('personas:neutral', { defaultValue: 'Neutral' }),
            },
            {
              value: 'Confused',
              label: i18n.t('personas:confused', { defaultValue: 'Confused' }),
            },
            {
              value: 'Impatient',
              label: i18n.t('personas:impatient', {
                defaultValue: 'Impatient',
              }),
            },
          ],
          placeholder: i18n.t('personas:allEmotionalStates', {
            defaultValue: 'All States',
          }),
        },
        {
          paramName: PERSONAS_FILTER_PARAM.scope,
          options: [
            { value: 'team', label: i18n.t('personas:scopeTeam') },
            { value: 'personal', label: i18n.t('personas:scopePersonal') },
          ],
          placeholder: i18n.t('personas:scopeAll'),
        },
        {
          paramName: PERSONAS_ORDER_PARAM,
          options: PERSONAS_ORDER_OPTIONS.map(({ value, labelKey }) => ({ value, label: i18n.t(`personas:${labelKey}`) })),
          placeholder: i18n.t('personas:sortDefault'),
        },
      ]}
    >
      <TableFilterText
        paramName={PERSONAS_FILTER_PARAM.behaviorModifiers}
        placeholder={i18n.t('personas:behaviorModifierFilter')}
        className="w-[320px]"
      />
    </EntityFilters>
  );

  return (
    <EntityListPage
      title={i18n.t('personas:pageTitle')}
      description={i18n.t('personas:pageDescription')}
      breadcrumbs={[
        {
          label: i18n.t('common:routes.dashboard'),
          href: createWorkspaceAccountPath(
            pathsConfig.app.workspaceHome,
            account,
          ),
        },
        { label: i18n.t('personas:pageTitle') },
      ]}
      filters={filters}
      toolbar={
        <Link
          href={createWorkspaceAccountPath(
            pathsConfig.app.workspacePersonasNew,
            account,
          )}
          data-test="personas-new-link"
        >
          <Button className="flex items-center gap-2">
            <PlusCircle className="size-4" />
            {i18n.t('personas:newPersonaButton', {
              defaultValue: 'New Persona',
            })}
          </Button>
        </Link>
      }
    >
      <ListStateView
            state={personasListState({
              rowCount: result.data.length,
              page: currentPage,
              searchParams: listParams,
            })}
            empty={{
              icon: UserRound,
              title: i18n.t('personas:listEmpty.title'),
              description: i18n.t('personas:listEmpty.description'),
            }}
            noMatches={{
              ...listNoMatchesText(i18n.t),
              clearHref: listHref,
              firstPageHref: listFirstPageHref(listHref, { ...listParams, [PERSONAS_ORDER_PARAM]: orderBy }),
            }}
          >
            <PersonasTable data={result.data} page={currentPage} pageSize={pageSize} pageCount={result.pageCount} currentUserId={userId} />
      </ListStateView>
    </EntityListPage>
  );
}

export default PersonasPage;
