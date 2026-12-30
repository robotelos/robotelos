// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import { useRouter } from "next/navigation";
import { useTransition } from "react";

import { toast } from "sonner";

import { Badge } from "~/components/ui/badge";
import { Button } from "~/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "~/components/ui/table";

import { archivePlanAction, createPlanVersionAction, publishPlanAction } from "../actions";
import { type PlanGroup, type PlanRow, canArchive, canEdit, canNewVersion, canPublish, formatFee } from "../_lib/plan-wire";
import { PlanFormDialog } from "./plan-form-dialog";

const statusVariant = (s: string) => (s === "active" ? "default" : s === "draft" ? "secondary" : "outline");

export function PlanCatalogManager({ groups }: { groups: PlanGroup[] }) {
  const router = useRouter();
  const [pending, start] = useTransition();

  const run = (work: () => Promise<{ success: boolean; error?: string }>, done: string) =>
    start(async () => {
      const result = await work();
      if (!result.success) {
        toast.error(result.error ?? "The change was refused.");
        return;
      }
      toast.success(done);
      router.refresh();
    });

  return (
    <div className="space-y-4" data-test="plan-catalog">
      <div className="flex justify-end">
        <PlanFormDialog>
          <Button size="sm" data-test="plan-new">
            New plan
          </Button>
        </PlanFormDialog>
      </div>

      {groups.length === 0 ? (
        <p className="text-muted-foreground text-sm" data-test="plan-empty">
          There are no plans yet. Create one; it stays a draft until you publish it.
        </p>
      ) : (
        <div className="rounded-lg border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Plan</TableHead>
                <TableHead>Version</TableHead>
                <TableHead>Status</TableHead>
                <TableHead>Fee per month</TableHead>
                <TableHead className="text-right">Included credits</TableHead>
                <TableHead>Beyond them</TableHead>
                <TableHead />
              </TableRow>
            </TableHeader>
            <TableBody>
              {groups.flatMap((group) =>
                group.versions.map((p: PlanRow) => (
                  <TableRow key={`${p.key}-${p.version}`} data-test={`plan-row-${p.key}-${p.version}`}>
                    <TableCell>
                      <div className="font-medium">{p.name}</div>
                      <div className="text-muted-foreground text-xs">{p.key} · {p.currency}</div>
                    </TableCell>
                    <TableCell>{p.version}</TableCell>
                    <TableCell>
                      <Badge variant={statusVariant(p.status)}>{p.status}</Badge>
                    </TableCell>
                    <TableCell>{formatFee(p.baseFee, p.currency, "en")}</TableCell>
                    <TableCell className="text-right tabular-nums">{p.includedCredits.toLocaleString("en")}</TableCell>
                    <TableCell>{p.creditPrice === "" ? "not priced" : `${formatFee(p.creditPrice, p.currency, "en")} per credit`}</TableCell>
                    <TableCell className="space-x-2 text-right">
                      {canEdit(p) ? (
                        <PlanFormDialog draft={p}>
                          <Button size="sm" variant="secondary" data-test={`plan-edit-${p.key}-${p.version}`}>
                            Edit
                          </Button>
                        </PlanFormDialog>
                      ) : null}
                      {canPublish(p) ? (
                        <Button size="sm" disabled={pending} data-test={`plan-publish-${p.key}-${p.version}`} onClick={() => run(() => publishPlanAction(p.key, p.version), `${p.key} version ${p.version} was published.`)}>
                          Publish
                        </Button>
                      ) : null}
                      {canArchive(p) ? (
                        <Button size="sm" variant="secondary" disabled={pending} data-test={`plan-archive-${p.key}-${p.version}`} onClick={() => run(() => archivePlanAction(p.key, p.version), `${p.key} version ${p.version} was archived.`)}>
                          Archive
                        </Button>
                      ) : null}
                      {p.version === group.latest.version && canNewVersion(group) ? (
                        <Button size="sm" variant="secondary" disabled={pending} data-test={`plan-newversion-${p.key}`} onClick={() => run(() => createPlanVersionAction(p.key), `A new draft of ${p.key} was created.`)}>
                          New version
                        </Button>
                      ) : null}
                    </TableCell>
                  </TableRow>
                )),
              )}
            </TableBody>
          </Table>
        </div>
      )}
    </div>
  );
}
