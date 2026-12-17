// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { notFound } from "next/navigation";

import { ControlApiError } from "~/lib/control-api";
import { createI18nServerInstance } from "~/lib/i18n/i18n.server";
import { withI18n } from "~/lib/i18n/with-i18n";

import { AdminGuard } from "../../_components/admin-guard";
import { AdminAccountPage } from "../_components/admin-account-page";
import { loadAdminAccount, loadAdminAllowance } from "../_lib/server/admin-accounts-api";

type RouteProps = { params: Promise<{ id: string }> };

// A missing account is a 404; every other failure propagates.
async function fetchAccountOrNotFound(id: string) {
  try {
    return await loadAdminAccount(id);
  } catch (err) {
    if (err instanceof ControlApiError && err.status === 404) {
      notFound();
    }
    throw err;
  }
}

export async function generateMetadata({ params }: RouteProps) {
  const { id } = await params;
  const [{ t }, loaded] = await Promise.all([
    createI18nServerInstance(),
    fetchAccountOrNotFound(id),
  ]);

  return { title: t("admin:accountTitle", { name: loaded.account.name }) };
}

async function AdminAccountDetail({ params }: RouteProps) {
  const { id } = await params;
  const [loaded, allowance] = await Promise.all([fetchAccountOrNotFound(id), loadAdminAllowance(id)]);

  return (
    <div className="flex flex-col space-y-4">
      <AdminAccountPage account={loaded.account} members={loaded.members} allowance={allowance} />
    </div>
  );
}

export default AdminGuard(withI18n(AdminAccountDetail));
