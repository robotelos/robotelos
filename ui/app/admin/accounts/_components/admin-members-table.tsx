// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import type { ColumnDef } from "@tanstack/react-table";

import { DataTable } from "~/components/app/data-table";
import { ProfileAvatar } from "~/components/app/profile-avatar";
import { Button } from "~/components/ui/button";
import { formatUtcTimestamp } from "~/lib/format-timestamp";

import type { AdminMemberRow } from "../_lib/admin-account-wire";
import { AdminUpdateMemberRoleDialog } from "./admin-update-member-role-dialog";

// The roles an account member can hold, as the Control API defines them.
const MEMBER_ROLES = ["owner", "maintainer", "developer", "reporter", "operator"];

interface AdminMembersTableProps {
  members: AdminMemberRow[];
  accountId: string;
  editable: boolean;
}

export function AdminMembersTable(props: AdminMembersTableProps) {
  const columns = memberColumns(props.accountId, props.editable);
  return <DataTable data={props.members} columns={columns} />;
}

// Formatted in UTC so the server render and the browser agree and hydration does not fail.
function Created({ value }: { value: string }) {
  return <span className="text-xs">{value ? formatUtcTimestamp(value) : ""}</span>;
}

function memberColumns(accountId: string, editable: boolean): ColumnDef<AdminMemberRow>[] {
  return [
    {
      header: "Name",
      enableSorting: false,
      cell: ({ row }) => (
        <div className="flex items-center space-x-2">
          <div>
            <ProfileAvatar displayName={row.original.name} />
          </div>
          <span>{row.original.name}</span>
        </div>
      ),
    },
    { header: "Email", accessorKey: "email", enableSorting: false },
    {
      header: "Role",
      enableSorting: false,
      cell: ({ row }) => row.original.role,
    },
    {
      header: "Created At",
      accessorKey: "created_at",
      enableSorting: false,
      cell: ({ row }) => <Created value={row.original.created_at} />,
    },
    {
      header: "",
      id: "actions",
      enableSorting: false,
      cell: ({ row }) => {
        const member = row.original;

        if (member.is_primary_owner) {
          return (
            <div className="flex justify-end">
              <span className="text-muted-foreground text-xs">Primary owner</span>
            </div>
          );
        }
        if (!editable) return null;

        return (
          <div className="flex justify-end">
            <AdminUpdateMemberRoleDialog
              accountId={accountId}
              userId={member.user_id}
              currentRole={member.role}
              memberName={member.name}
              roles={MEMBER_ROLES}
            >
              <Button variant="outline" size="sm" data-test="admin-change-role-trigger">
                Change role
              </Button>
            </AdminUpdateMemberRoleDialog>
          </div>
        );
      },
    },
  ];
}
