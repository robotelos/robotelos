// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { PageBody, PageHeader } from "~/components/app/page";

import { createI18nServerInstance } from "~/lib/i18n/i18n.server";
import { withI18n } from "~/lib/i18n/with-i18n";

import { AdminDashboard } from "./_components/admin-dashboard";
import { AdminGuard } from "./_components/admin-guard";

async function AdminHome() {
  const { t } = await createI18nServerInstance();
  const heading = t("admin:title");

  return (
    <>
      <PageHeader description={heading} />
      <PageBody>
        <AdminDashboard />
      </PageBody>
    </>
  );
}

export default AdminGuard(withI18n(AdminHome));
