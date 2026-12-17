// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { Page, PageMobileNavigation, PageNavigation } from "~/components/app/page";
import { SidebarProvider } from "~/components/ui/sidebar";
import { Toaster } from "~/components/ui/sonner";

import { AdminSidebar } from "./_components/admin-sidebar";
import { AdminMobileNavigation } from "./_components/mobile-navigation";

export const dynamic = "force-dynamic";

export default function AdminLayout({ children }: React.PropsWithChildren) {
  return (
    <SidebarProvider>
      <Page style="sidebar">
        <PageNavigation>
          <AdminSidebar />
        </PageNavigation>
        <PageMobileNavigation>
          <AdminMobileNavigation />
        </PageMobileNavigation>
        {children}
      </Page>
      <Toaster richColors position="top-center" />
    </SidebarProvider>
  );
}
