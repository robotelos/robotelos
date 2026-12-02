// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "~/components/ui/card";

import { loadAdminDashboard } from "../_lib/server/load-admin-dashboard";

type Stat = { id: string; title: string; hint: string; value: number };

function StatCard({ id, title, hint, value }: Stat) {
  return (
    <Card data-test={id}>
      <CardHeader>
        <CardTitle>{title}</CardTitle>
        <CardDescription>{hint}</CardDescription>
      </CardHeader>
      <CardContent>
        <p className="text-3xl font-bold">{value}</p>
      </CardContent>
    </Card>
  );
}

/** Account counts shown on the administration home. */
export async function AdminDashboard() {
  const counts = await loadAdminDashboard();

  const stats: Stat[] = [
    {
      id: "admin-dashboard-stat-users",
      title: "Users",
      hint: "The number of personal accounts that have been created.",
      value: counts.accounts,
    },
    {
      id: "admin-dashboard-stat-team-accounts",
      title: "Team Accounts",
      hint: "The number of team accounts that have been created.",
      value: counts.teamAccounts,
    },
  ];

  return (
    <div
      data-test="admin-dashboard"
      className="grid grid-cols-1 gap-4 lg:grid-cols-3 md:grid-cols-2 xl:grid-cols-4"
    >
      {stats.map((stat) => (
        <StatCard key={stat.id} {...stat} />
      ))}
    </div>
  );
}
