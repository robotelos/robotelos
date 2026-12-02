import { PageBody, PageHeader } from '~/components/app/page';

import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { EditPersonaForm } from '../_components/edit-persona-form';
import { loadPersona } from '../_lib/server/load-persona';

interface PageProps {
  params: Promise<{ account: string; id: string }>;
}

export default async function EditPersonaPage({ params }: PageProps) {
  const { account, id } = await params;
  const i18n = await createI18nServerInstance();

  // Load persona using dedicated loader function
  const persona = await loadPersona(account, id);

  return (
    <>
      <PageHeader
        title={i18n.t('personas:editPersonaTitle')}
        description={i18n.t('personas:editPersonaDescription')}
        breadcrumbs={
          <PageBreadcrumbItems
            items={[
              // Where the navigation puts it: Resources › Test data (#1283).
              { label: i18n.t('common:areas.resources.testData') },
              {
                label: i18n.t('personas:pageTitle'),
                href: createWorkspaceAccountPath(pathsConfig.app.workspacePersonas, account),
              },
              { label: persona.name },
            ]}
          />
        }
        backButton={<PageBackButton href={createWorkspaceAccountPath(pathsConfig.app.workspacePersonas, account)} />}
      />
      <PageBody className="mx-auto w-full max-w-4xl pb-8">
        <EditPersonaForm persona={persona} />
      </PageBody>
    </>
  );
}
