// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { AppLogo } from "~/components/app-logo";
import { SidebarNavigation } from "~/components/app/sidebar-navigation";
import { Sidebar, SidebarContent, SidebarFooter, SidebarHeader } from "~/components/ui/sidebar";
import pathsConfig from "~/config/paths.config";
import { personalAccountNavigationConfig } from "~/config/personal-account-navigation.config";

import type { UserWorkspace } from "../_lib/server/load-user-workspace";
import { HomeProfileMenu } from "./home-profile-menu";

/** Sidebar of the personal area: logo, the navigation entries and the profile menu. */
export function HomeSidebar({ workspace }: { workspace: UserWorkspace }) {
  return (
    <Sidebar collapsible="icon">
      <SidebarHeader className="h-16 justify-center group-data-[collapsible=icon]:items-center group-data-[collapsible=icon]:px-0">
        <AppLogo
          label="ROBOTELOS"
          href={pathsConfig.app.home}
          className="gap-2 px-2 group-data-[collapsible=icon]:px-0 [&_.appLogoMark]:size-8"
          textClassName="group-data-[collapsible=icon]:hidden"
        />
      </SidebarHeader>

      <SidebarContent>
        <SidebarNavigation config={personalAccountNavigationConfig} />
      </SidebarContent>

      <SidebarFooter>
        <HomeProfileMenu user={workspace.user} />
      </SidebarFooter>
    </Sidebar>
  );
}
