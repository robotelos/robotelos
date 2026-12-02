// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { currentNavigationPath, groupStartsOpen, sidebarStartsOpen } from './navigation-state';

const main = {
  label: 'Workspace',
  children: [
    { label: 'Agents', path: '/workspace/acme/agents' },
    { label: 'Settings', path: '/workspace/acme/settings' },
  ],
};
const more = { label: 'More', children: [{ label: 'Secrets', path: '/workspace/acme/settings/secrets' }] };

describe('currentNavigationPath', () => {
  it('is the entry that stands for the page of an area through its activePaths', () => {
    const area = { label: 'Workspace', children: [{ label: 'Resources', path: '/workspace/acme/models', activePaths: ['/workspace/acme/models', '/workspace/acme/prompts'] }, { label: 'Agents', path: '/workspace/acme/agents' }] };
    expect(currentNavigationPath([area], '/workspace/acme/prompts/42')).toBe('/workspace/acme/models');
    expect(currentNavigationPath([area], '/workspace/acme/agents/1')).toBe('/workspace/acme/agents');
    expect(currentNavigationPath([area], '/workspace/acme/elsewhere')).toBeUndefined();
  });
  it('is the entry whose page is open', () => {
    expect(currentNavigationPath([main], '/workspace/acme/agents')).toBe('/workspace/acme/agents');
  });

  it('is the entry above a page that is not in the navigation itself', () => {
    expect(currentNavigationPath([main], '/workspace/acme/agents/42/release/releases')).toBe('/workspace/acme/agents');
  });

  it('is the most specific entry when one entry lies below another, across groups', () => {
    expect(currentNavigationPath([main, more], '/workspace/acme/settings/secrets/new')).toBe('/workspace/acme/settings/secrets');
    expect(currentNavigationPath([main, more], '/workspace/acme/settings')).toBe('/workspace/acme/settings');
  });

  it('does not take a page for an entry whose path only starts with the same letters', () => {
    expect(currentNavigationPath([main], '/workspace/acme/agents-archive')).toBeUndefined();
  });

  it('ignores the query and a trailing slash', () => {
    expect(currentNavigationPath([main], '/workspace/acme/agents/?query=a')).toBe('/workspace/acme/agents');
  });

  it('is nothing on a page outside the navigation', () => {
    expect(currentNavigationPath([main], '/workspace/acme/chat')).toBeUndefined();
  });
});

describe('groupStartsOpen', () => {
  it('is open unless the group can be folded and starts folded', () => {
    expect(groupStartsOpen(main, undefined)).toBe(true);
    expect(groupStartsOpen({ ...main, collapsible: true }, undefined)).toBe(true);
    expect(groupStartsOpen({ ...main, collapsible: true, collapsed: true }, undefined)).toBe(false);
  });

  it('ignores the folded start of a group nobody could open again', () => {
    expect(groupStartsOpen({ ...main, collapsible: false, collapsed: true }, undefined)).toBe(true);
  });

  it('is open when it holds the current page, so the current entry is never hidden', () => {
    expect(groupStartsOpen({ ...main, collapsible: true, collapsed: true }, '/workspace/acme/settings')).toBe(true);
  });
});

describe('sidebarStartsOpen', () => {
  it('follows what the person chose last, which the sidebar keeps in its cookie', () => {
    expect(sidebarStartsOpen('false', false)).toBe(false);
    expect(sidebarStartsOpen('true', true)).toBe(true);
  });

  it('follows the configuration when the person has not chosen, or the cookie says something else', () => {
    expect(sidebarStartsOpen(undefined, false)).toBe(true);
    expect(sidebarStartsOpen(undefined, true)).toBe(false);
    expect(sidebarStartsOpen('maybe', true)).toBe(false);
  });
});
