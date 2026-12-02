// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { SidebarNavigation } from '~/components/app/sidebar-navigation';
import { Sidebar, SidebarContent, SidebarFooter, SidebarHeader } from '~/components/ui/sidebar';

import { AppLogo } from '~/components/app-logo';
import { getWorkspaceNavigationConfig } from '~/config/navigation.config';
import { createWorkspaceAccountPath, default as pathsConfig } from '~/config/paths.config';

import type { WorkspaceUser } from '../_lib/server/load-workspace';
import { ProfileMenu } from './profile-menu';

// The sidebar of the workspace frame, without a Getting-started widget and without the profile dropdown
// of Supabase, neither of which has a Go counterpart yet.
export function HomeSidebar(props: { account: string; user: WorkspaceUser | null }) {
  const config = getWorkspaceNavigationConfig(props.account);
  return (
    <Sidebar collapsible={'icon'}>
      <SidebarHeader className={'h-14 justify-center group-data-[collapsible=icon]:items-center group-data-[collapsible=icon]:px-0'}>
        {/* The logo, as Wonderful's (#1867): the workspace is switched in the path above the page, so it is not chosen twice. */}
        <AppLogo
          href={createWorkspaceAccountPath(pathsConfig.app.workspaceAgents, props.account)}
          className="gap-2 px-2 group-data-[collapsible=icon]:px-0 [&_.appLogoMark]:size-8"
          textClassName="group-data-[collapsible=icon]:hidden"
          // Folded, the wordmark is hidden; the link keeps its name.
          label="ROBOTELOS"
        />
      </SidebarHeader>
      <SidebarContent>
        <SidebarNavigation config={config} />
      </SidebarContent>
      <SidebarFooter><ProfileMenu account={props.account} user={props.user} /></SidebarFooter>
    </Sidebar>
  );
}
