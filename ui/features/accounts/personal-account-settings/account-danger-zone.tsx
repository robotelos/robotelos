'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  zodResolver,
} from '@hookform/resolvers/zod';
import {
  useRef,
} from 'react';
import {
  useForm,
} from 'react-hook-form';
import {
  useTranslation,
} from 'react-i18next';
import {
  toast,
} from 'sonner';

import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from '~/components/ui/alert-dialog';
import {
  Button,
} from '~/components/ui/button';
import {
  FormMessage,
} from '~/components/app/form-message';
import {
  Form,
  FormControl,
  FormField,
  FormItem,
} from '~/components/ui/form';
import {
  Input,
} from '~/components/ui/input';
import {
  Trans,
} from '~/components/app/trans';

import {
  AccountsApiError,
  deletePersonalAccount,
} from '~/lib/accounts/accounts-client';

import {
  useCurrentUser,
} from '../hooks/use-current-user';

import {
  deletePersonalAccountSchema,
} from '../schema/delete-personal-account.schema';

export function AccountDangerZone() {
  const user = useCurrentUser();

  if (user.isPending || !user.data?.email) {
    return null;
  }

  return <DeleteAccountModal email={user.data.email} />;
}

function deleteAccountErrorMessage(error: unknown, t: (key: string) => string): string {
  if (!(error instanceof AccountsApiError)) {
    return t('deleteAccountErrorHeading');
  }
  if (error.grpcCode === 3) {
    return t('deleteAccountConfirmEmailMismatch');
  }
  if (error.grpcCode === 9) {
    const detail = error.message.toLowerCase();
    if (detail.includes('team')) {
      return t('deleteAccountErrorTeamOwner');
    }
    if (detail.includes('resources') || detail.includes('transfer')) {
      return t('deleteAccountErrorOwnedResources');
    }
    if (detail.includes('identity provider')) {
      return t('deleteAccountErrorIdentityNotConfigured');
    }
  }
  return t('deleteAccountErrorHeading');
}

function DeleteAccountModal({ email }: { email: string }) {
  const logoutFormRef = useRef<HTMLFormElement>(null);
  const { t } = useTranslation('account');
  const schema = deletePersonalAccountSchema(email);
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: { confirmEmail: '' },
    mode: 'onChange',
  });

  const onSubmit = async ({ confirmEmail }: { confirmEmail: string }) => {
    const run = async () => {
      try {
        await deletePersonalAccount(confirmEmail);
        logoutFormRef.current?.requestSubmit();
      } catch (error) {
        throw new Error(deleteAccountErrorMessage(error, t));
      }
    };
    return toast.promise(run, {
      loading: t('deletingAccount'),
      success: t('deleteAccount'),
      error: (error) => (error instanceof Error ? error.message : t('deleteAccountErrorHeading')),
    });
  };

  return (
    <div className="flex flex-col space-y-4">
      <form ref={logoutFormRef} action="/auth/logout" method="post" className="hidden" data-test="delete-account-logout-form">
        <input type="hidden" name="next" value="/auth/sign-in" />
      </form>

      <div className="flex flex-col space-y-1">
        <span className="text-sm font-medium">
          <Trans i18nKey="account:deleteAccount" />
        </span>
        <p className="text-muted-foreground text-sm">
          <Trans i18nKey="account:deleteAccountDescription" />
        </p>
      </div>

      <AlertDialog>
        <AlertDialogTrigger asChild>
          <Button data-test="delete-account-button" variant="destructive">
            <Trans i18nKey="account:deleteAccount" />
          </Button>
        </AlertDialogTrigger>

        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              <Trans i18nKey="account:deleteAccount" />
            </AlertDialogTitle>
          </AlertDialogHeader>

          <Form {...form}>
            <form
              data-test="delete-account-form"
              className="flex flex-col space-y-4"
              onSubmit={form.handleSubmit(onSubmit)}
            >
              <FormField
                name="confirmEmail"
                render={({ field }) => (
                  <FormItem>
                    <label className="text-sm font-medium" htmlFor="confirm-delete-email">
                      <Trans i18nKey="account:deleteAccountConfirmEmailLabel" />
                    </label>
                    <FormControl>
                      <Input
                        id="confirm-delete-email"
                        data-test="confirm-delete-email"
                        autoComplete="off"
                        placeholder={email}
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <AlertDialogFooter>
                <AlertDialogCancel>
                  <Trans i18nKey="common:cancel" />
                </AlertDialogCancel>
                <Button
                  data-test="confirm-delete-account-button"
                  type="submit"
                  variant="destructive"
                  disabled={form.formState.isSubmitting}
                >
                  <Trans i18nKey="account:deleteAccount" />
                </Button>
              </AlertDialogFooter>
            </form>
          </Form>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}