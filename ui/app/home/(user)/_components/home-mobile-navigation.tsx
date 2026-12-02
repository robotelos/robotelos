// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import Link from "next/link";

import { Menu } from "lucide-react";

import { Trans } from "~/components/app/trans";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "~/components/ui/dropdown-menu";
import { personalAccountNavigationConfig } from "~/config/personal-account-navigation.config";

const ROW = "flex min-h-12 w-full items-center space-x-4 py-1";

/** Full-width menu of the personal navigation entries, shown on narrow screens. */
export function HomeMobileNavigation() {
  const links = personalAccountNavigationConfig.routes.flatMap((group) => group.children);

  return (
    <DropdownMenu>
      <DropdownMenuTrigger aria-label="Menu">
        <Menu className="h-9" />
      </DropdownMenuTrigger>

      <DropdownMenuContent sideOffset={10} className="w-screen rounded-none">
        <DropdownMenuGroup>
          {links.map((entry) => (
            <DropdownMenuItem asChild key={entry.path}>
              <Link href={entry.path} className={ROW}>
                {entry.Icon}
                <span>
                  <Trans i18nKey={entry.label} defaults={entry.label} />
                </span>
              </Link>
            </DropdownMenuItem>
          ))}
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
