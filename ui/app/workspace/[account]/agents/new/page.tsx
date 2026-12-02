// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { PageBody, PageHeader } from '~/components/app/page';
import { PageBackButton } from '~/components/page-back-button';
import { PageBreadcrumbItems } from '~/components/page-breadcrumb-items';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { AgentWizard } from '../_components/agent-wizard';
import { loadPromptsWithVersions, loadSkillsWithVersions } from '../_lib/server/load-selector-data';

export default async function NewAgentPage({ params }: { params: Promise<{ account: string }> }) {
  const [{ account }, { t }] = await Promise.all([params, createI18nServerInstance()]);
  const [prompts, skills] = await Promise.all([loadPromptsWithVersions(account), loadSkillsWithVersions(account)]);

  const listHref = createWorkspaceAccountPath(pathsConfig.app.workspaceAgents, account);
  const crumbs = [
    { label: t('common:agents'), href: createWorkspaceAccountPath(pathsConfig.app.workspaceHome, account) },
    { label: t('common:routes.agents'), href: listHref },
    { label: t('common:new') },
  ];

  return (
    <>
      <PageHeader
        description={t('agent:createAgentDescription', {
          defaultValue: 'Create a new AI agent with prompt, model, and skills',
        })}
        backButton={<PageBackButton href={listHref} />}
        breadcrumbs={<PageBreadcrumbItems items={crumbs} />}
      />
      <PageBody className="w-full pb-32">
        <AgentWizard prompts={prompts} skills={skills} />
      </PageBody>
    </>
  );
}
