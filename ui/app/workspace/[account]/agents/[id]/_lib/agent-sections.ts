import type { SectionFrameSection } from '~/components/section-frame';
import type { SectionIconName } from '~/components/section-icons';

/**
 * An agent's page, as the groups of its side menu (#1282): Build, Evaluate,
 * Release and Settings, each page with its icon (#1806). A plain module, no React:
 * the menu crosses to the client, and the redirects of the old URLs use the
 * same routes.
 */

/** Every page of an agent, by the path below `agents/<id>/`. */
export const AGENT_SECTION_ROUTES = {
  configuration: 'configure',
  skills: 'configure/skills',
  tools: 'configure/tools',
  compare: 'evaluate/compare',
  releases: 'release/releases',
  general: 'settings/general',
  model: 'settings/model',
  runtime: 'settings/runtime',
} as const;

export type AgentSectionPage = keyof typeof AGENT_SECTION_ROUTES;

/** What each page's item shows beside its name (#1806). */
const AGENT_SECTION_ICONS: Record<AgentSectionPage, SectionIconName> = {
  configuration: 'sliders',
  skills: 'puzzle',
  tools: 'wrench',
  compare: 'compare',
  releases: 'history',
  general: 'bot',
  model: 'cpu',
  runtime: 'gauge',
};

type SearchParams = Record<string, string | string[] | undefined>;

function toQuery(search: SearchParams): string {
  const query = new URLSearchParams();

  for (const [key, value] of Object.entries(search)) {
    for (const item of Array.isArray(value) ? value : [value]) {
      if (item !== undefined) query.append(key, item);
    }
  }

  const text = query.toString();
  return text ? `?${text}` : '';
}

export function agentSectionHref(
  account: string,
  agentId: string,
  page: AgentSectionPage,
  search: SearchParams = {},
): string {
  return `/workspace/${account}/agents/${agentId}/${AGENT_SECTION_ROUTES[page]}${toQuery(search)}`;
}

const GROUPS: Array<{
  id: 'build' | 'evaluate' | 'release' | 'settings';
  pages: AgentSectionPage[];
}> = [
  {
    id: 'build',
    // Instructions (the Configuration page), then what the agent uses, each
    // kind on a page of its own (#1345).
    pages: ['configuration', 'skills', 'tools'],
  },
  { id: 'evaluate', pages: ['compare'] },
  { id: 'release', pages: ['releases'] },
  // General, Model and Runtime hold what the Configuration form used to
  // (#1881).
  { id: 'settings', pages: ['general', 'model', 'runtime'] },
];

export function buildAgentSections(input: {
  account: string;
  agentId: string;
  t: (key: string) => string;
}): SectionFrameSection[] {
  return GROUPS.map((group) => ({
    id: group.id,
    label: input.t(`agent:sections.${group.id}.title`),
    items: group.pages.map((page) => ({
      id: page,
      label: input.t(`agent:sections.items.${page}`),
      href: agentSectionHref(input.account, input.agentId, page),
      icon: AGENT_SECTION_ICONS[page],
    })),
  }));
}

/** The old `?tab=` of the agent page, by the page that now holds it. */
const LEGACY_TABS: Record<string, AgentSectionPage> = {
  configuration: 'configuration',
  details: 'configuration',
  releases: 'releases',
  release: 'releases',
};

/**
 * Where a link to the old tabbed page lands (S4): the page that holds that
 * tab now, with every other parameter it carried.
 */
export function legacyAgentTabHref(
  account: string,
  agentId: string,
  search: SearchParams,
): string {
  const { tab, ...rest } = search;
  const key = Array.isArray(tab) ? tab[0] : tab;
  // Own keys only: `?tab=constructor` must not read Object's built-ins.
  const page =
    (key && Object.hasOwn(LEGACY_TABS, key) && LEGACY_TABS[key]) ||
    'configuration';

  return agentSectionHref(account, agentId, page, rest);
}
