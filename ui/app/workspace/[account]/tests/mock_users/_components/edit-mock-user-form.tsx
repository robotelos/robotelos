'use client';

import { useEffect, useTransition } from 'react';

import { useParams, useRouter } from 'next/navigation';

import { zodResolver } from '@hookform/resolvers/zod';
import type { Resolver } from 'react-hook-form';
import { useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';

import { Button } from '~/components/ui/button';
import { Card } from '~/components/ui/card';
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
} from '~/components/ui/form';
import { FormMessage } from '~/components/app/form-message';
import { Input } from '~/components/ui/input';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '~/components/ui/select';
import { toast } from 'sonner';
import { Textarea } from '~/components/ui/textarea';

import { createWorkspaceAccountPath } from '~/config/paths.config';

import {
  type WriteMockUserUpdate,
  WriteMockUserUpdateSchema,
} from '../_lib/schema/write-mock-user.schema';
import { updateMockUserAction } from '../_lib/server/actions/update-mock-user-action';
import type { MockUserRow } from '../_lib/mock-user-wire';

type MockUser = MockUserRow;

interface EditMockUserFormProps {
  mockUser: MockUser;
}

export function EditMockUserForm({ mockUser }: EditMockUserFormProps) {
  const { t } = useTranslation('mock_users');
  const router = useRouter();
  const params = useParams<{ account: string }>();
  const [isPending, startTransition] = useTransition();
  const mockUsersPath = createWorkspaceAccountPath(
    '/workspace/[account]/tests/mock_users',
    params.account,
  );

  const form = useForm<WriteMockUserUpdate>({
    resolver: zodResolver(
      WriteMockUserUpdateSchema,
    ) as Resolver<WriteMockUserUpdate>,
    defaultValues: {
      name: mockUser.name,
      description: mockUser.description || '',
      user_id: mockUser.user_id,
      scope: mockUser.scope === 'personal' ? 'personal' : 'team',
      linked_auth_user_id: mockUser.linked_auth_user_id ?? null,
    },
  });

  // ESC key handler
  useEffect(() => {
    const handleEscape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        router.push(mockUsersPath);
      }
    };
    window.addEventListener('keydown', handleEscape);
    return () => window.removeEventListener('keydown', handleEscape);
  }, [mockUsersPath, router]);

  const onSubmit = (data: WriteMockUserUpdate) => {
    startTransition(async () => {
      try {
        const result = await updateMockUserAction(params.account, mockUser.id, data, mockUser.version);
        if (!result.success) {
          toast.error(result.error);
          form.setError('root', { message: result.error });
          return;
        }
        toast.success(
          t('mockUserUpdated', {
            defaultValue: 'Mock user updated successfully',
          }),
        );
        router.refresh();
      } catch (error) {
        console.error('Failed to update mock user:', error);
        const message =
          error instanceof Error
            ? error.message
            : t('updateMockUserError', {
                defaultValue: 'Failed to update mock user',
              });
        toast.error(message);
        form.setError('root', {
          message: message,
        });
      }
    });
  };

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
        {/* Basic Information */}
        <Card className="p-6">
          <h3 className="mb-4 text-lg font-semibold">Basic Information</h3>
          <div className="space-y-4">
            <FormField
              control={form.control}
              name="name"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('name', { defaultValue: 'Name' })} *</FormLabel>
                  <FormControl>
                    <Input
                      placeholder="Enter mock user name"
                      {...field}
                      disabled={isPending}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name="scope"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    {t('workspaceScope', {
                      defaultValue: 'Workspace visibility',
                    })}
                  </FormLabel>
                  <Select
                    onValueChange={field.onChange}
                    value={field.value}
                    disabled={isPending}
                  >
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      <SelectItem
                        value="team"
                      >
                        {t('scopeTeam', { defaultValue: 'Team' })}
                      </SelectItem>
                      <SelectItem value="personal">
                        {t('scopePersonal', { defaultValue: 'Personal' })}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name="user_id"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    {t('user_id', { defaultValue: 'User ID' })} *
                  </FormLabel>
                  <FormControl>
                    <Input
                      placeholder="Enter user ID for bot to use"
                      {...field}
                      disabled={isPending}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name="linked_auth_user_id"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    {t('linkedAuthUserId', {
                      defaultValue: 'Link to member (auth user id)',
                    })}
                  </FormLabel>
                  <FormControl>
                    <Input
                      placeholder={t('linkedAuthUserIdPlaceholder', {
                        defaultValue: 'Optional UUID for “Test as Me”',
                      })}
                      {...field}
                      value={field.value ?? ''}
                      disabled={isPending}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name="description"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    {t('description', { defaultValue: 'Description' })}
                  </FormLabel>
                  <FormControl>
                    <Textarea
                      placeholder="Enter description (optional)"
                      {...field}
                      value={field.value || ''}
                      disabled={isPending}
                      rows={3}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          </div>
        </Card>

        {form.formState.errors.root && (
          <div className="text-sm text-red-600">
            {form.formState.errors.root.message}
          </div>
        )}

        {/* Action Buttons */}
        <div className="flex justify-end gap-2 pt-2">
          <Button
            type="button"
            variant="outline"
            onClick={() => router.push(mockUsersPath)}
            disabled={isPending}
          >
            {t('cancel', { defaultValue: 'Cancel' })}
          </Button>
          <Button type="submit" disabled={isPending}>
            {isPending
              ? t('saving', { defaultValue: 'Saving...' })
              : t('save', { defaultValue: 'Save' })}
          </Button>
        </div>
      </form>
    </Form>
  );
}
