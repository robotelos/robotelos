// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { cache } from "react";

import { controlApi } from "~/lib/control-api";

interface DashboardWire {
  accounts?: number;
  teamAccounts?: number;
}

/** Account counts for the administration home. Proto3 JSON omits zero, so missing means 0. */
export const loadAdminDashboard = cache(async () => {
  const wire = await controlApi<DashboardWire>("/api/v1/admin/dashboard");
  return {
    accounts: wire.accounts ?? 0,
    teamAccounts: wire.teamAccounts ?? 0,
  };
});
