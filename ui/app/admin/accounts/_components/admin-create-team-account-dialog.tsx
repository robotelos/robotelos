// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use client";

import { useRouter } from "next/navigation";
import { useState, useTransition } from "react";

import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";
import { toast } from "sonner";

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

import {
  CreateAdminTeamAccountSchema,
  type CreateAdminTeamAccountSchemaType,
} from "../_lib/schema/admin-account.schema";
import { createAdminTeamAccountAction } from "../_lib/server/admin-account-actions";

/** Dialog that creates a company team for an existing customer admin, then opens the new account. */
export function AdminCreateTeamAccountDialog({ children }: React.PropsWithChildren) {
  const router = useRouter();
  const [isOpen, setIsOpen] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  const [busy, startTransition] = useTransition();

  const form = useForm({
    resolver: zodResolver(CreateAdminTeamAccountSchema),
    defaultValues: { name: "", slug: "", ownerEmail: "" },
    mode: "onChange",
  });

  function submit(values: CreateAdminTeamAccountSchemaType) {
    startTransition(async () => {
      try {
        const outcome = await createAdminTeamAccountAction(values);
        if (!outcome.success) {
          setFailure(outcome.error ?? "Failed to create company team.");
          return;
        }
        toast.success("Company team created successfully");
        form.reset();
        setFailure(null);
        setIsOpen(false);
        router.push("/admin/accounts/" + outcome.account.id);
      } catch (err) {
        setFailure(err instanceof Error ? err.message : "Error");
      }
    });
  }

  return (
    <AlertDialog open={isOpen} onOpenChange={setIsOpen}>
      <AlertDialogTrigger asChild>{children}</AlertDialogTrigger>

      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>
            Create Company Team
          </AlertDialogTitle>
          <AlertDialogDescription>
            Create a team account owned by an existing customer admin user.
          </AlertDialogDescription>
        </AlertDialogHeader>

        <Form {...form}>
          <form
            data-test="admin-create-team-account-form"
            className="flex flex-col space-y-4"
            onSubmit={form.handleSubmit(submit)}
          >
            {failure && (
              <Alert variant="destructive">
                <AlertTitle>Error</AlertTitle>
                <AlertDescription>{failure}</AlertDescription>
              </Alert>
            )}

            <FormField
              name="name"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    Company name
                  </FormLabel>
                  <FormControl>
                    <Input
                      required
                      placeholder="Acme GmbH"
                      data-test="admin-team-name-input"
                      {...field}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              name="slug"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    Slug
                  </FormLabel>
                  <FormControl>
                    <Input placeholder="acme" data-test="admin-team-slug-input" {...field} />
                  </FormControl>
                  <FormDescription>
                    Optional for Latin names. Required for non-Latin names.
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              name="ownerEmail"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    Customer admin email
                  </FormLabel>
                  <FormControl>
                    <Input
                      required
                      type="email"
                      placeholder="admin@example.com"
                      data-test="admin-team-owner-email-input"
                      {...field}
                    />
                  </FormControl>
                  <FormDescription>
                    This user must already exist. Create the user first if needed.
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <AlertDialogFooter>
              <AlertDialogCancel>
                Cancel
              </AlertDialogCancel>
              <Button disabled={busy} type="submit">
                {busy ? "Creating..." : "Create Company Team"}
              </Button>
            </AlertDialogFooter>
          </form>
        </Form>
      </AlertDialogContent>
    </AlertDialog>
  );
}
