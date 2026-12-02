import { ComparisonActions } from '~/components/comparison/comparison-actions';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { withI18n } from '~/lib/i18n/with-i18n';
import { AgentComparisonView } from '~/workspace/[account]/agent/_components/agent-comparison-view';
import { AgentReleasesCompareLauncher } from '~/workspace/[account]/agent/_components/agent-releases-compare-launcher';
import { compareAgentReleasesAction } from '~/workspace/[account]/agent/_lib/server/actions/compare-agent-releases';
import { loadAgentReleases } from '~/workspace/[account]/agent/_lib/server/load-agent-releases';

import { AgentSectionHeading } from '../../_components/agent-section-heading';

interface PageProps {
  params: Promise<{ account: string; id: string }>;
  searchParams: Promise<{ v1?: string; v2?: string }>;
}

export const generateMetadata = async () => {
  const i18n = await createI18nServerInstance();
  const title = i18n.t('common:releaseComparison.title');
  return { title };
};

/**
 * Evaluate › Compare (#1282): two releases of the agent side by side. Opened
 * from the menu, with no versions chosen yet, it asks which two.
 */
async function AgentReleaseComparePage(props: PageProps) {
  const [{ account, id }, searchParams, i18n] = await Promise.all([
    props.params,
    props.searchParams,
    createI18nServerInstance(),
  ]);
  const title = i18n.t('agent:compareVersionsTitle');
  const firstId = searchParams.v1;
  const secondId = searchParams.v2;

  if (!firstId || !secondId) {
    const releases = await loadAgentReleases(account, id);

    return (
      <div className="space-y-4">
        <AgentSectionHeading
          title={title}
          description={i18n.t('agent:sections.descriptions.compare')}
        />
        {releases.length >= 2 ? (
          <AgentReleasesCompareLauncher
            accountSlug={account}
            agentId={id}
            releases={releases}
          />
        ) : (
          <p
            className="text-sm text-muted-foreground"
            data-test="agent-compare-needs-two-releases"
          >
            {i18n.t('agent:sections.compareNeedsTwoVersions')}
          </p>
        )}
      </div>
    );
  }

  const comparison = await compareAgentReleasesAction(account, {
    agentId: id,
    firstId,
    secondId,
  });
  const agentComparePath = createWorkspaceAccountPath(
    pathsConfig.app.workspaceAgentCompare.replace(':id', id),
    account,
  );
  const shareUrl = `${process.env.NEXT_PUBLIC_SITE_URL}${agentComparePath}?v1=${firstId}&v2=${secondId}`;

  return (
    <div className="space-y-6">
      <AgentSectionHeading
        title={title}
        description={i18n.t('agent:sections.descriptions.compare')}
        back={{
          href: agentComparePath,
          label: i18n.t('agent:sections.chooseOtherVersions'),
        }}
      >
        <ComparisonActions shareUrl={shareUrl} />
      </AgentSectionHeading>
      <AgentComparisonView comparison={comparison} />
    </div>
  );
}

export default withI18n(AgentReleaseComparePage);
