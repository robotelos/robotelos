import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { AgentReleasesTab } from '~/workspace/[account]/agent/_components/agent-releases-tab';
import { AgentWorkingDraftCard } from '~/workspace/[account]/agent/_components/agent-working-draft-card';
import { loadAgentReleases } from '~/workspace/[account]/agent/_lib/server/load-agent-releases';
import { loadAgentWorkingDraftState } from '~/workspace/[account]/agent/_lib/server/load-agent-working-draft-state';
import { workingDraftCard } from '~/workspace/[account]/agent/_lib/working-draft-card';

import { AgentSectionHeading } from '../../_components/agent-section-heading';

/**
 * Release › Releases (#1282): every release, where it runs, and comparing two.
 * Above them the working draft (ADR-0067): saving writes it, and Create release
 * is what turns it into the next release in this list.
 */
export default async function AgentReleasesPage(props: {
  params: Promise<{ account: string; id: string }>;
}) {
  const { account, id } = await props.params;
  const [i18n, releases, draft] = await Promise.all([
    createI18nServerInstance(),
    loadAgentReleases(account, id),
    loadAgentWorkingDraftState(account, id),
  ]);
  // Every control is shown; the database refuses what the role may not do.
  const card = workingDraftCard({ state: draft.state, canCreate: true });

  return (
    <div className="space-y-4">
      <AgentSectionHeading
        title={i18n.t('agent:sections.items.releases')}
        description={i18n.t('agent:sections.descriptions.releases')}
      />
      <AgentWorkingDraftCard
        agentId={id}
        card={card}
        draftRevision={draft.draftRevision}
      />
      <AgentReleasesTab
        releases={releases}
        accountSlug={account}
        agentId={id}
      />
    </div>
  );
}
