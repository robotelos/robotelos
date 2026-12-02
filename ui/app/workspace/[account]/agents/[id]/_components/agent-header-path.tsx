'use client';

import { usePathname, useSearchParams } from 'next/navigation';

import {
  PathBar,
  PathLink,
  PathSwitcher,
} from '~/components/path-bar/path-bar';

import {
  AGENT_RELEASE_PARAM,
  selectAgentRelease,
  switchAgentHref,
  switchReleaseHref,
} from '../_lib/agent-header';

export interface AgentHeaderPathLabels {
  path: string;
  agents: string;
  switchAgent: string;
  allAgents: string;
  switchRelease: string;
  latest: string;
  noRelease: string;
  /** "v{{version}}", already with the placeholder. */
  releaseName: string;
}

function releaseName(template: string, version: number) {
  return template.replace('{{version}}', String(version));
}

/**
 * The top of an agent's page (#1286): workspace › Agents › agent › release,
 * and each part switches in place. Switching the agent keeps the section,
 * switching the release keeps the page; nothing sends you back to a list.
 * Drawn by the path bar every page shares (#1800), which starts it with the
 * workspace.
 */
export function AgentHeaderPath(props: {
  account: string;
  agentId: string;
  agentName: string;
  agentsHref: string;
  agents: Array<{ id: string; name: string }>;
  /** Newest first. */
  releases: Array<{ id: string; version: number; status: string }>;
  labels: AgentHeaderPathLabels;
}) {
  const pathname = usePathname() ?? '';
  const searchParams = useSearchParams();
  const selected = selectAgentRelease(
    props.releases,
    searchParams?.get(AGENT_RELEASE_PARAM) ?? undefined,
  );
  const latest = props.releases[0] ?? null;
  const { labels } = props;

  return (
    <PathBar label={labels.path} testId="agent-header-path">
      <PathLink href={props.agentsHref} testId="agent-header-agents">
        {labels.agents}
      </PathLink>

      <PathSwitcher
        testId="agent-header-agent-switcher"
        ariaLabel={`${labels.switchAgent}: ${props.agentName}`}
        trigger={<span className="truncate">{props.agentName}</span>}
        optionTestId="agent-header-agent-option"
        options={props.agents.map((agent) => ({
          id: agent.id,
          label: agent.name,
          // Choosing the agent you are on changes nothing; as a link it would
          // drop the page you are on below its section.
          current: agent.id === props.agentId,
          href: switchAgentHref({
            pathname,
            account: props.account,
            fromAgentId: props.agentId,
            toAgentId: agent.id,
          }),
          data: { 'data-agent-id': agent.id },
        }))}
        all={{ label: labels.allAgents, href: props.agentsHref }}
      />

      {selected ? (
        <PathSwitcher
          testId="agent-header-release-switcher"
          triggerData={{ 'data-version': selected.version }}
          ariaLabel={`${labels.switchRelease}: ${releaseName(labels.releaseName, selected.version)}`}
          trigger={
            <>
              {releaseName(labels.releaseName, selected.version)}
              {selected.id === latest?.id ? (
                <span className="text-muted-foreground font-normal">
                  · {labels.latest}
                </span>
              ) : null}
            </>
          }
          optionTestId="agent-header-release-option"
          menuClassName="max-h-80 w-48 overflow-y-auto"
          options={props.releases.map((version) => ({
            id: version.id,
            label: releaseName(labels.releaseName, version.version),
            note: version.id === latest?.id ? labels.latest : undefined,
            current: version.id === selected.id,
            href: switchReleaseHref({
              pathname,
              search: searchParams?.toString() ?? '',
              version: version.version,
              latestVersion: latest?.version ?? null,
            }),
            data: {
              'data-version': version.version,
              'data-release-id': version.id,
            },
          }))}
        />
      ) : (
        <span className="px-1" data-test="agent-header-no-release">
          {labels.noRelease}
        </span>
      )}
    </PathBar>
  );
}
