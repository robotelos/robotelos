import { PageBody, PageHeader } from '~/components/app/page';

import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { PromptEditTabs } from '../_components/prompt-edit-tabs';
import { loadPrompt } from '../_lib/server/load-prompt';
import { loadPromptVersions } from '../_lib/server/load-prompt-versions';

interface PageProps {
  params: Promise<{ account: string; id: string }>;
  searchParams: Promise<{ versionId?: string }>;
}

export default async function EditPromptPage({
  params,
  searchParams,
}: PageProps) {
  const { account, id } = await params;
  const { versionId } = await searchParams;
  const i18n = await createI18nServerInstance();

  // The prompt first: a prompt that is not there is a missing page, and the versions call would fail with
  // the same 404 as an error of its own if it ran beside it.
  const promptData = await loadPrompt(account, id);
  const versions = await loadPromptVersions(account, id);

  return (
    <>
      <PageHeader
        title={promptData.name}
        description={i18n.t('prompts:editDescription')}
        backButton={
          <PageBackButton
            href={createWorkspaceAccountPath(
              pathsConfig.app.workspacePrompts,
              account,
            )}
          />
        }
        breadcrumbs={
          <PageBreadcrumbItems
            items={[
              {
                label: i18n.t('common:agents'),
                href: createWorkspaceAccountPath(
                  pathsConfig.app.workspaceHome,
                  account,
                ),
              },
              {
                label: i18n.t('common:routes.prompts'),
                href: createWorkspaceAccountPath(
                  pathsConfig.app.workspacePrompts,
                  account,
                ),
              },
              { label: promptData.name },
            ]}
          />
        }
      />
      <PageBody className="w-full pb-32">
        <PromptEditTabs
          accountSlug={account}
          prompt={promptData}
          versions={versions}
          initialVersionId={versionId}
        />
      </PageBody>
    </>
  );
}
