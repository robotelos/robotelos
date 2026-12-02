'use client';

import { useEffect } from 'react';

import { useParams, useRouter } from 'next/navigation';

import { zodResolver } from '@hookform/resolvers/zod';
import { WorkspaceScope } from '@robotelos/domain';
import { useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import type { z } from 'zod';

import { Button } from '~/components/ui/button';
import { Card } from '~/components/ui/card';
import {
  Form,
  FormControl,
  FormDescription,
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
import { Textarea } from '~/components/ui/textarea';

import { TemplateEditor } from '~/components/template-editor/template-editor';
import { ConflictDialog } from '~/components/app/conflict-dialog';
import pathsConfig from '~/config/paths.config';
import { useWorkspaceCapabilities } from '~/workspace/[account]/_lib/use-workspace-capabilities';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { useOptimisticLocking } from '../../../../hooks/use-optimistic-locking';
import { WritePersonalitySchema } from '../_lib/schema/write-personality.schema';
import type { PersonalityDetail } from '../_lib/server/load-personality';
import { updatePersonalityAction } from '../_lib/server/update-personality-action';

type FormData = z.infer<typeof WritePersonalitySchema>;

interface EditPersonalityFormProps {
  personality: PersonalityDetail;
}

export function EditPersonalityForm({ personality }: EditPersonalityFormProps) {
  const { t } = useTranslation('personalities');
  const router = useRouter();
  const { account } = useParams<{ account: string }>();
  const capabilities = useWorkspaceCapabilities();
  const personalitiesListPath = useWorkspacePath(
    pathsConfig.app.workspacePersonalities,
  );

  const form = useForm<FormData>({
    resolver: zodResolver(WritePersonalitySchema),
    mode: 'onChange',
    defaultValues: {
      name: personality.name,
      description: personality.description ?? undefined,
      scope: personality.scope ?? WorkspaceScope.Team,
      content: personality.content,
    },
  });

  const {
    handleSave,
    isPending: savePending,
    conflict,
    showConflictDialog,
    setShowConflictDialog,
    handleForceSave,
    handleCancel,
    handleRefresh,
  } = useOptimisticLocking<FormData>({
    onSave: async (data: FormData, forceSave = false) => {
      return await updatePersonalityAction(
        account,
        personality.id,
        { ...data, version: personality.version },
        forceSave,
      );
    },
    onSuccess: () => {
      router.refresh();
    },
    onSuccessMessage: t('personalityUpdated'),
    entityName: 'personality',
  });

  useEffect(() => {
    const handleEscape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') router.push(personalitiesListPath);
    };
    window.addEventListener('keydown', handleEscape);
    return () => window.removeEventListener('keydown', handleEscape);
  }, [router, personalitiesListPath]);

  const onSubmit = (data: FormData) => {
    void handleSave(data);
  };

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
        {conflict && (
          <ConflictDialog
            open={showConflictDialog}
            onOpenChange={setShowConflictDialog}
            conflictData={conflict}
            onForceSave={handleForceSave}
            onCancel={handleCancel}
            onRefresh={handleRefresh}
            isPending={savePending}
          />
        )}
        <Card className="space-y-4 p-6">
          <FormField
            control={form.control}
            name="name"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('nameLabel')}</FormLabel>
                <FormControl>
                  <Input {...field} placeholder={t('namePlaceholder')} />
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
                <FormLabel>{t('descriptionLabel')}</FormLabel>
                <FormControl>
                  <Textarea
                    {...field}
                    value={field.value ?? ''}
                    placeholder={t('descriptionPlaceholder')}
                    rows={3}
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
                  {t('promptScope', { defaultValue: 'Scope' })}
                </FormLabel>
                <Select value={field.value} onValueChange={field.onChange}>
                  <FormControl>
                    <SelectTrigger className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                  </FormControl>
                  <SelectContent>
                    {personality.scope === WorkspaceScope.Team ||
                    capabilities.canCreatePrompts ? (
                      <SelectItem value={WorkspaceScope.Team}>
                        {t('promptScopeTeam', { defaultValue: 'Team' })}
                      </SelectItem>
                    ) : null}
                    <SelectItem value={WorkspaceScope.Personal}>
                      {t('promptScopePersonal', { defaultValue: 'Personal' })}
                    </SelectItem>
                  </SelectContent>
                </Select>
                <FormDescription>
                  {field.value === WorkspaceScope.Personal
                    ? t('personalityScopePersonalHelp', {
                        defaultValue:
                          'Only you can use this personality when assigned to agents.',
                      })
                    : t('personalityScopeTeamHelp', {
                        defaultValue:
                          'Workspace members can assign this personality to agents.',
                      })}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name="content"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('contentLabel')}</FormLabel>
                <FormControl>
                  <TemplateEditor
                    value={field.value ?? ''}
                    onChange={field.onChange}
                    placeholder={t('contentPlaceholder')}
                    variables={[]}
                    height="400px"
                  />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
        </Card>
        <div className="flex justify-end gap-2">
          <Button
            type="button"
            variant="outline"
            onClick={() => router.push(personalitiesListPath)}
            disabled={savePending}
          >
            {t('cancel')}
          </Button>
          <Button type="submit" disabled={savePending}>
            {savePending ? t('saving') : t('save')}
          </Button>
        </div>
      </form>
    </Form>
  );
}
