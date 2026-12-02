// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

// Router and translation hooks.
import { useParams } from 'next/navigation';

// Labels come from the common namespace.
import { useTranslation } from 'react-i18next';

// Route configuration and href resolution.
import pathsConfig from '~/config/paths.config';

import { resolveRouteHref } from '~/lib/utils/resolve-route-href';

// The shared path bar and the crumb model it draws.
import { PathText, PathBar, PathCurrent, PathLink } from './path-bar/path-bar';
import { type PathItem, pathCrumbsOf } from './path-bar/path-crumbs';

type RouteParams = Record<string, string | string[]>;

/**
 * The path of a page as the page describes it, drawn by the shared path bar.
 * The bar starts at the workspace home, like the path of an agent page.
 */
export function PageBreadcrumbItems({ items }: { items: PathItem[] }) {
  const params = useParams<RouteParams>();
  const { t } = useTranslation('common');

  // Pages pass either a `[account]` placeholder or the slug itself, so every
  // href is resolved against the current route parameters first.
  const resolved = items.map((item) =>
    item.href ? { ...item, href: resolveRouteHref(item.href, params) } : item,
  );
  const crumbs = pathCrumbsOf(resolved, {
    homeHref: resolveRouteHref(pathsConfig.app.workspaceHome, params),
  });

  return (
    <PathBar label={t('common:path.label')}>
      {crumbs.map((crumb, i) => {
        switch (crumb.kind) {
          case 'link':
            return (
              <PathLink key={i} href={crumb.href}>
                {crumb.label}
              </PathLink>
            );
          case 'text':
            return <PathText key={i}>{crumb.label}</PathText>;
          default:
            return <PathCurrent key={i}>{crumb.label}</PathCurrent>;
        }
      })}
    </PathBar>
  );
}
