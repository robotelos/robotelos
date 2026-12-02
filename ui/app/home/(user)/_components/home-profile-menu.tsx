// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import Link from "next/link";

import { ChevronsUpDown, Home, LogOut, Settings } from "lucide-react";

import { SubMenuModeToggle } from "~/components/app/mode-toggle";
import { ProfileAvatar } from "~/components/app/profile-avatar";
import { Trans } from "~/components/app/trans";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "~/components/ui/dropdown-menu";
import pathsConfig from "~/config/paths.config";

import type { UserWorkspaceUser } from "../_lib/server/load-user-workspace";

const TRIGGER_CLASSES = [
  "group/trigger fade-in focus:outline-primary hover:bg-secondary",
  "flex cursor-pointer items-center gap-3 rounded-md border border-dashed p-2 text-left transition-colors",
  "group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:border-0 group-data-[collapsible=icon]:p-0",
].join(" ");

const MENU_LINK_CLASSES = "s-full flex cursor-pointer items-center space-x-2";

/** Profile menu in the sidebar footer: who is signed in, links to home and profile, theme toggle and sign-out. */
export function HomeProfileMenu({ user }: { user: UserWorkspaceUser }) {
  const shownName = user.displayName || user.email;

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label="Open your profile menu"
        data-test="account-dropdown-trigger"
        className={TRIGGER_CLASSES}
      >
        <ProfileAvatar
          className="rounded-md border border-transparent"
          fallbackClassName="rounded-md border"
          displayName={shownName}
        />

        <span className="flex min-w-0 flex-1 flex-col group-data-[collapsible=icon]:hidden">
          <span data-test="account-dropdown-display-name" className="truncate text-sm">
            {shownName}
          </span>
          <span data-test="account-dropdown-email" className="text-muted-foreground truncate text-xs">
            {user.email}
          </span>
        </span>

        <ChevronsUpDown
          className="text-muted-foreground mr-1 h-5 group-data-[collapsible=icon]:hidden"
          aria-hidden="true"
        />
      </DropdownMenuTrigger>

      <DropdownMenuContent className="xl:min-w-[15rem]!" align="start" side="top">
        <DropdownMenuItem className="h-10! rounded-none" onSelect={(event) => event.preventDefault()}>
          <div className="flex flex-col justify-start truncate text-left text-xs">
            <div className="text-muted-foreground">
              <Trans i18nKey="common:signedInAs" />
            </div>
            <div>
              <span className="block truncate">{user.email}</span>
            </div>
          </div>
        </DropdownMenuItem>

        <DropdownMenuSeparator />

        <DropdownMenuItem asChild>
          <Link className={MENU_LINK_CLASSES} href={pathsConfig.app.home}>
            <Home className="h-5" />
            <span>
              <Trans i18nKey="common:routes.home" />
            </span>
          </Link>
        </DropdownMenuItem>

        <DropdownMenuItem asChild>
          <Link
            className={MENU_LINK_CLASSES}
            data-test="account-dropdown-settings"
            href={pathsConfig.app.personalAccountSettings}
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
