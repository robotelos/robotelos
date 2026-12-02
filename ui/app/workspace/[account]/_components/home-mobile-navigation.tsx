'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import Link from 'next/link';

import { Menu } from 'lucide-react';

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '~/components/ui/dropdown-menu';
import { Trans } from '~/components/app/trans';

import { getWorkspaceNavigationConfig } from '~/config/navigation.config';

/** The navigation of a phone: the same entries as the sidebar, each with its one-line description, since nobody hovers (#1856). */
export function HomeMobileNavigation({ account }: { account: string }) {
  const entries = getWorkspaceNavigationConfig(account).routes.flatMap((route) => ('children' in route ? route.children : []));
  return (
    <DropdownMenu>
      <DropdownMenuTrigger aria-label="Menu">
        <Menu className={'h-9'} />
      </DropdownMenuTrigger>
      <DropdownMenuContent sideOffset={10} className={'w-screen rounded-none'}>
        <DropdownMenuGroup>
          {entries.map((entry) => (
            <DropdownMenuItem asChild key={entry.path}>
              <Link href={entry.path} className={'flex min-h-12 w-full items-center space-x-4 py-1'}>
                {entry.Icon}
                <span className="flex flex-col">
                  <span><Trans i18nKey={entry.label} defaults={entry.label} /></span>
                  {entry.description ? (
                    <span className="text-xs text-muted-foreground"><Trans i18nKey={entry.description} defaults={entry.description} /></span>
                  ) : null}
                </span>
              </Link>
            </DropdownMenuItem>
          ))}
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
