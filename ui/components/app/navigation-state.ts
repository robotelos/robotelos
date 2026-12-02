// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { resolveActiveHref } from '~/components/resolve-active-href';

// What the workspace navigation shows for a URL and how it starts. A plain module without React, so the decisions are
// tested without rendering and a server component can ask them too.

interface Group {
  collapsible?: boolean;
  collapsed?: boolean;
  children: readonly { path: string; activePaths?: readonly string[] }[];
}

/** The path of the entry a page belongs to: the entry's own page or one below it, the most specific entry of all groups. */
export function currentNavigationPath(groups: readonly Group[], pathname: string): string | undefined {
  // An entry stands for its own page and for the pages in `activePaths`; the most specific page of all entries wins.
  const owners = new Map<string, string>();
  for (const group of groups) {
    for (const entry of group.children) {
      for (const href of [entry.path, ...(entry.activePaths ?? [])]) if (!owners.has(href)) owners.set(href, entry.path);
    }
  }
  const href = resolveActiveHref(pathname, [...owners.keys()]);
  return href === undefined ? undefined : owners.get(href);
}

/**
 * Whether a group shows its entries when the page loads. A group starts folded only when the person can open it again,
 * and never when it holds the current page.
 */
export function groupStartsOpen(group: Group, currentPath: string | undefined): boolean {
  if (!group.collapsible || !group.collapsed) return true;
  return group.children.some((entry) => entry.path === currentPath);
}

/**
 * Whether the sidebar starts wide. The person's last choice wins: the sidebar writes it to its cookie as `true` or
 * `false`. Without a choice the configuration decides.
 */
export function sidebarStartsOpen(cookie: string | undefined, collapsedByConfiguration: boolean): boolean {
  if (cookie === 'true') return true;
  if (cookie === 'false') return false;
  return !collapsedByConfiguration;
}
