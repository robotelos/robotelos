'use client';

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import {
  zodResolver,
} from '@hookform/resolvers/zod';
import {
  ImageIcon,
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
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from '~/components/ui/input-group';
import {
  Trans,
} from '~/components/app/trans';

import {
  useUpdateAccountData,
  type PersonalAccountUpdate,
} from '../hooks/use-update-account';
import {
  AccountPictureUrlSchema,
} from '../schema/account-picture-url.schema';

export function UpdateAccountImageForm({
  pictureUrl,
  accountId,
  onUpdate,
}: {
  pictureUrl: string | null;
  accountId: string;
  onUpdate: (patch: PersonalAccountUpdate) => void;
}) {
  const updateAccountMutation = useUpdateAccountData(accountId);
  const { t } = useTranslation('account');

  const form = useForm({
    resolver: zodResolver(AccountPictureUrlSchema),
    defaultValues: {
      pictureUrl: pictureUrl ?? '',
    },
  });

  const onSubmit = ({ pictureUrl: nextUrl }: { pictureUrl: string }) => {
    const data: PersonalAccountUpdate = { picture_url: nextUrl };

    const save = () => updateAccountMutation.mutateAsync(data).then(() => onUpdate(data));

    return toast.promise(save, {
      success: t('updateProfileSuccess'),
      error: t('updateProfileError'),
      loading: t('updateProfileLoading'),
    });
  };

  return (
    <Form {...form}>
      <form
        data-test="update-account-picture-form"
        className="flex flex-col space-y-4"
        onSubmit={form.handleSubmit(onSubmit)}
      >
        <FormField
          name="pictureUrl"
          render={({ field }) => (
            <FormItem>
              <FormControl>
                <InputGroup className="dark:bg-background w-full">
                  <InputGroupAddon align="inline-start">
                    <ImageIcon className="h-4 w-4" />
                  </InputGroupAddon>

                  <InputGroupInput
                    data-test="account-picture-url"
                    placeholder="https://"
                    maxLength={1000}
                    {...field}
                  />
                </InputGroup>
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />

        <div>
          <Button type="submit" disabled={updateAccountMutation.isPending}>
            <Trans i18nKey="account:updateProfileSubmitLabel" />
          </Button>
        </div>
      </form>
    </Form>
  );
}