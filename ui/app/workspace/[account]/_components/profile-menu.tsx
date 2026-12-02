// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useEffect, useState } from 'react';

import Link from 'next/link';

import { ChevronsUpDown, Home, LogOut, Settings } from 'lucide-react';

import { SubMenuModeToggle } from '~/components/app/mode-toggle';
import { ProfileAvatar } from '~/components/app/profile-avatar';
import { Trans } from '~/components/app/trans';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '~/components/ui/dropdown-menu';
import pathsConfig from '~/config/paths.config';
import { getCurrentUser } from '~/lib/accounts/accounts-client';

import type { WorkspaceUser } from '../_lib/server/load-workspace';

const TRIGGER_CLASSES = [
  'group/trigger fade-in flex items-center gap-3 cursor-pointer text-left',
  'rounded-md border border-dashed p-2 transition-colors',
  'hover:bg-secondary focus:outline-primary',
  'group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:border-0',
  'group-data-[collapsible=icon]:p-0',
].join(' ');

const LINK_CLASSES = 's-full flex cursor-pointer items-center space-x-2';

/** When the frame could not read the person, ask the Control API once from the browser. */
function useSignedInUser(fromFrame: WorkspaceUser | null): WorkspaceUser | null {
  const [fetched, setFetched] = useState<WorkspaceUser | null>(null);

  useEffect(() => {
    if (fromFrame) return;
    let active = true;
    getCurrentUser()
      .then((me) => {
        if (active && me.email) setFetched({ email: me.email, displayName: me.displayName ?? '' });
      })
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, [fromFrame]);

  return fromFrame ?? fetched;
}

/**
 * Shows who is signed in and the menu behind it: signed-in address, home, profile settings,
 * theme and sign out. Sign out is the control plane's logout, posted as a form.
 */
export function ProfileMenu({ user: fromFrame }: { account: string; user: WorkspaceUser | null }) {
  const user = useSignedInUser(fromFrame);
  if (!user) return null;

  const shownName = user.displayName || user.email;

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label="Open your profile menu"
        data-test="account-dropdown-trigger"
        className={TRIGGER_CLASSES}
      >
        <ProfileAvatar
          displayName={shownName}
          className="rounded-md border border-transparent"
          fallbackClassName="rounded-md border"
        />

        <span className="flex flex-1 flex-col min-w-0 group-data-[collapsible=icon]:hidden">
          <span data-test="account-dropdown-display-name" className="text-sm truncate">
            {shownName}
          </span>
          <span data-test="account-dropdown-email" className="text-xs truncate text-muted-foreground">
            {user.email}
          </span>
        </span>

        <ChevronsUpDown
          aria-hidden="true"
          className="h-5 mr-1 text-muted-foreground group-data-[collapsible=icon]:hidden"
        />
      </DropdownMenuTrigger>

      <DropdownMenuContent align="start" side="top" className="xl:min-w-[15rem]!">
        <DropdownMenuItem className="h-10! rounded-none" onSelect={(event) => event.preventDefault()}>
          <div className="flex flex-col justify-start text-left text-xs truncate">
            <div className="text-muted-foreground">
              <Trans i18nKey="common:signedInAs" />
            </div>
            <span className="block truncate">{user.email}</span>
          </div>
        </DropdownMenuItem>

        <DropdownMenuSeparator />

        <DropdownMenuItem asChild>
          <Link href={pathsConfig.app.home} className={LINK_CLASSES}>
            <Home className="h-5" />
            <span>
              <Trans i18nKey="common:routes.home" />
            </span>
          </Link>
        </DropdownMenuItem>

        <DropdownMenuItem asChild>
          <Link
            href={pathsConfig.app.personalAccountSettings}
            data-test="account-dropdown-settings"
            className={LINK_CLASSES}
          >
            <Settings className="h-5" />
            <span>
              <Trans i18nKey="common:routes.profile" />
            </span>
          </Link>
        </DropdownMenuItem>

        <DropdownMenuSeparator />
        <SubMenuModeToggle />
        <DropdownMenuSeparator />

        <form action="/auth/logout" method="post">
          <DropdownMenuItem asChild>
            <button
              type="submit"
              data-test="account-dropdown-sign-out"
              className="flex w-full cursor-pointer items-center space-x-2"
            >
              <LogOut className="h-5" />
              <span>
                <Trans i18nKey="common:signOut" defaults="Sign out" />
              </span>
            </button>
          </DropdownMenuItem>
        </form>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
