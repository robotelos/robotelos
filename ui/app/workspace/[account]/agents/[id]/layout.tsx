import type { ReactNode } from 'react';

import { notFound } from 'next/navigation';

import { getLogger } from '~/lib/logger';
import { PageBody, PageHeader } from '~/components/app/page';

import { PageBackButton } from '~/components/page-back-button';
import { SectionFrame } from '~/components/section-frame';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { currentUserId } from '../../prompts/_lib/server/current-user';
import { loadAgent } from '../../agent/_lib/server/load-agent';
import { loadAgentReleases } from '../../agent/_lib/server/load-agent-releases';
import { loadAgentNames } from '../_lib/server/load-agents';
import { AgentEditSessionProvider } from './_components/agent-edit-session';
import { AgentHeaderPath } from './_components/agent-header-path';
import { AgentUnsavedChangesBar } from './_components/agent-unsaved-changes-bar';
import { AgentReleaseNotice } from './_components/agent-release-notice';
import { AGENT_RELEASE_PARAM, switcherAgents } from './_lib/agent-header';
import { buildAgentSections } from './_lib/agent-sections';

/** Enough to switch between; the full list is one click away. */
const SWITCHER_AGENT_LIMIT = 50;

const AGENT_ID =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/**
 * Everything that belongs to one agent, on its own page (#1282): a menu
 * grouped as Build, Evaluate, Release and Settings, and beside it the agent's
 * name above each of its pages (#1867). Moving between them keeps the agent on screen; no
 * loading boundary sits below this layout, so the menu stays while the next
 * page loads.
 *
 * Its path (#1286), shown in the workspace's top bar, switches workspace,
 * agent and release in place.
 */
export default async function AgentLayout(props: {
  children: ReactNode;
  params: Promise<{ account: string; id: string }>;
}) {
  const { account, id } = await props.params;

  // Not an agent's address at all; the version list would fail on it before
  // the agent's own lookup could say "not found".
  if (!AGENT_ID.test(id)) {
    notFound();
  }

  const logger = getLogger();
  const [i18n, userId, agent, releases, agents] = await Promise.all([
    createI18nServerInstance(),
    currentUserId(),
    loadAgent(account, id),
    loadAgentReleases(account, id),
    // The switcher is a convenience: without it the agent's page still works.
    loadAgentNames(account, SWITCHER_AGENT_LIMIT).catch((error: unknown) => {
      logger.error({ error }, 'Failed to load agents for the switcher');
      return [];
    }),
  ]);

  const agentsPath = createWorkspaceAccountPath(
    pathsConfig.app.workspaceAgents,
    account,
  );
  const sections = buildAgentSections({
    account,
    agentId: id,
    t: (key) => i18n.t(key),
  });

  // Placeholders the browser fills in travel as they are: `{{version}}` in,
  // `{{version}}` out.
  const t = (key: string, ...placeholders: string[]) =>
    i18n.t(
      `agent:header.${key}`,
      Object.fromEntries(placeholders.map((name) => [name, `{{${name}}}`])),
    );
  const agentOptions = switcherAgents(agents, agent);
  const releaseOptions = releases.map((release) => ({
    id: release.id,
    version: release.version,
    status: release.status,
  }));

  return (
    <>
        {/* The agent's menu starts below the path, and its name sits beside
            it, at the top of the page (#1867). */}
        <PageBody>
          {/* An agent's unsaved changes outlive the page they were made on
              and are saved together, by the bar (#1880). */}
          <AgentEditSessionProvider
            // One session per workspace, agent and person: another agent
            // never inherits these changes.
            key={`${account}:${id}:${userId}`}
            account={account}
            agentId={id}
            userId={userId}
            agentBasePath={`${agentsPath}/${id}`}
          >
            <SectionFrame
              title={i18n.t('agent:sections.menuLabel', { name: agent.name })}
              sections={sections}
              search={{
                label: i18n.t('common:sectionMenu.search'),
                noMatches: i18n.t('common:sectionMenu.noMatches'),
              }}
              keepSearchParams={[AGENT_RELEASE_PARAM]}
            >
              <AgentUnsavedChangesBar
                pageLabels={Object.fromEntries(
                  sections.flatMap((section) =>
                    section.items.map((item) => [item.id, item.label]),
                  ),
                )}
              />
              <PageHeader
                title={agent.name}
                description={agent.description || undefined}
                backButton={<PageBackButton href={agentsPath} />}
                breadcrumbs={
                  <AgentHeaderPath
                    account={account}
                    agentId={id}
                    agentName={agent.name}
                    agentsHref={agentsPath}
                    agents={agentOptions}
                    releases={releaseOptions}
                    labels={{
                      path: t('path'),
                      agents: i18n.t('common:routes.agents'),
                      switchAgent: t('switchAgent'),
                      allAgents: t('allAgents'),
                      switchRelease: t('switchRelease'),
                      latest: t('latest'),
                      noRelease: t('noRelease'),
                      releaseName: t('releaseName', 'version'),
                    }}
                  />
                }
              />
              <div className="space-y-4">
                <AgentReleaseNotice
                  account={account}
                  agentId={id}
                  releases={releaseOptions}
                  labels={{
                    text: t('releaseNotice.text', 'selected', 'latest'),
                    backToLatest: t('releaseNotice.backToLatest'),
                  }}
                />
                {props.children}
              </div>
            </SectionFrame>
          </AgentEditSessionProvider>
        </PageBody>
    </>
  );
}
