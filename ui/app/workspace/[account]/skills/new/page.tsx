import { PageBody, PageHeader } from '~/components/app/page';

import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { loadWorkspaceChannels } from '../../channels/_lib/server/load-workspace-channels';
import { loadMcpToolOptions } from '../_lib/server/load-mcp-tool-options';
import { SkillWizard } from '../_components/skill-wizard';

export default async function NewSkillPage({
  params,
}: {
  params: Promise<{ account: string }>;
}) {
  const { account } = await params;
  const [workspaceChannels, toolChoices] = await Promise.all([
    loadWorkspaceChannels(account),
    loadMcpToolOptions(account),
  ]);
  const i18n = await createI18nServerInstance();
  const skillsPath = createWorkspaceAccountPath(
    pathsConfig.app.workspaceSkills,
    account,
  );
  return (
    <>
      <PageHeader
        title={i18n.t('skills:newSkillTitle')}
        description={i18n.t('skills:createDescription', {
          defaultValue: 'Define a new skill for your agents',
        })}
        backButton={<PageBackButton href={skillsPath} />}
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
                label: i18n.t('skills:pageTitle'),
                href: skillsPath,
              },
              { label: i18n.t('common:new') },
            ]}
          />
        }
      />
      <PageBody className="w-full pb-32">
        <SkillWizard
          workspaceChannels={workspaceChannels}
          toolChoices={toolChoices}
        />
      </PageBody>
    </>
  );
}
