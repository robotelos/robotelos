// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { NavigationConfigSchema } from './navigation-config.schema';

const agents = { label: 'common:routes.agents', path: '/workspace/acme/agents' };
const group = { label: 'common:routes.workspace', children: [agents] };

describe('NavigationConfigSchema', () => {
  it('accepts a group of entries and keeps what each entry says', () => {
    const icon = { some: 'element' };
    const config = NavigationConfigSchema.parse({
      routes: [{ ...group, hideLabel: true, collapsible: false, children: [{ ...agents, description: 'common:navDescriptions.agents', Icon: icon }] }],
    });
    expect(config.routes).toHaveLength(1);
    expect(config.routes[0]).toMatchObject({ label: 'common:routes.workspace', hideLabel: true, collapsible: false });
    expect(config.routes[0]!.children[0]).toEqual({ ...agents, description: 'common:navDescriptions.agents', Icon: icon });
  });

  it('starts with the sidebar open unless the setting says otherwise', () => {
    expect(NavigationConfigSchema.parse({ routes: [group] }).sidebarCollapsed).toBe(false);
    expect(NavigationConfigSchema.parse({ routes: [group], sidebarCollapsed: undefined }).sidebarCollapsed).toBe(false);
  });

  it('reads the collapsed setting as an environment variable gives it, or as a boolean', () => {
    expect(NavigationConfigSchema.parse({ routes: [group], sidebarCollapsed: 'true' }).sidebarCollapsed).toBe(true);
    expect(NavigationConfigSchema.parse({ routes: [group], sidebarCollapsed: 'false' }).sidebarCollapsed).toBe(false);
    expect(NavigationConfigSchema.parse({ routes: [group], sidebarCollapsed: true }).sidebarCollapsed).toBe(true);
  });

  it('refuses a collapsed setting that is neither true nor false', () => {
    expect(NavigationConfigSchema.safeParse({ routes: [group], sidebarCollapsed: 'yes' }).success).toBe(false);
  });

  it('refuses a configuration without routes', () => {
    expect(NavigationConfigSchema.safeParse({}).success).toBe(false);
  });

  it('refuses an entry without a label, without a path, or with a path that is not absolute', () => {
    const withEntry = (entry: unknown) => NavigationConfigSchema.safeParse({ routes: [{ ...group, children: [entry] }] });
    expect(withEntry({ path: '/a' }).success).toBe(false);
    expect(withEntry({ label: '', path: '/a' }).success).toBe(false);
    expect(withEntry({ label: 'a' }).success).toBe(false);
    expect(withEntry({ label: 'a', path: 'agents' }).success).toBe(false);
    expect(withEntry({ label: 'a', path: '/agents' }).success).toBe(true);
  });

  it('refuses a group without a label or without entries of its own', () => {
    expect(NavigationConfigSchema.safeParse({ routes: [{ children: [agents] }] }).success).toBe(false);
    expect(NavigationConfigSchema.safeParse({ routes: [{ label: 'a' }] }).success).toBe(false);
  });

  it('refuses a misspelt key instead of dropping it', () => {
    expect(NavigationConfigSchema.safeParse({ routes: [{ ...group, children: [{ label: 'a', path: '/a', href: '/b' }] }] }).success).toBe(false);
    expect(NavigationConfigSchema.safeParse({ routes: [{ ...group, hidelabel: true }] }).success).toBe(false);
  });

  it('refuses two entries with the same path, which could not both be the current one', () => {
    const result = NavigationConfigSchema.safeParse({ routes: [group, { label: 'other', children: [{ label: 'again', path: agents.path }] }] });
    expect(result.success).toBe(false);
  });
});
