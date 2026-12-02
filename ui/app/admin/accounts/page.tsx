// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { PageBody, PageHeader } from "~/components/app/page";
import { Button } from "~/components/ui/button";

import { createI18nServerInstance } from "~/lib/i18n/i18n.server";
import { withI18n } from "~/lib/i18n/with-i18n";

import { AdminGuard } from "../_components/admin-guard";
import { AdminAccountsTable } from "./_components/admin-accounts-table";
import { AdminCreateTeamAccountDialog } from "./_components/admin-create-team-account-dialog";
import { loadAdminAccounts } from "./_lib/server/admin-accounts-api";

const PAGE_SIZE = 10;
const TYPE_FILTERS = ["all", "team", "personal"] as const;

type PageProps = {
  searchParams: Promise<{ page?: string; account_type?: string; query?: string }>;
};

function parsePage(raw: string | undefined): number {
  const digitsOnly = raw !== undefined && /^\d+$/.test(raw);
  const value = digitsOnly ? Number(raw) : 1;
  return Number.isSafeInteger(value) && value >= 1 ? value : 1;
}

export async function generateMetadata() {
  const { t } = await createI18nServerInstance();
  return { title: t("admin:accounts") };
}

async function AdminAccountsList({ searchParams }: PageProps) {
  const [{ t }, search] = await Promise.all([
    createI18nServerInstance(),
    searchParams,
  ]);

  const page = parsePage(search.page);
  const type = TYPE_FILTERS.find((x) => x === search.account_type) ?? "all";
  const query = (search.query ?? "").trim();

  const { data, pageCount } = await loadAdminAccounts({
    page,
    pageSize: PAGE_SIZE,
    type,
    query,
  });

  return (
    <>
      <PageHeader title={t("admin:accounts")}>
        <div className="flex justify-end gap-2">
          <AdminCreateTeamAccountDialog>
            <Button size="sm" variant="secondary" data-test="admin-create-team-account-button">
              Create Company Team
            </Button>
          </AdminCreateTeamAccountDialog>
        </div>
      </PageHeader>
      <PageBody>
        <AdminAccountsTable
          data={data}
          page={page}
          pageSize={PAGE_SIZE}
          pageCount={pageCount}
          filters={{ type, query }}
        />
      </PageBody>
    </>
  );
}

export default AdminGuard(withI18n(AdminAccountsList));
