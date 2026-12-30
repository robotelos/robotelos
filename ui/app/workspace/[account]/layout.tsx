// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { sidebarStartsOpen } from '~/components/app/navigation-state';
import type { ReactNode } from 'react';
import { Page, PageMobileNavigation, PageNavigation } from '~/components/app/page';
import { cookies } from 'next/headers';
import { PageTopBar, PageTopBarProvider } from '~/components/app/page-top-bar';
import { AppLogo } from '~/components/app-logo';
import { PathBar } from '~/components/path-bar/path-bar';
import { RootProviders } from '~/components/root-providers';
import { SidebarProvider } from '~/components/ui/sidebar';
import { createI18nServerInstance } from '~/lib/i18n/i18n.server';
import { Toaster } from '~/components/ui/sonner';
import { getRootTheme } from '~/lib/root-theme';
import { getWorkspaceNavigationConfig } from '~/config/navigation.config';
import { HomeMobileNavigation } from './_components/home-mobile-navigation';
import { WorkspaceAreaFrame } from './_components/workspace-area-frame';
import { HomeSidebar } from './_components/home-sidebar';
import { WorkspacePathRoot } from './_components/workspace-path-root';
import { loadWorkspace } from './_lib/server/load-workspace';
import { buildWorkspaceAreas } from './_lib/workspace-areas';

// Frame around every workspace page: sidebar, mobile menu and the top bar with the path
// from the workspace down. Capabilities, notifications, help and chat are not part of it yet.
// The workspace pages use Tailwind and the shadcn components; the stylesheet is imported
// here so older pages of the application keep their own styles.
export default async function WorkspaceLayout({
  children,
  params,
}: {
  children: ReactNode;
  params: Promise<{ account: string }>;
}) {
  const { account } = await params;
  const [i18n, workspace, jar, theme] = await Promise.all([
    createI18nServerInstance(),
    loadWorkspace(account),
    cookies(),
    getRootTheme(),
  ]);

  const areas = Object.values(buildWorkspaceAreas(account, workspace.current?.permissions ?? []));
  // The sidebar reopens in the state the person left it, stored in the sidebar_state cookie.
  const defaultOpen = sidebarStartsOpen(
    jar.get('sidebar_state')?.value,
    getWorkspaceNavigationConfig(account).sidebarCollapsed,
  );
  const searchLabels = {
    label: i18n.t('common:sectionMenu.search'),
    noMatches: i18n.t('common:sectionMenu.noMatches'),
  };

  return (
    <RootProviders lang={i18n.language} theme={theme}>
      <div className="size-full">
        <SidebarProvider defaultOpen={defaultOpen}>
          <Page style="sidebar">
            <PageNavigation>
              <HomeSidebar account={account} user={workspace.user} />
            </PageNavigation>

            <PageMobileNavigation className="flex items-center justify-between">
              <AppLogo />
              <HomeMobileNavigation account={account} />
            </PageMobileNavigation>

            <WorkspacePathRoot accounts={workspace.accounts} current={workspace.current}>
              <PageTopBarProvider>
                <PageTopBar path={<PathBar label={i18n.t('common:path.label')}>{null}</PathBar>} />
                <div className="flex flex-1 flex-col min-h-0 overflow-y-auto">
                  <WorkspaceAreaFrame areas={areas} search={searchLabels}>
                    <div className="flex flex-col gap-4 p-6 mx-auto w-full max-w-7xl">{children}</div>
                  </WorkspaceAreaFrame>
                </div>
              </PageTopBarProvider>
            </WorkspacePathRoot>
          </Page>
        </SidebarProvider>
      </div>
      <Toaster richColors position="top-center" />
    </RootProviders>
  );
}
