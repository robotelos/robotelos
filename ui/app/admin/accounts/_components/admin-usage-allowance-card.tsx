// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import { useRouter } from "next/navigation";
import { useState, useTransition } from "react";

import { toast } from "sonner";

import { Badge } from "~/components/ui/badge";
import { Button } from "~/components/ui/button";
import { Input } from "~/components/ui/input";

import { type AdminAllowance, meterStateLabel, parseCredits } from "../_lib/admin-usage-wire";
import { setUsageAllowanceAction, suspendUsageAllowanceAction } from "../_lib/server/admin-account-actions";

interface Props {
  accountId: string;
  /** null when no allowance is set: the account is unlimited. */
  allowance: AdminAllowance | null;
}

/** Sets, lowers and suspends the monthly credits of an account. A change names the version it was made from. */
export function AdminUsageAllowanceCard({ accountId, allowance }: Props) {
  const router = useRouter();
  // An account that is suspended and has no allowance comes back with version 0: that is no allowance, not an allowance of zero.
  const hasAllowance = allowance !== null && allowance.version > 0;
  // A saved allowance the meter does not hold yet, or that a plan refused: the save stands, the label says so.
  const meterLabel = hasAllowance ? meterStateLabel(allowance.meterState) : null;
  const [credits, setCredits] = useState(hasAllowance ? String(allowance.credits) : "");
  const [reason, setReason] = useState("");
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

  const valid = parseCredits(credits) !== null;

  return (
    <div className="space-y-3 rounded-lg border p-4" data-test="admin-usage-allowance">
      <div className="flex items-center gap-x-2">
        <span className="text-sm font-medium">Usage allowance</span>
        {!hasAllowance ? <Badge variant="outline">Unlimited</Badge> : null}
        {allowance?.suspended ? <Badge variant="destructive">Suspended</Badge> : null}
        {meterLabel ? (
          <Badge variant="secondary" data-test="admin-usage-meter-state">
            {meterLabel}
          </Badge>
        ) : null}
      </div>
      {allowance?.suspended ? <p className="text-muted-foreground text-sm">Reason: {allowance.suspendedReason}</p> : null}

      <div className="flex items-end gap-x-2">
        <label className="flex flex-col gap-y-1 text-sm">
          Credits per month
          <Input
            inputMode="numeric"
            value={credits}
            onChange={(e) => setCredits(e.target.value)}
            aria-invalid={credits !== "" && !valid}
            data-test="admin-usage-credits"
          />
        </label>
        <Button
          size="sm"
          disabled={!valid || pending}
          data-test="admin-usage-save"
          onClick={() =>
            run(
              () => setUsageAllowanceAction({ accountId, credits, basedOnVersion: hasAllowance ? allowance.version : 0 }),
              "The allowance was saved.",
            )
          }
        >
          {!hasAllowance ? "Set allowance" : "Save"}
        </Button>
      </div>

      {
        allowance?.suspended ? (
          <Button
            size="sm"
            variant="secondary"
            disabled={pending}
            data-test="admin-usage-resume"
            onClick={() => run(() => suspendUsageAllowanceAction({ accountId, suspended: false, reason: "" }), "The suspension was lifted.")}
          >
            Lift suspension
          </Button>
        ) : (
          <div className="flex items-end gap-x-2">
            <label className="flex flex-col gap-y-1 text-sm">
              Reason
              <Input value={reason} onChange={(e) => setReason(e.target.value)} data-test="admin-usage-reason" />
            </label>
            <Button
              size="sm"
              variant="destructive"
              disabled={reason.trim() === "" || pending}
              data-test="admin-usage-suspend"
              onClick={() => run(() => suspendUsageAllowanceAction({ accountId, suspended: true, reason }), "The allowance was suspended.")}
            >
              Suspend
            </Button>
          </div>
        )
      }
    </div>
  );
}
