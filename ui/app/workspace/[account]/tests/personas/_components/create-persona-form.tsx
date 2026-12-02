'use client';
import { z } from 'zod';
import { useEffect, useState, useTransition } from 'react';
import { Button } from '~/components/ui/button';
import { useParams, useRouter } from 'next/navigation';
import { Form } from '~/components/ui/form';
import { zodResolver } from '@hookform/resolvers/zod';
import { type NewRows, dropNewBlankRows, emptyPersonaValues } from '../_lib/persona-form';
import { useForm } from 'react-hook-form';
import { PersonaSchema } from '../_lib/schema/write-persona.schema';
import { useTranslation } from 'react-i18next';
import { addPersonaAction } from '../_lib/server/add-persona-action';
import { toast } from 'sonner';
import { PersonaFields } from './persona-fields';
import { createWorkspaceAccountPath } from '~/config/paths.config';

export function CreatePersonaForm() {
  const { t } = useTranslation('personas');
  const router = useRouter();
  const params = useParams<{ account: string }>();
  const [pending, startTransition] = useTransition();
  const [newRows] = useState<NewRows>(() => ({}));
  const personasPath = createWorkspaceAccountPath(
    '/workspace/[account]/tests/personas',
    params.account,
  );
  const form = useForm<z.infer<typeof PersonaSchema>>({
    resolver: zodResolver(PersonaSchema),
    mode: 'onChange',
    reValidateMode: 'onChange',
    defaultValues: emptyPersonaValues(),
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

  async function handleSubmit(values: z.infer<typeof PersonaSchema>) {
    startTransition(async () => {
      try {
        const result = await addPersonaAction(params.account, dropNewBlankRows(values, newRows));
        if (!result.success) {
          toast.error(result.error);
          form.setError('root', { message: result.error });
          return;
        }
        toast.success(
          t('personaCreated'),
        );
        router.push(personasPath);
      } catch (error) {
        console.error('Failed to create persona:', error);
        const message =
          error instanceof Error
            ? error.message
            : t('createPersonaError');
        toast.error(message);
      }
    });
  }

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(handleSubmit)} className="space-y-4">
        <PersonaFields newRows={newRows} />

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
          <Button type="submit" disabled={pending} data-test="persona-form-submit">
            {pending
              ? t('common:saving', { defaultValue: 'Saving...' })
              : t('common:save', { defaultValue: 'Save' })}
          </Button>
        </div>
      </form>
    </Form>
  );
}
