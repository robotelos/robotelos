import { PageBody, PageHeader } from '~/components/app/page';

import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { loadWorkspaceChannels } from '../../channels/_lib/server/load-workspace-channels';
import { SkillEditTabs } from '../_components/skill-edit-tabs';
import { loadSkill } from '../_lib/server/load-skill';
import { loadMcpToolOptions } from '../_lib/server/load-mcp-tool-options';
import { loadSkillVersions } from '../_lib/server/load-skill-versions';

interface PageProps {
  params: Promise<{ account: string; id: string }>;
}

export default async function EditSkillPage({ params }: PageProps) {
  const { account, id } = await params;
  const i18n = await createI18nServerInstance();
  const skillsPath = createWorkspaceAccountPath(
    pathsConfig.app.workspaceSkills,
    account,
  );

  // Load skill and all its versions
  const [skillData, versions, workspaceChannels] = await Promise.all([
    loadSkill(account, id),
    loadSkillVersions(account, id),
    loadWorkspaceChannels(account),
  ]);
  // A tool the skill or one of its versions allows stays on offer, even if its server was archived since.
  const toolChoices = await loadMcpToolOptions(account, [
    ...new Set([
      ...skillData.tool_ids,
      ...versions.flatMap((version) => version.tool_ids),
    ]),
  ]);

  return (
    <>
      <PageHeader
        title={skillData.name}
        description={i18n.t('skills:editDescription')}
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
              { label: skillData.name },
            ]}
          />
        }
      />
      <PageBody className="w-full pb-32">
        <SkillEditTabs
          accountSlug={account}
          skill={skillData}
          versions={versions}
          workspaceChannels={workspaceChannels}
          toolChoices={toolChoices}
        />
      </PageBody>
    </>
  );
}
