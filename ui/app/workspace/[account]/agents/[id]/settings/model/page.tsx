import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { AgentForm } from '~/workspace/[account]/agent/_components/agent-form';
import { loadAgent } from '~/workspace/[account]/agent/_lib/server/load-agent';
import { loadAgentSelections } from '~/workspace/[account]/agent/_lib/server/load-agent-selections';

import { AgentSectionHeading } from '../../_components/agent-section-heading';

/**
 * Settings › Model (#1881): the model the agent answers with, its temperature
 * and its step limit. Every page of an agent loads the same saved state, so
 * the changes collected across pages (#1880) are saved as one.
 */
export default async function AgentModelSettingsPage(props: {
  params: Promise<{ account: string; id: string }>;
}) {
  const { account, id } = await props.params;
  const [i18n, configuration, selections] = await Promise.all([
    createI18nServerInstance(),
    loadAgent(account, id),
    loadAgentSelections(account, id),
  ]);

  return (
    <div className="space-y-4">
      <AgentSectionHeading
        title={i18n.t('agent:sections.items.model')}
        description={i18n.t('agent:sections.descriptions.model')}
      />
      <AgentForm
        section="model"
        configuration={configuration}
        initialSelections={selections}
      />
    </div>
  );
}
