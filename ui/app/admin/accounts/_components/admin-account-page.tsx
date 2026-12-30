// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { BadgeX } from "lucide-react";

import { Heading } from "~/components/app/heading";
import { PageBody, PageHeader } from "~/components/app/page";
import { ProfileAvatar } from "~/components/app/profile-avatar";
import { Badge } from "~/components/ui/badge";
import { Button } from "~/components/ui/button";

import type { AdminAccountRow, AdminMemberRow } from "../_lib/admin-account-wire";
import type { AdminAllowance } from "../_lib/admin-usage-wire";
import { AdminDeleteAccountDialog } from "./admin-delete-account-dialog";
import { AdminInviteUsersDialog } from "./admin-invite-users-dialog";
import { AdminMembersTable } from "./admin-members-table";
import { AdminUsageAllowanceCard } from "./admin-usage-allowance-card";

interface AdminAccountPageProps {
  account: AdminAccountRow;
  members: AdminMemberRow[];
  allowance: AdminAllowance | null;
}

// Shows one account and its members. Identity actions belong to the identity provider, and there are no
// subscriptions or registries here, so the page stays limited to the account and who belongs to it.
export function AdminAccountPage({ account, members, allowance }: AdminAccountPageProps) {
  const personal = account.is_personal_account;

  const teamActions = (
    <div className="flex gap-x-2.5">
      <AdminInviteUsersDialog accountId={account.id}>
        <Button size="sm" variant="secondary" data-test="admin-invite-users-button">
          Invite Users
        </Button>
      </AdminInviteUsersDialog>
      <AdminDeleteAccountDialog accountId={account.id} slug={account.slug ?? ""}>
        <Button size="sm" variant="destructive" data-test="admin-delete-account-button">
          <BadgeX className="mr-1 h-4" />
          Delete
        </Button>
      </AdminDeleteAccountDialog>
    </div>
  );

  return (
    <>
      <PageHeader className="border-b" description={account.name}>
        {personal ? null : teamActions}
      </PageHeader>

      <PageBody className="space-y-6 py-4">
        <div className="flex items-center gap-x-4">
          <div className="flex items-center gap-x-2.5">
            <ProfileAvatar displayName={account.name} />
            <span className="text-sm font-semibold capitalize" data-test="admin-account-name">
              {account.name}
            </span>
          </div>
          <Badge variant="outline">{personal ? "Personal Account" : "Team Account"}</Badge>
        </div>

        <section className="flex flex-col gap-y-2.5">
          <Heading level={6}>Usage</Heading>
          <AdminUsageAllowanceCard accountId={account.id} allowance={allowance} />
        </section>

        <section className="flex flex-col gap-y-2.5">
          <Heading level={6}>{personal ? "Memberships" : "Team Members"}</Heading>
          <div className="rounded-lg border p-2">
            <AdminMembersTable members={members} accountId={account.id} editable={!personal} />
          </div>
        </section>
      </PageBody>
    </>
  );
}
