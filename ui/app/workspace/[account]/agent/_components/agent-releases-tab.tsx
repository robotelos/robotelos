import { GitBranch } from 'lucide-react';

import { Card, CardContent } from '~/components/ui/card';

import { createI18nServerInstance } from '~/lib/i18n/i18n.server';

import { type AgentRelease } from '../_lib/server/load-agent-releases';
import { AgentReleasesCompareLauncher } from './agent-releases-compare-launcher';
import { AgentReleasesTable } from './agent-releases-table';

interface AgentReleasesTabProps {
  releases: AgentRelease[];
  accountSlug: string;
  agentId: string;
}

export async function AgentReleasesTab({
  releases,
  accountSlug,
  agentId,
}: AgentReleasesTabProps) {
  const i18n = await createI18nServerInstance();
  // The current release is the first one: they are ordered by number, newest first.
  const currentReleaseId = releases.length > 0 ? releases[0]?.id : undefined;

  return (
    <div className="space-y-8">
      {releases.length >= 2 ? (
        <div className="space-y-4">
          <div>
            <h3 className="text-lg font-medium">
              {i18n.t('common:releaseComparison.compareVersions')}
            </h3>
            <p className="text-sm text-muted-foreground">
              {i18n.t('common:releaseComparison.selectVersionsToCompare')}
            </p>
          </div>
          <AgentReleasesCompareLauncher
            accountSlug={accountSlug}
            agentId={agentId}
            releases={releases}
          />
        </div>
      ) : null}

      {releases.length === 0 ? (
        <Card>
          <CardContent className="text-muted-foreground py-8 text-center">
            <GitBranch className="mx-auto mb-4 h-12 w-12 opacity-50" />
            <p>
              {i18n.t('agent:noVersions', {
                defaultValue: 'No releases found',
              })}
            </p>
            <p className="mt-2 text-sm">
              {i18n.t('agent:noVersionsDescription', {
                defaultValue:
                  'Save changes as a draft, then create a release when it is ready to deploy.',
              })}
            </p>
          </CardContent>
        </Card>
      ) : (
        <div
          className={
            releases.length >= 2 ? 'space-y-4 border-t pt-8' : 'space-y-4'
          }
        >
          <AgentReleasesTable
            data={releases}
            currentReleaseId={currentReleaseId}
          />
        </div>
      )}
    </div>
  );
}
