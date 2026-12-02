// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import { useRouter } from "next/navigation";
import { useState, useTransition } from "react";

import { toast } from "sonner";

import { Alert, AlertDescription, AlertTitle } from "~/components/ui/alert";
import { Button } from "~/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "~/components/ui/dialog";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "~/components/ui/select";

import { updateMemberRoleAction } from "../_lib/server/admin-account-actions";

interface AdminUpdateMemberRoleDialogProps {
  accountId: string;
  userId: string;
  currentRole: string;
  memberName: string;
  roles: string[];
}

/** Lets an administrator pick a different role for one member of a team account. */
export function AdminUpdateMemberRoleDialog({
  accountId,
  userId,
  currentRole,
  memberName,
  roles,
  children,
}: React.PropsWithChildren<AdminUpdateMemberRoleDialogProps>) {
  const router = useRouter();
  const [isOpen, setIsOpen] = useState(false);
  const [chosen, setChosen] = useState(currentRole);
  const [failure, setFailure] = useState<string | null>(null);
  const [saving, startSaving] = useTransition();

  function handleOpenChange(next: boolean) {
    setIsOpen(next);
    if (next) {
      // Each opening starts from the role the member holds now.
      setChosen(currentRole);
      setFailure(null);
    }
  }

  function save() {
    setFailure(null);
    startSaving(async () => {
      try {
        const outcome = await updateMemberRoleAction({ accountId, userId, role: chosen });
        if (!outcome.success) {
          setFailure(outcome.error);
          toast.error("Could not update the role");
          return;
        }
        toast.success("Member role updated");
        setIsOpen(false);
        router.refresh();
      } catch (err) {
        setFailure(err instanceof Error ? err.message : String(err));
        toast.error("Could not update the role");
      }
    });
  }

  return (
    <Dialog open={isOpen} onOpenChange={handleOpenChange}>
      <DialogTrigger asChild>{children}</DialogTrigger>

      <DialogContent data-test="admin-update-member-role-dialog">
        <DialogHeader>
          <DialogTitle>Change role</DialogTitle>
          <DialogDescription>
            Update the team role for <span className="font-medium">{memberName}</span>.
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          <Select value={chosen} onValueChange={setChosen}>
            <SelectTrigger data-test="admin-member-role-select">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {roles.map((role) => (
                <SelectItem key={role} value={role} className="capitalize">
                  {role}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          {failure ? (
            <Alert variant="destructive">
              <AlertTitle>Could not update the role</AlertTitle>
              <AlertDescription>{failure}</AlertDescription>
            </Alert>
          ) : null}
        </div>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => setIsOpen(false)}>
            Cancel
          </Button>
          <Button
            type="button"
            onClick={save}
            disabled={saving || chosen === currentRole}
            data-test="admin-member-role-save"
          >
            {saving ? "Saving..." : "Save"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
