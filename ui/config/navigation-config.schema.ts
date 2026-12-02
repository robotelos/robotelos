// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { ReactNode } from 'react';

import { z } from 'zod';

// What a navigation of the application is made of: groups of entries, each entry a page. The sidebar of a workspace and the
// phone's menu are both drawn from one such configuration (config/navigation.config.tsx). Keys are checked strictly: a
// misspelt key is a mistake of the configuration, and it is refused instead of being dropped without a word.

/** One page in the navigation. `label` and `description` are i18n keys; `Icon` is the element drawn before the label. */
const NavigationEntrySchema = z.strictObject({
  label: z.string().min(1),
  path: z.string().startsWith('/'),
  /** Further pages the entry stands for: an entry that opens an area is current on every page of the area. */
  activePaths: z.array(z.string().startsWith('/')).optional(),
  /** When true, only the exact path matches (the home entry). */
  end: z.boolean().optional(),
  description: z.string().min(1).optional(),
  Icon: z.custom<ReactNode>().optional(),
});

/** Entries under one heading. `hideLabel` keeps the heading as the group's name without drawing it. */
const NavigationGroupSchema = z.strictObject({
  label: z.string().min(1),
  hideLabel: z.boolean().optional(),
  /** The person can fold the group; `collapsed` is how it starts. */
  collapsible: z.boolean().optional(),
  collapsed: z.boolean().optional(),
  children: z.array(NavigationEntrySchema),
});

export const NavigationConfigSchema = z
  .strictObject({
    routes: z.array(NavigationGroupSchema),
    /** Whether the sidebar starts folded to its icons. An environment variable gives the words, code a boolean. */
    sidebarCollapsed: z
      .union([z.boolean(), z.enum(['true', 'false']).transform((value) => value === 'true')])
      .default(false),
  })
  .superRefine((config, context) => {
    // The current entry is found by its path: two entries with one path could not be told apart.
    const seen = new Set<string>();
    config.routes.forEach((group, groupIndex) =>
      group.children.forEach((entry, entryIndex) => {
        if (seen.has(entry.path)) {
          context.addIssue({ code: 'custom', message: `the path ${entry.path} is used twice`, path: ['routes', groupIndex, 'children', entryIndex, 'path'] });
        }
        seen.add(entry.path);
      }),
    );
  });

export type NavigationConfig = z.output<typeof NavigationConfigSchema>;
export type NavigationGroup = NavigationConfig['routes'][number];
export type NavigationEntry = NavigationGroup['children'][number];
