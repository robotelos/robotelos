import { describe, expect, it } from 'vitest';

import {
  AGENT_SECTION_ROUTES,
  agentSectionHref,
  buildAgentSections,
  legacyAgentTabHref,
} from './agent-sections';

// #1282 — an agent's page holds everything that belongs to that agent, in
// four groups with a hint each; the URLs of the old tabs keep working.

const t = (key: string) => `t(${key})`;

describe('buildAgentSections', () => {
  const sections = buildAgentSections({
    account: 'acme',
    agentId: 'a1',
    t,
  });

  it('groups the agent as Build, Evaluate, Release and Settings, in that order', () => {
    expect(sections.map((section) => section.id)).toEqual([
      'build',
      'evaluate',
      'release',
      'settings',
    ]);
  });

  it('gives every group a translated label, and no description (#1806)', () => {
    for (const section of sections) {
      expect(section.label).toBe(`t(agent:sections.${section.id}.title)`);
      expect(section).not.toHaveProperty('hint');
    }
  });

  it('gives every item an icon of its own (#1806)', () => {
    const icons = sections.flatMap((section) =>
      section.items.map((item) => [item.id, item.icon]),
    );

    expect(Object.fromEntries(icons)).toEqual({
      configuration: 'sliders',
      skills: 'puzzle',
      tools: 'wrench',
      compare: 'compare',
      releases: 'history',
      general: 'bot',
      model: 'cpu',
      runtime: 'gauge',
    });
  });

  it('links every item to its own page of this agent', () => {
    const hrefs = sections.flatMap((section) =>
      section.items.map((item) => item.href),
    );

    expect(hrefs).toEqual([
      '/workspace/acme/agents/a1/configure',
      '/workspace/acme/agents/a1/configure/skills',
      '/workspace/acme/agents/a1/configure/tools',
      '/workspace/acme/agents/a1/evaluate/compare',
      '/workspace/acme/agents/a1/release/releases',
      '/workspace/acme/agents/a1/settings/general',
      '/workspace/acme/agents/a1/settings/model',
      '/workspace/acme/agents/a1/settings/runtime',
    ]);
    expect(new Set(hrefs).size).toBe(hrefs.length);
  });
});

describe('agentSectionHref', () => {
  it('builds the URL of a section page, with a query when given one', () => {
    expect(agentSectionHref('acme', 'a1', 'compare')).toBe(
      '/workspace/acme/agents/a1/evaluate/compare',
    );
    expect(
      agentSectionHref('acme', 'a1', 'compare', { v1: 'x', v2: 'y' }),
    ).toBe('/workspace/acme/agents/a1/evaluate/compare?v1=x&v2=y');
  });

  it('has a route for every section page', () => {
    expect(Object.keys(AGENT_SECTION_ROUTES).sort()).toEqual(
      [
        'compare',
        'configuration',
        'general',
        'model',
        'runtime',
        'skills',
        'tools',
        'releases',
      ].sort(),
    );
  });
});

describe('legacyAgentTabHref', () => {
  // S4 — a link from a ticket to an old tab lands on its new page, with
  // nothing it carried lost.
  const to = (search: Record<string, string | string[] | undefined>) =>
    legacyAgentTabHref('acme', 'a1', search);

  it.each([
    [undefined, '/workspace/acme/agents/a1/configure'],
    ['configuration', '/workspace/acme/agents/a1/configure'],
    ['details', '/workspace/acme/agents/a1/configure'],
    ['releases', '/workspace/acme/agents/a1/release/releases'],
    ['release', '/workspace/acme/agents/a1/release/releases'],
    // Tabs of features that are not here (the flow, routing, the card) land on the first page.
    ['flow', '/workspace/acme/agents/a1/configure'],
    ['routing', '/workspace/acme/agents/a1/configure'],
    ['something-else', '/workspace/acme/agents/a1/configure'],
    // An object's own built-ins are not tabs: `LEGACY_TABS.constructor` is
    // a function, and would have become the page's path.
    ['constructor', '/workspace/acme/agents/a1/configure'],
    ['toString', '/workspace/acme/agents/a1/configure'],
    ['__proto__', '/workspace/acme/agents/a1/configure'],
    ['hasOwnProperty', '/workspace/acme/agents/a1/configure'],
  ])('sends ?tab=%s to %s', (tab, href) => {
    expect(to({ tab })).toBe(href);
  });

  it('keeps every other query parameter', () => {
    expect(to({ tab: 'release', version: '2', page: '3' })).toBe(
      '/workspace/acme/agents/a1/release/releases?version=2&page=3',
    );
  });

  it('keeps a repeated parameter', () => {
    expect(to({ tab: 'releases', channels: ['web', 'voice'] })).toBe(
      '/workspace/acme/agents/a1/release/releases?channels=web&channels=voice',
    );
  });
});

// #1881: an agent's settings are pages of their own, as the list in the
// menu — each holding one part, so a person finds the model or a voice
// setting without scrolling past everything else.
describe('the settings pages', () => {
  it('are General, Model and Runtime', () => {
    const settings = buildAgentSections({
      account: 'acme',
      agentId: 'a1',
      t,
    }).find((section) => section.id === 'settings');

    expect(settings?.items.map((item) => item.id)).toEqual([
      'general',
      'model',
      'runtime',
    ]);
  });
});

// #1345: what an agent is told and what it uses are pages of their own under
// Build, each listing only its part.
describe('the build pages', () => {
  it('are Instructions, Skills and Tools', () => {
    const build = buildAgentSections({
      account: 'acme',
      agentId: 'a1',
      t,
    }).find((section) => section.id === 'build');

    expect(build?.items.map((item) => item.id)).toEqual([
      'configuration',
      'skills',
      'tools',
    ]);
  });
});
