import Link from 'next/link';
import { IdCard } from 'lucide-react';
import { EntityFilters } from '~/components/entity-filters';
import { PlusCircle } from 'lucide-react';
import { EntityListPage } from '~/components/entity-list-page';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { listFirstPageHref } from '~/components/list-state';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { ListStateView, listNoMatchesText } from '~/components/list-state-view';
import { currentUserId } from '../../prompts/_lib/server/current-user';
import { Button } from '~/components/ui/button';
import { MockUsersTable } from './_components/mock-users-table';
import { mockUsersListState } from './_lib/mock-users-list-state';
import { loadMockUsers } from './_lib/server/load-mock-users';

interface SearchParams {
  page?: string;
  query?: string;
}

async function MockUsersPage(props: {
  searchParams: Promise<SearchParams>;
  params: Promise<{ account: string }>;
}) {
  const [i18n, { account }, searchParams] = await Promise.all([
    createI18nServerInstance(),
    props.params,
    props.searchParams,
  ]);
  const page = parseInt(searchParams?.page ?? '1', 10);
  // Trimmed once, so the search the loader applies is the one the empty
  // state asks about: spaces alone are no search (#1860).
  const query = (searchParams?.query ?? '').trim();

  const pageSize = 10;
  const [result, userId] = await Promise.all([
    loadMockUsers(account, { page, pageSize, query }),
    currentUserId(),
  ]);

  const listHref = createWorkspaceAccountPath(
    pathsConfig.app.workspaceMockUsers,
    account,
  );

  return (
    <EntityListPage
      title={i18n.t('mock_users:pageTitle')}
      description={i18n.t('mock_users:pageDescription')}
      breadcrumbs={[
        {
          label: i18n.t('common:routes.dashboard'),
          href: createWorkspaceAccountPath(
            pathsConfig.app.workspaceHome,
            account,
          ),
        },
        { label: i18n.t('mock_users:pageTitle') },
      ]}
      filters={
        <EntityFilters
          searchPlaceholder={i18n.t('mock_users:searchPlaceholder', {
            defaultValue: 'Search mock users...',
          })}
        />
      }
      toolbar={
        <Link
          href={createWorkspaceAccountPath(
            pathsConfig.app.workspaceMockUsersNew,
            account,
          )}
          data-test="mock-users-new-link"
        >
          <Button className="flex items-center gap-2">
            <PlusCircle className="size-4" />
            {i18n.t('mock_users:newMockUser')}
          </Button>
        </Link>
      }
    >
      <ListStateView
            state={mockUsersListState({
              rowCount: result.data.length,
              page: result.page,
              searchParams: { query },
            })}
            empty={{
              icon: IdCard,
              title: i18n.t('mock_users:listEmpty.title'),
              description: i18n.t('mock_users:listEmpty.description'),
            }}
            noMatches={{
              ...listNoMatchesText(i18n.t),
              clearHref: listHref,
              firstPageHref: listFirstPageHref(listHref, { query }),
            }}
          >
            <MockUsersTable data={result.data} page={result.page} pageSize={pageSize} pageCount={result.pageCount} currentUserId={userId} />
      </ListStateView>
    </EntityListPage>
  );
}

export default MockUsersPage;
