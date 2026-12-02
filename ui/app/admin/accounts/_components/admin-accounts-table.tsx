// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";

import { zodResolver } from "@hookform/resolvers/zod";
import type { ColumnDef } from "@tanstack/react-table";
import { EllipsisVertical } from "lucide-react";
import { useForm, useWatch } from "react-hook-form";
import { z } from "zod";

import { DataTable } from "~/components/app/data-table";
import { Button } from "~/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from "~/components/ui/dropdown-menu";
import { Form, FormControl, FormField, FormItem } from "~/components/ui/form";
import { Input } from "~/components/ui/input";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from "~/components/ui/select";

import type { AdminAccountRow } from "../_lib/admin-account-wire";
import { AdminDeleteAccountDialog } from "./admin-delete-account-dialog";

const FilterSchema = z.object({
  type: z.enum(["all", "team", "personal"]),
  query: z.string().optional(),
});

type Filter = z.infer<typeof FilterSchema>;

interface AdminAccountsTableProps {
  data: AdminAccountRow[];
  pageCount: number;
  pageSize: number;
  page: number;
  filters: { type: "all" | "team" | "personal"; query: string };
}

/** The accounts of every tenant, with a type selector and a search box that reload the page through the URL. */
export function AdminAccountsTable({
  data,
  pageCount,
  pageSize,
  page,
  filters,
}: AdminAccountsTableProps) {
  return (
    <div className="flex flex-col space-y-4">
      <div className="flex justify-end">
        <AccountFilters initial={filters} />
      </div>
      <div className="rounded-lg border p-2">
        <DataTable
          data={data}
          columns={buildColumns()}
          pageSize={pageSize}
          pageIndex={page - 1}
          pageCount={pageCount}
        />
      </div>
    </div>
  );
}

function AccountFilters({ initial }: { initial: Filter }) {
  const router = useRouter();
  const pathname = usePathname();

  const form = useForm({
    resolver: zodResolver(FilterSchema),
    defaultValues: { type: initial?.type ?? "all", query: initial?.query ?? "" },
    mode: "onChange",
    reValidateMode: "onChange",
  });

  const selectedType = useWatch({ control: form.control, name: "type" });

  function navigate(values: Filter) {
    const search = new URLSearchParams({
      account_type: values.type,
      query: values.query ?? "",
    });
    router.push(pathname + "?" + search.toString());
  }

  function pickType(next: string) {
    form.setValue("type", next as Filter["type"], {
      shouldValidate: true,
      shouldDirty: true,
      shouldTouch: true,
    });
    navigate(form.getValues());
  }

  return (
    <Form {...form}>
      <form className="flex gap-2.5" onSubmit={form.handleSubmit(navigate)}>
        <Select value={selectedType} onValueChange={pickType}>
          <SelectTrigger>
            <SelectValue placeholder="Account Type" />
          </SelectTrigger>
          <SelectContent>
            <SelectGroup>
              <SelectLabel>
                Account Type
              </SelectLabel>
              <SelectItem value="all">
                All accounts
              </SelectItem>
              <SelectItem value="team">
                Team
              </SelectItem>
              <SelectItem value="personal">
                Personal
              </SelectItem>
            </SelectGroup>
          </SelectContent>
        </Select>

        <FormField
          name="query"
          render={({ field }) => (
            <FormItem>
              <FormControl className="w-full min-w-36 md:min-w-80">
                <Input
                  className="w-full"
                  placeholder="Search account..."
                  data-test="admin-accounts-table-filter-input"
                  {...field}
                />
              </FormControl>
            </FormItem>
          )}
        />
      </form>
    </Form>
  );
}

function RowActions({ account }: { account: AdminAccountRow }) {
  return (
    <div className="flex justify-end">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" size="icon">
            <EllipsisVertical className="h-4" />
          </Button>
        </DropdownMenuTrigger>

        <DropdownMenuContent align="end">
          <DropdownMenuGroup>
            <DropdownMenuLabel>
              Actions
            </DropdownMenuLabel>
            <DropdownMenuItem>
              <Link className="h-full w-full" href={"/admin/accounts/" + account.id}>
                View
              </Link>
            </DropdownMenuItem>
            {!account.is_personal_account && (
              <AdminDeleteAccountDialog accountId={account.id} slug={account.slug ?? ""}>
                <DropdownMenuItem onSelect={(event) => event.preventDefault()}>
                  Delete Team Account
                </DropdownMenuItem>
              </AdminDeleteAccountDialog>
            )}
          </DropdownMenuGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}

function buildColumns(): ColumnDef<AdminAccountRow>[] {
  return [
    {
      id: "name",
      header: "Name",
      cell: ({ row }) => (
        <Link
          prefetch={false}
          className="hover:underline"
          href={"/admin/accounts/" + row.original.id}
        >
          {row.original.name}
        </Link>
      ),
    },
    { id: "email", header: "Email", accessorKey: "email" },
    {
      id: "type",
      header: "Type",
      cell: ({ row }) => (row.original.is_personal_account ? "Personal" : "Team"),
    },
    { id: "members", header: "Members", accessorKey: "members" },
    { id: "created_at", header: "Created At", accessorKey: "created_at" },
    {
      id: "actions",
      header: "",
      cell: ({ row }) => <RowActions account={row.original} />,
    },
  ];
}
