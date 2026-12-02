'use client';

import { useTranslation } from 'react-i18next';

import { PageBody, PageHeader } from '~/components/app/page';
import { Trans } from '~/components/app/trans';

import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import pathsConfig from '~/config/paths.config';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { CreatePersonalityWizard } from '../_components/create-personality-wizard';

export default function NewPersonalityPage() {
  const { t } = useTranslation('personalities');
  const { t: tCommon } = useTranslation('common');
  const workspaceHomePath = useWorkspacePath(pathsConfig.app.workspaceHome);
  const workspacePersonalitiesPath = useWorkspacePath(
    pathsConfig.app.workspacePersonalities,
  );

  return (
    <>
      <PageHeader
        title={<Trans i18nKey="personalities:createPersonalityTitle" />}
        description={
          <Trans i18nKey="personalities:createPersonalityDescription" />
        }
        breadcrumbs={
          <PageBreadcrumbItems
            items={[
              {
                label: tCommon('routes.agents'),
                href: workspaceHomePath,
              },
              { label: t('pageTitle'), href: workspacePersonalitiesPath },
              { label: t('createPersonalityTitle') },
            ]}
          />
        }
        backButton={<PageBackButton href={workspacePersonalitiesPath} />}
      />
      <PageBody className="mx-auto w-full max-w-4xl pb-8">
        <CreatePersonalityWizard />
      </PageBody>
    </>
  );
}
