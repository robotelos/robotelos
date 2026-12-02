import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { AgentForm } from '~/workspace/[account]/agent/_components/agent-form';
import { loadAgent } from '~/workspace/[account]/agent/_lib/server/load-agent';
import { loadAgentSelections } from '~/workspace/[account]/agent/_lib/server/load-agent-selections';
import {
  loadPersonalitiesWithVersions,
  loadPromptsWithVersions,
} from '~/workspace/[account]/agents/_lib/server/load-selector-data';

import { AgentSectionHeading } from '../_components/agent-section-heading';

/**
 * Build › Instructions (#1282, #1345): what the agent is told and how it
 * sounds — its prompt and its personality. The skills, tools and linked agents
 * it uses are pages of their own, and its name, model and runtime settings
 * are under Settings (#1881).
 */
export default async function AgentConfigurationPage(props: {
  params: Promise<{ account: string; id: string }>;
}) {
  const { account, id } = await props.params;
  const [i18n, configuration, selections, prompts, personalities] =
    await Promise.all([
      createI18nServerInstance(),
      loadAgent(account, id),
      loadAgentSelections(account, id),
      loadPromptsWithVersions(account),
      loadPersonalitiesWithVersions(account),
    ]);

  return (
    <div className="space-y-4">
      <AgentSectionHeading
        title={i18n.t('agent:sections.items.configuration')}
        description={i18n.t('agent:sections.descriptions.configuration')}
      />
      <AgentForm
        configuration={configuration}
        initialSelections={selections}
        prompts={prompts}
        personalities={personalities}
      />
    </div>
  );
}
