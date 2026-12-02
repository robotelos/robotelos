// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import { useState, useTransition } from "react";

import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";

import { FormMessage } from "~/components/app/form-message";
import { Alert, AlertDescription, AlertTitle } from "~/components/ui/alert";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "~/components/ui/alert-dialog";
import { Button } from "~/components/ui/button";
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
} from "~/components/ui/form";
import { Input } from "~/components/ui/input";

import { DeleteAccountSchema } from "../_lib/schema/admin-account.schema";
import { deleteAccountAction } from "../_lib/server/admin-account-actions";

type DeleteValues = { accountId: string; slug: string; confirmation: string };

interface AdminDeleteAccountDialogProps {
  accountId: string;
  slug: string;
}

/** Asks the administrator to type CONFIRM before the account is deleted. */
export function AdminDeleteAccountDialog({
  accountId,
  slug,
  children,
}: React.PropsWithChildren<AdminDeleteAccountDialogProps>) {
  const [busy, startTransition] = useTransition();
  const [problem, setProblem] = useState<string | null>(null);

  const form = useForm({
    resolver: zodResolver(DeleteAccountSchema),
    defaultValues: { accountId, slug, confirmation: "" },
  });

  function remove(values: DeleteValues) {
    startTransition(async () => {
      try {
        const outcome = await deleteAccountAction(values);
        setProblem(outcome && !outcome.success ? outcome.error : null);
      } catch (err) {
        // On success the action redirects by throwing, which Next.js handles itself.
        if (err instanceof Error && err.message === "NEXT_REDIRECT") return;
        setProblem("There was an error deleting the account.");
      }
    });
  }

  return (
    <AlertDialog>
      <AlertDialogTrigger asChild>{children}</AlertDialogTrigger>

      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>
            Delete Account
          </AlertDialogTitle>
          <AlertDialogDescription>
            Are you sure you want to delete this account? An account that still owns resources
            (agents, prompts, skills, models, MCP servers and so on) is not deleted: the dialog
            lists what it owns, and those are deleted first.
          </AlertDialogDescription>
        </AlertDialogHeader>

        <Form {...form}>
          <form
            data-form="admin-delete-account-form"
            className="flex flex-col space-y-8"
            onSubmit={form.handleSubmit(remove)}
          >
            {problem ? (
              <Alert variant="destructive">
                <AlertTitle>Error</AlertTitle>
                <AlertDescription data-test="admin-delete-account-error">{problem}</AlertDescription>
              </Alert>
            ) : null}

            <FormField
              name="confirmation"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    Type <b>CONFIRM</b> to confirm
                  </FormLabel>
                  <FormControl>
                    <Input
                      pattern="CONFIRM"
                      required
                      placeholder="Type CONFIRM to confirm"
                      {...field}
                    />
                  </FormControl>
                  <FormDescription>
                    Are you sure you want to do this? This action cannot be undone.
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <AlertDialogFooter>
              <AlertDialogCancel>
                Cancel
              </AlertDialogCancel>
              <Button disabled={busy} type="submit" variant="destructive">
                {busy ? "Deleting..." : "Delete"}
              </Button>
            </AlertDialogFooter>
          </form>
        </Form>
      </AlertDialogContent>
    </AlertDialog>
  );
}
