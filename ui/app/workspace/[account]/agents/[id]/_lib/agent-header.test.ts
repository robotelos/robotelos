import { describe, expect, it } from 'vitest';

import {
  agentSectionOf,
  selectAgentRelease,
  showsLatestVersionOnly,
  switchAgentHref,
  switchReleaseHref,
  switcherAgents,
} from './agent-header';

const BASE = '/workspace/acme/agents/agent-1';

describe('agentSectionOf', () => {
  it.each([
    [`${BASE}/configure`, 'configuration'],
    [`${BASE}/configure/skills`, 'skills'],
    [`${BASE}/evaluate/compare`, 'compare'],
    [`${BASE}/release/releases`, 'releases'],
    [`${BASE}/settings/model`, 'model'],
  ] as const)('%s is the %s page', (pathname, page) => {
    expect(agentSectionOf(pathname, 'acme', 'agent-1')).toBe(page);
  });

  it('collapses a page below a section to that section', () => {
    // The compare page with versions chosen is still the compare page.
    expect(
      agentSectionOf(`${BASE}/evaluate/compare/`, 'acme', 'agent-1'),
    ).toBe('compare');
  });

  it('prefers the most specific section', () => {
    // `configure/skills` sits below `configure`; it is its own section.
    expect(
      agentSectionOf(`${BASE}/configure/skills/`, 'acme', 'agent-1'),
    ).toBe('skills');
  });

  it('falls back to Configuration off the known sections', () => {
    expect(agentSectionOf(`${BASE}/publish`, 'acme', 'agent-1')).toBe(
      'configuration',
    );
    expect(agentSectionOf('/workspace/acme/agents', 'acme', 'agent-1')).toBe(
      'configuration',
    );
  });
});

describe('switchAgentHref (S4)', () => {
  it('keeps the section when switching to another agent', () => {
    expect(
      switchAgentHref({
        pathname: `${BASE}/evaluate/compare`,
        account: 'acme',
        fromAgentId: 'agent-1',
        toAgentId: 'agent-2',
      }),
    ).toBe('/workspace/acme/agents/agent-2/evaluate/compare');
  });

  it('drops what belongs to the old agent: sub-pages and its version', () => {
    expect(
      switchAgentHref({
        pathname: `${BASE}/evaluate/compare/`,
        account: 'acme',
        fromAgentId: 'agent-1',
        toAgentId: 'agent-2',
      }),
    ).toBe('/workspace/acme/agents/agent-2/evaluate/compare');
  });
});

describe('switchReleaseHref (S2)', () => {
  it('stays on the page and names the version', () => {
    expect(
      switchReleaseHref({
        pathname: `${BASE}/release/releases`,
        search: '',
        version: 11,
        latestVersion: 12,
      }),
    ).toBe(`${BASE}/release/releases?version=11`);
  });

  it('keeps the page’s other parameters', () => {
    expect(
      switchReleaseHref({
        pathname: `${BASE}/evaluate/compare`,
        search: '?v1=a&version=12',
        version: 10,
        latestVersion: 12,
      }),
    ).toBe(`${BASE}/evaluate/compare?v1=a&version=10`);
  });

  it('drops the parameter for the latest version, which is the default', () => {
    expect(
      switchReleaseHref({
        pathname: `${BASE}/release/releases`,
        search: '?version=11',
        version: 12,
        latestVersion: 12,
      }),
    ).toBe(`${BASE}/release/releases`);
  });
});

const versions = [
  { id: 'v12', version: 12 },
  { id: 'v11', version: 11 },
  { id: 'v10', version: 10 },
];

describe('selectAgentRelease', () => {
  it('is the latest without a parameter', () => {
    expect(selectAgentRelease(versions, undefined)?.id).toBe('v12');
  });

  it('is the named version', () => {
    expect(selectAgentRelease(versions, '11')?.id).toBe('v11');
    expect(selectAgentRelease(versions, ['10'])?.id).toBe('v10');
  });

  it.each(['13', 'abc', '11abc', '', '-1', '1e1', ' 11'])(
    'falls back to the latest for %j, which names no version',
    (raw) => {
      expect(selectAgentRelease(versions, raw)?.id).toBe('v12');
    },
  );

  it('is nothing for an agent without versions', () => {
    expect(selectAgentRelease([], '1')).toBeNull();
  });
});

describe('showsLatestVersionOnly', () => {
  // The notice "this page shows the latest version" must be true where it
  // appears: on the pages that edit or describe one version, which is always
  // the latest.
  it.each([
    'configuration',
    // What the agent uses is edited on the latest version too (#1345).
    'skills',
    'tools',
    // The settings pages edit the latest version too (#1881).
    'general',
    'model',
    'runtime',
  ] as const)('%s shows the latest version, whatever is selected', (page) => {
    expect(showsLatestVersionOnly(page)).toBe(true);
  });

  it.each([
    // Show every version, or none in particular.
    'releases',
    'compare',
  ] as const)('%s does not claim to show the latest', (page) => {
    expect(showsLatestVersionOnly(page)).toBe(false);
  });
});

describe('switcherAgents', () => {
  const current = { id: 'a9', name: 'mira' };

  it('lists the agents by name', () => {
    expect(
      switcherAgents(
        [
          { id: 'a2', name: 'zeno' },
          { id: 'a9', name: 'mira' },
          { id: 'a1', name: 'ada' },
        ],
        current,
      ).map((agent) => agent.name),
    ).toEqual(['ada', 'mira', 'zeno']);
  });

  // The switcher loads the first 50 agents; the one you are on is always
  // offered, so the header never names an agent its menu cannot show.
  it('adds the current agent when it is past the first page', () => {
    expect(switcherAgents([{ id: 'a1', name: 'ada' }], current)).toEqual([
      { id: 'a1', name: 'ada' },
      { id: 'a9', name: 'mira' },
    ]);
  });

  it('never lists the current agent twice', () => {
    expect(
      switcherAgents([current, { id: 'a1', name: 'ada' }], current),
    ).toHaveLength(2);
  });
});
