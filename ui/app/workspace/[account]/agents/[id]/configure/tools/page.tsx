import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { AgentForm } from '~/workspace/[account]/agent/_components/agent-form';
import { loadAgent } from '~/workspace/[account]/agent/_lib/server/load-agent';
import { loadAgentSelections } from '~/workspace/[account]/agent/_lib/server/load-agent-selections';
import { loadAgentMcpData } from '~/workspace/[account]/agent/_lib/server/load-mcp-data';

import { AgentSectionHeading } from '../../_components/agent-section-heading';

/**
 * Build › Tools (#1345): the MCP tools this agent can call, and whose
 * connection they use. Every page of an agent loads the same saved state, so
 * the changes collected across pages (#1880) are saved as one.
 */
export default async function AgentToolsPage(props: {
  params: Promise<{ account: string; id: string }>;
}) {
  const { account, id } = await props.params;
  const [i18n, configuration, selections] = await Promise.all([
    createI18nServerInstance(),
    loadAgent(account, id),
    loadAgentSelections(account, id),
  ]);
  const mcpData = await loadAgentMcpData(account, id);

  return (
    <div className="space-y-4">
      <AgentSectionHeading
        title={i18n.t('agent:sections.items.tools')}
        description={i18n.t('agent:sections.descriptions.tools')}
      />
      <AgentForm
        section="tools"
        configuration={configuration}
        initialSelections={selections}
        mcpServers={mcpData.servers}
        mcpTools={mcpData.tools}
      />
    </div>
  );
}
