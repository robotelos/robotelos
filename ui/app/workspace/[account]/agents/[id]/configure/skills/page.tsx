import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { AgentForm } from '~/workspace/[account]/agent/_components/agent-form';
import { loadAgent } from '~/workspace/[account]/agent/_lib/server/load-agent';
import { loadAgentSelections } from '~/workspace/[account]/agent/_lib/server/load-agent-selections';
import { loadSkillsWithVersions } from '~/workspace/[account]/agents/_lib/server/load-selector-data';

import { AgentSectionHeading } from '../../_components/agent-section-heading';

/**
 * Build › Skills (#1345): the skills this agent uses, each attached or
 * detached from the list. Every page of an agent loads the same saved state,
 * so the changes collected across pages (#1880) are saved as one.
 */
export default async function AgentSkillsPage(props: {
  params: Promise<{ account: string; id: string }>;
}) {
  const { account, id } = await props.params;
  const [i18n, configuration, selections, skills] = await Promise.all([
    createI18nServerInstance(),
    loadAgent(account, id),
    loadAgentSelections(account, id),
    loadSkillsWithVersions(account),
  ]);

  return (
    <div className="space-y-4">
      <AgentSectionHeading
        title={i18n.t('agent:sections.items.skills')}
        description={i18n.t('agent:sections.descriptions.skills')}
      />
      <AgentForm
        section="skills"
        configuration={configuration}
        initialSelections={selections}
        skills={skills}
      />
    </div>
  );
}
