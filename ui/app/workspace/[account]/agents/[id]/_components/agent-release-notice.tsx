'use client';

import Link from 'next/link';
import { usePathname, useSearchParams } from 'next/navigation';

import { Info } from 'lucide-react';

import {
  AGENT_RELEASE_PARAM,
  agentSectionOf,
  selectAgentRelease,
  showsLatestVersionOnly,
  switchReleaseHref,
} from '../_lib/agent-header';

export interface AgentReleaseNoticeLabels {
  /** "Test and Publish use v{{selected}}. This page shows the latest, v{{latest}}." */
  text: string;
  backToLatest: string;
}

/**
 * Said when an older release is selected on a page that shows only the latest
 * (#1286): editing always starts from the latest release, so the page cannot
 * pretend to be the selected one. Test and Publish do use the selection.
 * Pages that list every release, or show the selected one, say nothing.
 */
export function AgentReleaseNotice(props: {
  account: string;
  agentId: string;
  /** Newest first. */
  releases: Array<{ id: string; version: number }>;
  labels: AgentReleaseNoticeLabels;
}) {
  const pathname = usePathname() ?? '';
  const searchParams = useSearchParams();
  const selected = selectAgentRelease(
    props.releases,
    searchParams?.get(AGENT_RELEASE_PARAM) ?? undefined,
  );
  const latest = props.releases[0];
  const section = agentSectionOf(pathname, props.account, props.agentId);

  if (
    !selected ||
    !latest ||
    selected.id === latest.id ||
    !showsLatestVersionOnly(section)
  ) {
    return null;
  }

  return (
    <div
      role="status"
      data-test="agent-release-notice"
      className="bg-muted/50 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md border px-3 py-2 text-sm"
    >
      <Info aria-hidden className="text-muted-foreground h-4 w-4 shrink-0" />
      <span>
        {props.labels.text
          .replace('{{selected}}', String(selected.version))
          .replace('{{latest}}', String(latest.version))}
      </span>
      <Link
        href={switchReleaseHref({
          pathname,
          search: searchParams?.toString() ?? '',
          version: latest.version,
          latestVersion: latest.version,
        })}
        className="font-medium underline-offset-4 hover:underline"
      >
        {props.labels.backToLatest}
      </Link>
    </div>
  );
}
