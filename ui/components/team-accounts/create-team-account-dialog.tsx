'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  useState,
  useTransition,
} from 'react';

import {
  useRouter,
} from 'next/navigation';

import {
  zodResolver,
} from '@hookform/resolvers/zod';
import {
  useForm,
} from 'react-hook-form';

import {
  FormMessage,
} from '~/components/app/form-message';
import {
  Trans,
} from '~/components/app/trans';
import {
  Alert,
  AlertDescription,
  AlertTitle,
} from '~/components/ui/alert';
import {
  Button,
} from '~/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '~/components/ui/dialog';
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
} from '~/components/ui/form';
import {
  Input,
} from '~/components/ui/input';
import {
  createAccount,
  setActiveAccount,
} from '~/lib/accounts/accounts-client';
import {
  workspaceHomePath,
} from '~/lib/accounts/accounts-wire';
import {
  AUDIENCES,
  CreateTeamSchema,
} from '~/lib/accounts/create-team.schema';

type CreateTeamAccountDialogProps = React.PropsWithChildren<{
  isOpen: boolean;
  setIsOpen: (isOpen: boolean) => void;
}>;

// Asks for a name, calls CreateAccount on the Control API, makes the new project the active one and
// opens it. The Control API derives the slug from the name.
export function CreateTeamAccountDialog({ isOpen, setIsOpen }: CreateTeamAccountDialogProps) {
  const keepOpen = (event: Event) => event.preventDefault();

  return (
    <Dialog open={isOpen} onOpenChange={setIsOpen}>
      <DialogContent onEscapeKeyDown={keepOpen} onInteractOutside={keepOpen}>
        <DialogHeader>
          <DialogTitle>
            <Trans i18nKey="teams:createTeamModalHeading" />
          </DialogTitle>
          <DialogDescription>
            <Trans i18nKey="teams:createTeamModalDescription" />
          </DialogDescription>
        </DialogHeader>

        <NewTeamForm onClose={() => setIsOpen(false)} />
      </DialogContent>
    </Dialog>
  );
}

function NewTeamForm({ onClose }: { onClose: () => void }) {
  const router = useRouter();
  const [pending, startTransition] = useTransition();
  const [failure, setFailure] = useState<{ message?: string } | null>(null);

  const form = useForm({
    resolver: zodResolver(CreateTeamSchema),
    defaultValues: { name: '', audience: 'members' as const },
  });

  const submit = form.handleSubmit(({ name, audience }) => {
    setFailure(null);
    startTransition(async () => {
      try {
        const account = await createAccount(name.trim(), audience);
        // Becoming the active project is best effort: the project exists either way and can be
        // opened by its address.
        await setActiveAccount(account.id).catch(() => undefined);
        onClose();
        router.push(workspaceHomePath(account.id));
      } catch (e) {
        setFailure({ message: e instanceof Error && e.message ? e.message : undefined });
      }
    });
  });

  return (
    <Form {...form}>
      <form data-test="create-team-form" onSubmit={submit}>
        <div className="flex flex-col space-y-4">
          {failure && <CreateTeamFailure message={failure.message} />}

          <FormField
            name="name"
            render={({ field }) => (
              <FormItem>
                <FormLabel>
                  <Trans i18nKey="teams:teamNameLabel" />
                </FormLabel>
                <FormControl>
                  <Input
                    required
                    minLength={2}
                    maxLength={50}
                    placeholder={''}
                    data-test="team-name-input"
                    {...field}
                  />
                </FormControl>
                <FormDescription>
                  <Trans i18nKey="teams:teamNameDescription" />
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />

          <FormField
            name="audience"
            render={({ field }) => (
              <FormItem>
                <FormLabel>
                  <Trans i18nKey="teams:audienceLabel" />
                </FormLabel>
                <div role="radiogroup" aria-label="audience" className="flex flex-col space-y-2">
                  {AUDIENCES.map((value) => (
                    <label key={value} className="flex items-start space-x-2 text-sm">
                      <input
                        type="radio"
                        name="audience"
                        value={value}
                        checked={field.value === value}
                        onChange={() => field.onChange(value)}
                        data-test={`audience-${value}`}
                        className="mt-1"
                      />
                      <span>
                        <span className="font-medium">
                          <Trans i18nKey={value === 'members' ? 'teams:audienceMembers' : 'teams:audienceCustomers'} />
                        </span>
                        <span className="text-muted-foreground block">
                          <Trans i18nKey={value === 'members' ? 'teams:audienceMembersHint' : 'teams:audienceCustomersHint'} />
                        </span>
                      </span>
                    </label>
                  ))}
                </div>
                <FormDescription>
                  <Trans i18nKey="teams:audienceDescription" />
                </FormDescription>
              </FormItem>
            )}
          />

          <div className="flex justify-end space-x-2">
            <Button type="button" variant="outline" disabled={pending} onClick={onClose}>
              <Trans i18nKey="common:cancel" />
            </Button>
            <Button disabled={pending} data-test="confirm-create-team-button">
              <Trans i18nKey={pending ? 'teams:creatingTeam' : 'teams:createTeamSubmitLabel'} />
            </Button>
          </div>
        </div>
      </form>
    </Form>
  );
}

function CreateTeamFailure({ message }: { message?: string }) {
  return (
    <Alert variant="destructive">
      <AlertTitle>
        <Trans i18nKey="teams:createTeamErrorHeading" />
      </AlertTitle>
      <AlertDescription>
        <Trans i18nKey={message ?? 'teams:createTeamErrorMessage'} defaults={message} />
      </AlertDescription>
    </Alert>
  );
}
