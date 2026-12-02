'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  zodResolver,
} from '@hookform/resolvers/zod';
import {
  User,
} from 'lucide-react';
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
  FormMessage,
} from '~/components/app/form-message';
import {
  Trans,
} from '~/components/app/trans';
import {
  Button,
} from '~/components/ui/button';
import {
  Form,
  FormControl,
  FormField,
  FormItem,
} from '~/components/ui/form';
import {
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from '~/components/ui/input-group';

import {
  type PersonalAccountUpdate,
  useUpdateAccountData,
} from '../hooks/use-update-account';
import {
  AccountDetailsSchema,
} from '../schema/account-details.schema';

type UpdateAccountDetailsFormProps = {
  displayName: string;
  accountId: string;
  onUpdate: (patch: PersonalAccountUpdate) => void;
};

// Edits the display name of the personal account and reports progress with a toast.
export function UpdateAccountDetailsForm({ displayName, accountId, onUpdate }: UpdateAccountDetailsFormProps) {
  const { t } = useTranslation('account');
  const mutation = useUpdateAccountData(accountId);

  const form = useForm({
    resolver: zodResolver(AccountDetailsSchema),
    defaultValues: { displayName },
  });

  const save = ({ displayName: name }: { displayName: string }) => {
    const patch: PersonalAccountUpdate = { name };

    return toast.promise(() => mutation.mutateAsync(patch).then(() => onUpdate(patch)), {
      loading: t('updateProfileLoading'),
      success: t('updateProfileSuccess'),
      error: t('updateProfileError'),
    });
  };

  return (
    <div className="flex flex-col space-y-4">
      <Form {...form}>
        <form
          data-test="update-account-name-form"
          className="flex flex-col space-y-4"
          onSubmit={form.handleSubmit(save)}
        >
          <FormField
            name="displayName"
            render={({ field }) => (
              <FormItem>
                <FormControl>
                  <InputGroup className="dark:bg-background">
                    <InputGroupAddon align="inline-start">
                      <User className="h-4 w-4" />
                    </InputGroupAddon>
                    <InputGroupInput
                      minLength={2}
                      maxLength={100}
                      placeholder={t('name')}
                      data-test="account-display-name"
                      {...field}
                    />
                  </InputGroup>
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />

          <div>
            <Button type="submit" disabled={mutation.isPending}>
              <Trans i18nKey="account:updateProfileSubmitLabel" />
            </Button>
          </div>
        </form>
      </Form>
    </div>
  );
}
