// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { cookies } from "next/headers";

import { AppLogo } from "~/components/app-logo";
import { sidebarStartsOpen } from "~/components/app/navigation-state";
import { Page, PageMobileNavigation, PageNavigation } from "~/components/app/page";
import { RootProviders } from "~/components/root-providers";
import { SidebarProvider } from "~/components/ui/sidebar";
import { Toaster } from "~/components/ui/sonner";
import pathsConfig from "~/config/paths.config";
import { personalAccountNavigationConfig } from "~/config/personal-account-navigation.config";
import { createI18nServerInstance } from "~/lib/i18n/i18n.server";
import { withI18n } from "~/lib/i18n/with-i18n";
import { getRootTheme } from "~/lib/root-theme";

import { HomeMobileNavigation } from "./_components/home-mobile-navigation";
import { HomeSidebar } from "./_components/home-sidebar";
import { loadUserWorkspace } from "./_lib/server/load-user-workspace";

// Frame of the signed-in personal area: sidebar on wide screens, a logo bar with a menu on narrow ones.
async function PersonalAreaLayout({ children }: { children: React.ReactNode }) {
  const [i18n, workspace, jar, theme] = await Promise.all([
    createI18nServerInstance(),
    loadUserWorkspace(),
    cookies(),
    getRootTheme(),
  ]);

  const defaultOpen = sidebarStartsOpen(
    jar.get("sidebar_state")?.value,
    personalAccountNavigationConfig.sidebarCollapsed,
  );

  return (
    <RootProviders lang={i18n.language} theme={theme}>
      <div className="h-full w-full">
        <SidebarProvider defaultOpen={defaultOpen}>
          <Page style="sidebar">
            <PageNavigation>
              <HomeSidebar workspace={workspace} />
            </PageNavigation>

            <PageMobileNavigation className="flex items-center justify-between">
              <AppLogo href={pathsConfig.app.home} label="ROBOTELOS" />
              <HomeMobileNavigation />
            </PageMobileNavigation>

            <div className="bg-background flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto px-4 lg:px-0">
              {children}
            </div>
          </Page>
        </SidebarProvider>
      </div>
      <Toaster richColors position="top-center" />
    </RootProviders>
  );
}

export default withI18n(PersonalAreaLayout);
