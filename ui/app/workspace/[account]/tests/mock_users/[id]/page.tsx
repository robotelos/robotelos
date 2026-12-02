import { PageBody, PageHeader } from '~/components/app/page';

import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { EditMockUserForm } from '../_components/edit-mock-user-form';
import { loadMockUserById } from '../_lib/server/load-mock-users';

interface PageProps {
  params: Promise<{ account: string; id: string }>;
}

async function EditMockUserPage({ params }: PageProps) {
  const { account, id } = await params;
  const i18n = await createI18nServerInstance();

  const mockUser = await loadMockUserById(account, id);

  return (
    <>
      <PageHeader
        title={i18n.t('mock_users:editMockUserTitle')}
        description={
          i18n.t('mock_users:editMockUserDescription', { defaultValue: 'Update mock user details and test configuration' })
        }
        breadcrumbs={
          <PageBreadcrumbItems
            items={[
              // Where the navigation puts it: Resources › Test data (#1283).
              { label: i18n.t('common:areas.resources.testData') },
              {
                label: i18n.t('mock_users:pageTitle'),
                href: createWorkspaceAccountPath(pathsConfig.app.workspaceMockUsers, account),
              },
              { label: mockUser.name },
            ]}
          />
        }
        backButton={
          <PageBackButton href={createWorkspaceAccountPath(pathsConfig.app.workspaceMockUsers, account)} />
        }
      />
      <PageBody className="mx-auto w-full max-w-4xl pb-8">
        <EditMockUserForm mockUser={mockUser} />
      </PageBody>
    </>
  );
}

export default EditMockUserPage;
