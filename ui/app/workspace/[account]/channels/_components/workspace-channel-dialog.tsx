'use client';

import type { z } from 'zod';
import { useEffect, useState, useTransition } from 'react';
import { Button } from '~/components/ui/button';
import { useParams } from 'next/navigation';
import { Checkbox } from '~/components/ui/checkbox';
import { zodResolver } from '@hookform/resolvers/zod';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '~/components/ui/dialog';
import { useForm } from 'react-hook-form';
import { Form, FormControl, FormField, FormItem, FormLabel } from '~/components/ui/form';
import type { Resolver } from 'react-hook-form';
import { FormMessage } from '~/components/app/form-message';
import { useTranslation } from 'react-i18next';
import { Input } from '~/components/ui/input';
import { toast } from 'sonner';
import { Textarea } from '~/components/ui/textarea';
import { CreateWorkspaceChannelSchema, UpdateWorkspaceChannelSchema } from '../_lib/schema/workspace-channel.schema';
import type { ChannelRow } from '../_lib/channel-wire';
import { createChannelAction, updateChannelAction } from '../_lib/server/channel-actions';

type CreateForm = z.infer<typeof CreateWorkspaceChannelSchema>;
type UpdateForm = z.infer<typeof UpdateWorkspaceChannelSchema>;

export function WorkspaceChannelDialog(props: {
  mode: 'create' | 'edit';
  channel?: ChannelRow;
  children?: React.ReactNode;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
}) {
  const { t } = useTranslation('channels');
  const params = useParams<{ account: string }>();
  const [internalOpen, setInternalOpen] = useState(false);
  const isControlled = props.open !== undefined;
  const open = isControlled ? props.open : internalOpen;
  const setOpen = isControlled ? props.onOpenChange! : setInternalOpen;
  const [pending, startTransition] = useTransition();

  const isEdit = props.mode === 'edit' && props.channel;

  const createForm = useForm<CreateForm>({
    resolver: zodResolver(CreateWorkspaceChannelSchema) as Resolver<CreateForm>,
    defaultValues: {
      channel_key: '',
      display_name: '',
      description: '',
      sort_order: 100,
      enabled: true,
    },
  });

  const updateForm = useForm<UpdateForm>({
    resolver: zodResolver(UpdateWorkspaceChannelSchema) as Resolver<UpdateForm>,
    defaultValues: props.channel
      ? {
          id: props.channel.id,
          version: props.channel.version,
          display_name: props.channel.display_name,
          description: props.channel.description ?? '',
          sort_order: props.channel.sort_order,
          enabled: props.channel.enabled,
        }
      : undefined,
  });

  useEffect(() => {
    if (isEdit && props.channel) {
      updateForm.reset({
        id: props.channel.id,
        version: props.channel.version,
        display_name: props.channel.display_name,
        description: props.channel.description ?? '',
        sort_order: props.channel.sort_order,
        enabled: props.channel.enabled,
      });
    }
  }, [isEdit, props.channel, updateForm]);

  function onCreateSubmit(data: CreateForm) {
    startTransition(async () => {
      try {
        const result = await createChannelAction(params.account, data);
        if (!result.success) throw new Error(result.error);
        toast.success(t('toastCreated'));
        setOpen(false);
        createForm.reset();
      } catch (e) {
        toast.error(
          e instanceof Error ? e.message : 'Failed to create channel',
        );
      }
    });
  }

  function onUpdateSubmit(data: UpdateForm) {
    startTransition(async () => {
      try {
        const result = await updateChannelAction(params.account, data);
        if (!result.success) throw new Error(result.error);
        toast.success(t('toastUpdated'));
        setOpen(false);
      } catch (e) {
        toast.error(
          e instanceof Error ? e.message : 'Failed to update channel',
        );
      }
    });
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      {props.mode === 'create' && props.children ? (
        <DialogTrigger asChild>{props.children}</DialogTrigger>
      ) : null}
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>
            {isEdit ? t('editTitle') : t('createTitle')}
          </DialogTitle>
          <DialogDescription className="sr-only">
            {t('pageDescription')}
          </DialogDescription>
        </DialogHeader>

        {isEdit ? (
          <Form {...updateForm}>
            <form
              onSubmit={updateForm.handleSubmit(onUpdateSubmit)}
              className="flex flex-col gap-4"
            >
              <div className="text-muted-foreground rounded-md border p-3 text-sm">
                <span className="text-foreground font-medium">
                  {props.channel!.channel_key}
                </span>
              </div>
              <FormField
                control={updateForm.control}
                name="display_name"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('fieldName')}</FormLabel>
                    <FormControl>
                      <Input {...field} autoComplete="off" />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={updateForm.control}
                name="description"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('fieldDescription')}</FormLabel>
                    <FormControl>
                      <Textarea {...field} value={field.value ?? ''} rows={3} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={updateForm.control}
                name="sort_order"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('fieldOrder')}</FormLabel>
                    <FormControl>
                      <Input
                        type="number"
                        {...field}
                        onChange={(e) =>
                          field.onChange(Number.parseInt(e.target.value, 10))
                        }
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={updateForm.control}
                name="enabled"
                render={({ field }) => (
                  <FormItem className="flex flex-row items-center gap-2 space-y-0">
                    <FormControl>
                      <Checkbox
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                    <FormLabel className="!mt-0">{t('fieldEnabled')}</FormLabel>
                  </FormItem>
                )}
              />
              <div className="flex justify-end gap-2">
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => setOpen(false)}
                >
                  {t('cancel')}
                </Button>
                <Button type="submit" disabled={pending}>
                  {t('save')}
                </Button>
              </div>
            </form>
          </Form>
        ) : (
          <Form {...createForm}>
            <form
              onSubmit={createForm.handleSubmit(onCreateSubmit)}
              className="flex flex-col gap-4"
            >
              <FormField
                control={createForm.control}
                name="channel_key"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('fieldKey')}</FormLabel>
                    <FormControl>
                      <Input {...field} autoComplete="off" />
                    </FormControl>
                    <p className="text-xs text-muted-foreground">
                      {t('fieldKeyHint')}
                    </p>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={createForm.control}
                name="display_name"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('fieldName')}</FormLabel>
                    <FormControl>
                      <Input {...field} autoComplete="off" />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={createForm.control}
                name="description"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('fieldDescription')}</FormLabel>
                    <FormControl>
                      <Textarea {...field} value={field.value ?? ''} rows={3} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={createForm.control}
                name="sort_order"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('fieldOrder')}</FormLabel>
                    <FormControl>
                      <Input
                        type="number"
                        {...field}
                        onChange={(e) =>
                          field.onChange(Number.parseInt(e.target.value, 10))
                        }
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={createForm.control}
                name="enabled"
                render={({ field }) => (
                  <FormItem className="flex flex-row items-center gap-2 space-y-0">
                    <FormControl>
                      <Checkbox
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                    <FormLabel className="!mt-0">{t('fieldEnabled')}</FormLabel>
                  </FormItem>
                )}
              />
              <div className="flex justify-end gap-2">
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => setOpen(false)}
                >
                  {t('cancel')}
                </Button>
                <Button type="submit" disabled={pending}>
                  {t('save')}
                </Button>
              </div>
            </form>
          </Form>
        )}
      </DialogContent>
    </Dialog>
  );
}
