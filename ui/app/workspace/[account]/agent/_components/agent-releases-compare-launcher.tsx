'use client';

import { VersionCompareLauncher } from '~/components/comparison/version-compare-launcher';
import pathsConfig from '~/config/paths.config';

/** Minimal row shape for the launcher (avoid importing server-only loaders in a client file). */
export interface AgentReleaseCompareOption {
  id: string;
  version: number;
  status: string;
}

interface AgentReleasesCompareLauncherProps {
  accountSlug: string;
  agentId: string;
  releases: AgentReleaseCompareOption[];
}

export function AgentReleasesCompareLauncher({
  accountSlug,
  agentId,
  releases,
}: AgentReleasesCompareLauncherProps) {
  const rows = releases.map((v) => ({
    id: v.id,
    version: v.version,
    detail: v.status,
  }));

  return (
    <VersionCompareLauncher
      accountSlug={accountSlug}
      entityId={agentId}
      comparePathTemplate={pathsConfig.app.workspaceAgentCompare}
      versions={rows}
      dataTestPrefix="agent-compare"
      labels="releaseComparison"
    />
  );
}
