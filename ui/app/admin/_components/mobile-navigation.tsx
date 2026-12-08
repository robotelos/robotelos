// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import Link from "next/link";

import { Menu } from "lucide-react";

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "~/components/ui/dropdown-menu";

const DESTINATIONS = [
  { href: "/admin", label: "Home" },
  { href: "/admin/accounts", label: "Accounts" },
  { href: "/admin/plans", label: "Plans" },
  { href: "/admin/voice-catalog", label: "Voice catalog" },
  { href: "/admin/mcp-oauth-clients", label: "MCP OAuth clients" },
];

/** Compact admin menu for narrow screens. */
export function AdminMobileNavigation() {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger>
        <Menu className="h-8 w-8" />
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        {DESTINATIONS.map((item) => (
          <DropdownMenuItem key={item.href}>
            <Link href={item.href}>{item.label}</Link>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
