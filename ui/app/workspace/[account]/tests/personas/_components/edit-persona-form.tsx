'use client';
import { z } from 'zod';
import { useEffect, useState, useTransition } from 'react';
import { Button } from '~/components/ui/button';
import { useParams, useRouter } from 'next/navigation';
import { Form } from '~/components/ui/form';
import { zodResolver } from '@hookform/resolvers/zod';
import { type NewRows, dropNewBlankRows, toPersonaFormValues } from '../_lib/persona-form';
import { useForm } from 'react-hook-form';
import type { PersonaRow } from '../_lib/persona-wire';
import { useTranslation } from 'react-i18next';
import { UpdatePersonaSchema } from '../_lib/schema/update-persona.schema';
import { toast } from 'sonner';
import { updatePersonaAction } from '../_lib/server/update-persona-action';
import { createWorkspaceAccountPath } from '~/config/paths.config';
import { PersonaFields } from './persona-fields';

interface EditPersonaFormProps {
  persona: PersonaRow;
}

export function EditPersonaForm({ persona }: EditPersonaFormProps) {
  const { t } = useTranslation('personas');
  const router = useRouter();
  const params = useParams<{ account: string }>();
  const [pending, startTransition] = useTransition();
  const [newRows] = useState<NewRows>(() => ({}));
  // The save was refused because the persona has moved on; only a click on "overwrite anyway" forces it.
  const [conflict, setConflict] = useState(false);
  const personasPath = createWorkspaceAccountPath(
    '/workspace/[account]/tests/personas',
    params.account,
  );
  const form = useForm<z.infer<typeof UpdatePersonaSchema>>({
    resolver: zodResolver(UpdatePersonaSchema),
    mode: 'onChange',
    reValidateMode: 'onChange',
    defaultValues: { ...toPersonaFormValues(persona), id: persona.id, version: persona.version },
  });

  // ESC key handler
  useEffect(() => {
    const handleEscape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        router.push(personasPath);
      }
    };
    window.addEventListener('keydown', handleEscape);
    return () => window.removeEventListener('keydown', handleEscape);
  }, [personasPath, router]);

  async function handleSubmit(values: z.infer<typeof UpdatePersonaSchema>, force: boolean) {
    startTransition(async () => {
      try {
        const result = await updatePersonaAction(params.account, { ...dropNewBlankRows(values, newRows), id: persona.id }, force);
        if (!result.success && result.conflict === 'version') {
          setConflict(true);
          return;
        }
        setConflict(false);
        if (!result.success) {
          toast.error(result.error);
          form.setError('root', { message: result.error });
          return;
        }
        if (typeof result.version === 'number') {
          form.setValue('version', result.version);
        }
        toast.success(
          t('personaUpdated'),
        );
        router.refresh();
      } catch (error) {
        console.error('Failed to update persona:', error);
        const message =
          error instanceof Error
            ? error.message
            : t('updatePersonaError');
        toast.error(message);
      }
    });
  }

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit((values) => handleSubmit(values, false))} className="space-y-4">
        <PersonaFields newRows={newRows} scopeLocked />

        {conflict ? (
          <div
            role="alert"
            data-test="persona-version-conflict"
            className="border-destructive/40 bg-destructive/5 flex flex-wrap items-center justify-between gap-2 rounded-md border p-3 text-sm"
          >
            <p>{t('versionConflict')}</p>
            <Button
              type="button"
              variant="destructive"
              disabled={pending}
              data-test="persona-overwrite-anyway"
              onClick={form.handleSubmit((values) => handleSubmit(values, true))}
            >
              {t('overwriteAnyway')}
            </Button>
          </div>
        ) : null}

        {/* Action Buttons */}
        <div className="flex justify-end gap-2 pt-2">
          <Button
            type="button"
            variant="outline"
            onClick={() => router.push(personasPath)}
            disabled={pending}
          >
            {t('common:cancel', { defaultValue: 'Cancel' })}
          </Button>
          <Button
            type="submit"
            disabled={pending}
            data-test="persona-form-submit"
          >
            {pending
              ? t('common:saving', { defaultValue: 'Saving...' })
              : t('common:save', { defaultValue: 'Save' })}
          </Button>
        </div>
      </form>
    </Form>
  );
}
