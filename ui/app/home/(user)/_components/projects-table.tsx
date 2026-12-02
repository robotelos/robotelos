// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";

import type { ColumnDef } from "@tanstack/react-table";
import { ExternalLink } from "lucide-react";

import { DataTable } from "~/components/app/data-table";
import { Avatar, AvatarFallback } from "~/components/ui/avatar";
import { Badge } from "~/components/ui/badge";
import { Button } from "~/components/ui/button";
import { workspaceHomePath, type ApiAccount } from "~/lib/accounts/accounts-wire";

type BadgeVariant = "default" | "secondary" | "outline" | "destructive";

const ROLE_BADGE: Record<string, BadgeVariant> = {
  owner: "default",
  maintainer: "secondary",
  developer: "secondary",
  reporter: "outline",
  operator: "outline",
};

type OpenProject = (project: ApiAccount) => void;

function projectColumns(open: OpenProject): ColumnDef<ApiAccount>[] {
  return [
    {
      header: "Name",
      accessorKey: "name",
      cell: ({ row }) => {
        const project = row.original;
        const initial = (project.name ?? "?").charAt(0).toUpperCase();

        return (
          <div className="flex cursor-pointer items-center gap-3" onDoubleClick={() => open(project)}>
            <Avatar className="h-7 w-7">
              <AvatarFallback className="text-xs">{initial}</AvatarFallback>
            </Avatar>
            <Link href={workspaceHomePath(project.id)} className="font-medium hover:underline">
              {project.name}
            </Link>
          </div>
        );
      },
    },
    {
      header: "Role",
      accessorKey: "accountRole",
      cell: ({ row }) => {
        const role = row.original.accountRole ?? "";

        return (
          <div className="cursor-pointer" onDoubleClick={() => open(row.original)}>
            <Badge variant={ROLE_BADGE[role] ?? "outline"} className="capitalize">
              {role || "-"}
            </Badge>
          </div>
        );
      },
    },
    {
      header: "",
      id: "actions",
      cell: ({ row }) => (
        <div className="flex justify-end">
          <Button variant="ghost" size="icon" asChild>
            <Link href={workspaceHomePath(row.original.id)}>
              <ExternalLink className="h-4 w-4" />
            </Link>
          </Button>
        </div>
      ),
    },
  ];
}

interface ProjectsTableProps {
  data: ApiAccount[];
  page: number;
  pageSize: number;
  pageCount: number;
}

/** The projects of the signed-in person. A double click on a row opens the project. */
export function ProjectsTable({ data, page, pageSize, pageCount }: ProjectsTableProps) {
  const router = useRouter();

  return (
    <DataTable
      data={data}
      columns={projectColumns((project) => router.push(workspaceHomePath(project.id)))}
      pageIndex={page - 1}
      pageSize={pageSize}
      pageCount={pageCount}
      tableProps={{ "data-test": "projects-table" }}
    />
  );
}
