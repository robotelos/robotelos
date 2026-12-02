'use client';

import { useEffect } from 'react';

import { useParams, useRouter } from 'next/navigation';

import { zodResolver } from '@hookform/resolvers/zod';
import { WorkspaceScope } from '@robotelos/domain';
import { useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';

import { isActionRefusal } from '~/lib/action-refusal';
import { Button } from '~/components/ui/button';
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
  MultiStepForm,
  MultiStepFormContextProvider,
  MultiStepFormFooter,
  MultiStepFormHeader,
  MultiStepFormStep,
  createStepSchema,
  useMultiStepFormContext,
} from '~/components/app/multi-step-form';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '~/components/ui/select';
import { toast } from 'sonner';
import { Textarea } from '~/components/ui/textarea';
import { WizardSection, WizardStepper } from '~/components/app/multi-step-form';

import { TemplateEditor } from '~/components/template-editor/template-editor';
import pathsConfig from '~/config/paths.config';
import { useWorkspaceCapabilities } from '~/workspace/[account]/_lib/use-workspace-capabilities';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { addPersonalityAction } from '../_lib/server/add-personality-action';

const wizardSteps = ['Basics', 'Content'];

const personalityWizardSchema = createStepSchema({
  basics: z.object({
    name: z
      .string()
      .min(1, 'Name is required')
      .max(64)
      .regex(
        /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/,
        'Lowercase letters, numbers, hyphens only. Start and end with letter or number.',
      )
      .refine((val) => !val.includes('--'), 'No consecutive hyphens'),
    description: z.string().max(500).optional().nullable(),
    scope: z.nativeEnum(WorkspaceScope),
  }),
  content: z.object({
    content: z.string().min(1, 'Personality content is required'),
  }),
});

type PersonalityWizardFormValues = z.infer<typeof personalityWizardSchema>;

export function CreatePersonalityWizard() {
  const { t } = useTranslation('personalities');
  const router = useRouter();
  const { account } = useParams<{ account: string }>();
  const personalitiesListPath = useWorkspacePath(
    pathsConfig.app.workspacePersonalities,
  );
  const form = useForm<PersonalityWizardFormValues>({
    resolver: zodResolver(personalityWizardSchema),
    mode: 'onChange',
    defaultValues: {
      basics: { name: '', description: '', scope: WorkspaceScope.Team },
      content: { content: '' },
    },
  });

  useEffect(() => {
    const handleEscape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') router.push(personalitiesListPath);
    };
    window.addEventListener('keydown', handleEscape);
    return () => window.removeEventListener('keydown', handleEscape);
  }, [router, personalitiesListPath]);

  const handleSubmit = async (values: PersonalityWizardFormValues) => {
    try {
      const result = await addPersonalityAction(account, {
        name: values.basics.name,
        description: values.basics.description ?? undefined,
        scope: values.basics.scope,
        content: values.content.content,
      });
      // A refusal (a taken name) comes back as data, with a message written for the person.
      if (isActionRefusal(result)) {
        toast.error(result.message);
        return;
      }
      toast.success(t('personalityCreated'));
      router.push(personalitiesListPath);
    } catch (error) {
      console.error('Failed to create personality:', error);
      toast.error(t('personalityCreated') + ' — failed');
    }
  };

  return (
    <Form {...form}>
      <MultiStepForm
        schema={personalityWizardSchema}
        form={form}
        onSubmit={handleSubmit}
        className="border-border bg-card/90 ring-foreground/5 mx-auto w-full max-w-3xl gap-6 rounded-3xl border px-6 pt-5 pb-3 shadow-xl ring-1 sm:px-8 sm:pt-8 sm:pb-4"
      >
        <MultiStepFormHeader className="border-border border-b pb-6">
          <MultiStepFormContextProvider>
            {({ currentStepIndex }) => (
              <WizardStepper
                steps={wizardSteps}
                currentStep={currentStepIndex}
              />
            )}
          </MultiStepFormContextProvider>
        </MultiStepFormHeader>

        <MultiStepFormStep name="basics">
          <PersonalityBasicsStep />
        </MultiStepFormStep>

        <MultiStepFormStep name="content">
          <PersonalityContentStep />
        </MultiStepFormStep>

        <MultiStepFormFooter className="border-border border-t pt-4">
          <MultiStepFormContextProvider>
            {({ prevStep, nextStep, isFirstStep, isLastStep, mutation }) => (
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <Button
                    type="button"
                    variant="ghost"
                    onClick={() => router.push(personalitiesListPath)}
                  >
                    {t('cancel')}
                  </Button>
                  {!isFirstStep && (
                    <Button type="button" variant="ghost" onClick={prevStep}>
                      {t('wizardBack')}
                    </Button>
                  )}
                </div>
                {isLastStep ? (
                  <Button type="submit" disabled={mutation.isPending}>
                    {mutation.isPending ? t('saving') : t('save')}
                  </Button>
                ) : (
                  <Button type="button" onClick={nextStep}>
                    {t('wizardNext')}
                  </Button>
                )}
              </div>
            )}
          </MultiStepFormContextProvider>
        </MultiStepFormFooter>
      </MultiStepForm>
    </Form>
  );
}

function PersonalityBasicsStep() {
  const { form } = useMultiStepFormContext<typeof personalityWizardSchema>();
  const { t } = useTranslation('personalities');
  const capabilities = useWorkspaceCapabilities();

  useEffect(() => {
    if (
      !capabilities.canCreatePrompts &&
      form.getValues('basics.scope') === WorkspaceScope.Team
    ) {
      form.setValue('basics.scope', WorkspaceScope.Personal);
    }
  }, [capabilities.canCreatePrompts, form]);

  return (
    <WizardSection
      title={t('stepBasics')}
      description={t('createPersonalityDescription')}
    >
      <FormField
        control={form.control}
        name="basics.name"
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
        name="basics.description"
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
        name="basics.scope"
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('promptScope', { defaultValue: 'Scope' })}</FormLabel>
            <Select value={field.value} onValueChange={field.onChange}>
              <FormControl>
                <SelectTrigger className="w-full" data-test="personality-wizard-scope">
                  <SelectValue />
                </SelectTrigger>
              </FormControl>
              <SelectContent>
                {capabilities.canCreatePrompts ? (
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
              {!capabilities.canCreatePrompts
                ? t('personalityScopePersonalOnlyHint', {
                    defaultValue:
                      'You can create personal personalities. Team-wide personalities require prompt creation permission.',
                  })
                : field.value === WorkspaceScope.Personal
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
    </WizardSection>
  );
}

function PersonalityContentStep() {
  const { form } = useMultiStepFormContext<typeof personalityWizardSchema>();
  const { t } = useTranslation('personalities');

  return (
    <WizardSection
      title={t('stepContent')}
      description={t('contentPlaceholder')}
    >
      <FormField
        control={form.control}
        name="content.content"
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
    </WizardSection>
  );
}
