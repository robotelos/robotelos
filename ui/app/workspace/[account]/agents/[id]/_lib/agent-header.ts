import { resolveActiveHref } from '~/components/resolve-active-href';
import {
  AGENT_SECTION_ROUTES,
  type AgentSectionPage,
  agentSectionHref,
} from './agent-sections';

/**
 * The header of an agent's page (#1286): a path whose parts switch the
 * workspace, the agent and the version in place. A plain module, no React —
 * the switchers run in the browser, the pages that honour a version on the
 * server, and both must read the URL the same way.
 */

/** The search parameter that names the version a page shows. */
export const AGENT_RELEASE_PARAM = 'version';

/**
 * The sections that edit or describe one release, which is always the latest:
 * editing starts from it, and saving writes the working draft. Release
 * › Releases and Evaluate › Compare list every release; the rest show none.
 */
const LATEST_ONLY_SECTIONS: readonly AgentSectionPage[] = [
  'configuration',
  // What the agent uses (#1345) and its settings pages (#1881) edit the
  // latest version, like Configuration.
  'skills',
  'tools',
  'general',
  'model',
  'runtime',
];

export function showsLatestVersionOnly(page: AgentSectionPage): boolean {
  return LATEST_ONLY_SECTIONS.includes(page);
}

const SECTION_PAGES = Object.keys(AGENT_SECTION_ROUTES) as AgentSectionPage[];

/**
 * The section a URL belongs to. A page below a section (one test case) is that
 * section; anything else is Configuration, the agent's first page.
 */
export function agentSectionOf(
  pathname: string,
  account: string,
  agentId: string,
): AgentSectionPage {
  const hrefs = SECTION_PAGES.map((page) =>
    agentSectionHref(account, agentId, page),
  );
  const active = resolveActiveHref(pathname, hrefs);

  return active
    ? SECTION_PAGES[hrefs.indexOf(active)]!
    : ('configuration' satisfies AgentSectionPage);
}

/**
 * Another agent, on the same section (S4). Nothing of the old agent travels:
 * not its sub-page, not its version.
 */
export function switchAgentHref(input: {
  pathname: string;
  account: string;
  fromAgentId: string;
  toAgentId: string;
}): string {
  return agentSectionHref(
    input.account,
    input.toAgentId,
    agentSectionOf(input.pathname, input.account, input.fromAgentId),
  );
}

/**
 * The same page for another version (S2). The latest is the default, so it
 * needs no parameter — a link without one keeps meaning "the latest".
 */
export function switchReleaseHref(input: {
  pathname: string;
  search: string;
  version: number;
  latestVersion: number | null;
}): string {
  const query = new URLSearchParams(input.search);

  if (input.version === input.latestVersion) {
    query.delete(AGENT_RELEASE_PARAM);
  } else {
    query.set(AGENT_RELEASE_PARAM, String(input.version));
  }

  const text = query.toString();
  return text ? `${input.pathname}?${text}` : input.pathname;
}

/**
 * The version a URL names, newest first in `versions`. A parameter that names
 * no version of this agent is the latest, never an error: it is a link that
 * outlived its version.
 */
export function selectAgentRelease<V extends { version: number }>(
  versions: readonly V[],
  raw: string | string[] | undefined,
): V | null {
  const value = Array.isArray(raw) ? raw[0] : raw;
  const wanted = value && /^\d+$/.test(value) ? Number(value) : null;

  return (
    (wanted === null
      ? undefined
      : versions.find((version) => version.version === wanted)) ??
    versions[0] ??
    null
  );
}

/**
 * The agents the header's switcher offers, by name. It loads the first page
 * of them; the agent you are on is always offered, so the header never names
 * an agent its own menu cannot show.
 */
export function switcherAgents(
  agents: ReadonlyArray<{ id: string; name: string }>,
  current: { id: string; name: string },
): Array<{ id: string; name: string }> {
  const listed = agents.map((agent) => ({ id: agent.id, name: agent.name }));

  return [
    ...listed,
    ...(listed.some((agent) => agent.id === current.id)
      ? []
      : [{ id: current.id, name: current.name }]),
  ].sort((a, b) => a.name.localeCompare(b.name));
}
