// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import { useState, useTransition } from "react";

import { zodResolver } from "@hookform/resolvers/zod";
import { Plus, X } from "lucide-react";
import { useFieldArray, useForm } from "react-hook-form";
import { toast } from "sonner";

import { FormMessage } from "~/components/app/form-message";
import { InvitationLink } from "~/components/team-accounts/invitation-link";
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
import { Form, FormControl, FormField, FormItem, FormLabel } from "~/components/ui/form";
import { Input } from "~/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "~/components/ui/select";

import {
  AdminTeamInvitationsSchema,
  type AdminTeamInvitationsSchemaType,
} from "../_lib/schema/admin-account.schema";
import { createAdminTeamInvitationsAction } from "../_lib/server/admin-account-actions";

const ROLES = ["owner", "maintainer", "developer", "reporter", "operator"] as const;

const MAX_INVITATIONS = 5;

interface IssuedLink {
  email: string;
  link: string;
}

function blankInvitation() {
  return { email: "", role: "developer" };
}

/**
 * Dialog that creates invitations for a team account. Nothing is mailed: each invitation link is shown once so the
 * administrator can hand it to the person.
 */
export function AdminInviteUsersDialog({
  accountId,
  children,
}: React.PropsWithChildren<{ accountId: string }>) {
  const [isOpen, setIsOpen] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  const [issued, setIssued] = useState<IssuedLink[]>([]);
  const [busy, startTransition] = useTransition();

  const form = useForm<AdminTeamInvitationsSchemaType>({
    resolver: zodResolver(AdminTeamInvitationsSchema),
    defaultValues: { accountId, invitations: [blankInvitation()] },
    mode: "onChange",
  });

  const rows = useFieldArray({ control: form.control, name: "invitations" });

  function submit(values: AdminTeamInvitationsSchemaType) {
    startTransition(async () => {
      try {
        const outcome = await createAdminTeamInvitationsAction(values);
        if (!outcome.success) {
          setFailure(outcome.error ?? "Failed to invite users.");
          return;
        }
        toast.success("Invitations created");
        form.reset({ accountId, invitations: [blankInvitation()] });
        setFailure(null);
        const origin = window.location.origin;
        setIssued(
          outcome.invitations.map((item) => ({
            email: item.email,
            link: origin + "/join?token=" + item.token,
          })),
        );
      } catch (err) {
        setFailure(err instanceof Error ? err.message : "Error");
      }
    });
  }

  function close() {
    setIsOpen(false);
    setIssued([]);
  }

  return (
    <Dialog
      open={isOpen}
      onOpenChange={(next) => {
        setIsOpen(next);
        if (!next) setIssued([]);
      }}
    >
      <DialogTrigger asChild>{children}</DialogTrigger>

      <DialogContent>
        <DialogHeader>
          <DialogTitle>Invite Users</DialogTitle>
          <DialogDescription>
            Invite people to this company team account. Each invitation gets a link to hand to the
            person.
          </DialogDescription>
        </DialogHeader>

        {issued.length > 0 && (
          <div className="flex flex-col space-y-4" data-test="admin-invite-links">
            {issued.map((entry) => (
              <InvitationLink key={entry.email} email={entry.email} link={entry.link} />
            ))}
            <DialogFooter>
              <Button type="button" onClick={close}>
                Done
              </Button>
            </DialogFooter>
          </div>
        )}

        <Form {...form}>
          <form
            hidden={issued.length > 0}
            data-test="admin-invite-users-form"
            className="flex flex-col space-y-4"
            onSubmit={form.handleSubmit(submit)}
          >
            {failure && (
              <Alert variant="destructive">
                <AlertTitle>Error</AlertTitle>
                <AlertDescription>{failure}</AlertDescription>
              </Alert>
            )}

            <input type="hidden" {...form.register("accountId")} />

            <div className="flex flex-col space-y-3">
              {rows.fields.map((row, index) => (
                <div key={row.id} className="grid grid-cols-[1fr_160px_auto] gap-2">
                  <FormField
                    name={"invitations." + index + ".email"}
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel className="sr-only">Email</FormLabel>
                        <FormControl>
                          <Input
                            required
                            type="email"
                            placeholder="user@example.com"
                            data-test="admin-invite-email-input"
                            {...field}
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    name={"invitations." + index + ".role"}
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel className="sr-only">Role</FormLabel>
                        <Select value={field.value} onValueChange={field.onChange}>
                          <FormControl>
                            <SelectTrigger>
                              <SelectValue />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent>
                            {ROLES.map((role) => (
                              <SelectItem key={role} value={role}>
                                {role}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    disabled={rows.fields.length === 1}
                    onClick={() => rows.remove(index)}
                  >
                    <X className="h-4 w-4" />
                  </Button>
                </div>
              ))}
            </div>

            <div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={rows.fields.length >= MAX_INVITATIONS}
                onClick={() => rows.append(blankInvitation())}
              >
                <Plus className="mr-2 h-4 w-4" />
                Add User
              </Button>
            </div>

            <DialogFooter>
              <Button disabled={busy} type="submit">
                {busy ? "Inviting..." : "Create Invites"}
              </Button>
            </DialogFooter>
          </form>
        </Form>
      </DialogContent>
    </Dialog>
  );
}
