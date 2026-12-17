// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";

import { AudioLines, KeyRound, ReceiptText, LayoutDashboard, Users, type LucideIcon } from "lucide-react";

import { AppLogo } from "~/components/app-logo";
import {
  Sidebar,
  SidebarContent,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
} from "~/components/ui/sidebar";

interface Destination {
  href: string;
  label: string;
  Icon: LucideIcon;
  exact?: boolean;
}

// Only routes that the Go control plane backs; the others are left out instead of showing dead links.
const DESTINATIONS: Destination[] = [
  { href: "/admin", label: "Dashboard", Icon: LayoutDashboard, exact: true },
  { href: "/admin/accounts", label: "Accounts", Icon: Users },
  { href: "/admin/plans", label: "Plans", Icon: ReceiptText },
  { href: "/admin/voice-catalog", label: "Voice catalog", Icon: AudioLines },
  { href: "/admin/mcp-oauth-clients", label: "MCP OAuth clients", Icon: KeyRound },
];

export function AdminSidebar() {
  const pathname = usePathname();

  return (
    <Sidebar collapsible="icon">
      <SidebarHeader className="m-2 group-data-[collapsible=icon]:m-0 group-data-[collapsible=icon]:items-center group-data-[collapsible=icon]:p-2">
        <AppLogo
          href="/admin"
          className="max-w-full"
          textClassName="group-data-[collapsible=icon]:hidden"
        />
      </SidebarHeader>

      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupLabel>Platform admin</SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu>
              {DESTINATIONS.map(({ href, label, Icon, exact }) => (
                <SidebarMenuButton
                  key={href}
                  asChild
                  isActive={exact ? pathname === href : pathname.includes(href)}
                >
                  <Link className="flex size-full gap-2.5" href={href}>
                    <Icon className="h-4" />
                    <span>{label}</span>
                  </Link>
                </SidebarMenuButton>
              ))}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>
    </Sidebar>
  );
}
