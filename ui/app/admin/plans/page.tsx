// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { PageBody, PageHeader } from "~/components/app/page";

import { withI18n } from "~/lib/i18n/with-i18n";

import { AdminGuard } from "../_components/admin-guard";
import { PlanCatalogManager } from "./_components/plan-catalog-manager";
import { loadPlans } from "./_lib/server/plans-api";

export const metadata = { title: "Plans" };

async function PlansAdminPage() {
  const groups = await loadPlans();

  return (
    <>
      <PageHeader
        title="Plans"
        description="The plans accounts can subscribe to. A draft is edited and published; a published version is never edited, a change is a new version."
      />
      <PageBody>
        <PlanCatalogManager groups={groups} />
      </PageBody>
    </>
  );
}

export default AdminGuard(withI18n(PlansAdminPage));
