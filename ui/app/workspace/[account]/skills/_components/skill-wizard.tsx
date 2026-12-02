'use client';

import { createContext, useContext, useEffect, useMemo, useState } from 'react';

import { useParams, useRouter } from 'next/navigation';

import { zodResolver } from '@hookform/resolvers/zod';
import { WorkspaceScope } from '@robotelos/domain';
import { useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';

import { isActionRefusal } from '~/lib/action-refusal';
import { Button } from '~/components/ui/button';
import { Checkbox } from '~/components/ui/checkbox';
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
import { MASTRA_REQUEST_CONTEXT_VARIABLES } from '~/components/template-editor/utils/mastra-variables';
import pathsConfig from '~/config/paths.config';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { skillSchema } from '../_lib/schema/write-skill.schema';
import { addSkillAction } from '../_lib/server/add-skill-action';
import type { McpToolChoices } from '../_lib/server/load-mcp-tool-options';
import { skillChannelsForModality } from '../_lib/skill-workspace-channel-options';
import type { SkillWorkspaceChannelRow } from '../_lib/skill-workspace-channel-options';
import { McpToolSelector } from './mcp-tool-selector';

const wizardSteps = ['Basics', 'Instructions', 'Examples', 'Integrations'];

const skillWizardSchema = createStepSchema({
  basics: z.object({
    name: skillSchema.shape.name,
    description: z.string().nullable().optional(),
    modality: skillSchema.shape.modality,
    channels: skillSchema.shape.channels,
  }),
  instructions: z.object({
    instructions: skillSchema.shape.instructions,
  }),
  examples: z.object({
    examples: skillSchema.shape.examples,
  }),
  integrations: z.object({
    toolIds: z.array(z.string()).optional(),
  }),
});

type SkillWizardFormValues = z.infer<typeof skillWizardSchema>;

const SkillWorkspaceChannelsContext = createContext<SkillWorkspaceChannelRow[]>(
  [],
);
const McpToolChoicesContext = createContext<McpToolChoices>({
  servers: [],
  tools: [],
});

export interface SkillWizardProps {
  workspaceChannels: SkillWorkspaceChannelRow[];
  /** The tools of the account's servers that the skill may allow. */
  toolChoices: McpToolChoices;
  onCompleted?: (payload: {
    skillId: string;
    skillVersionId: string;
    name: string;
    description?: string;
  }) => void;
  onCancel?: () => void;
}

export function SkillWizard({
  workspaceChannels,
  toolChoices,
  onCompleted,
  onCancel,
}: SkillWizardProps) {
  const { t } = useTranslation('skills');
  const router = useRouter();
  const workspaceSkillsPath = useWorkspacePath(pathsConfig.app.workspaceSkills);
  const { account } = useParams<{ account: string }>();

  const form = useForm<SkillWizardFormValues>({
    resolver: zodResolver(skillWizardSchema),
    mode: 'onChange',
    defaultValues: {
      basics: {
        name: '',
        description: '',
        modality: 'text',
        channels: [],
      },
      instructions: {
        instructions: '',
      },
      examples: {
        examples: ['', '', '', '', ''],
      },
      integrations: {
        toolIds: [],
      },
    },
  });

  const examples = form.watch('examples.examples');
  const examplesCount = useMemo(
    () => (examples ?? []).filter((value) => value.trim().length > 0).length,
    [examples],
  );

  const handleSubmit = async (values: SkillWizardFormValues) => {
    try {
      const payload = {
        name: values.basics.name,
        description: values.basics.description || '',
        instructions: values.instructions.instructions,
        modality: values.basics.modality,
        channels: values.basics.channels,
        examples: values.examples.examples,
        toolIds: values.integrations.toolIds ?? [],
      } satisfies z.infer<typeof skillSchema>;

      const result = await addSkillAction(account, payload);

      // A refusal comes back as data (a thrown message is masked in production builds).
      if (isActionRefusal(result)) {
        toast.error(result.message);
        return;
      }

      toast.success(
        t('skillCreated', { defaultValue: 'Skill created successfully' }),
      );
      if (onCompleted) {
        onCompleted({
          skillId: result?.skill?.id ?? '',
          skillVersionId: result?.skillVersionId ?? result?.version?.id ?? '',
          name: values.basics.name,
          description: values.basics.description ?? undefined,
        });
      } else {
        router.push(workspaceSkillsPath);
      }
    } catch (error) {
      const message =
        error instanceof Error
          ? error.message
          : t('createSkillError', { defaultValue: 'Failed to create skill' });
      toast.error(message);
    }
  };

  return (
    <SkillWorkspaceChannelsContext.Provider value={workspaceChannels}>
      <McpToolChoicesContext.Provider value={toolChoices}>
      <Form {...form}>
        <MultiStepForm
          schema={skillWizardSchema}
          form={form}
          onSubmit={handleSubmit}
          className="border-border bg-card/90 ring-foreground/5 mx-auto w-full max-w-4xl gap-8 rounded-3xl border p-8 shadow-xl ring-1"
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
            <SkillBasicsStep />
          </MultiStepFormStep>

          <MultiStepFormStep name="instructions">
            <SkillInstructionsStep />
          </MultiStepFormStep>

          <MultiStepFormStep name="examples">
            <SkillExamplesStep examplesCount={examplesCount} />
          </MultiStepFormStep>

          <MultiStepFormStep name="integrations">
            <SkillIntegrationsStep />
          </MultiStepFormStep>

          <MultiStepFormFooter className="border-border border-t pt-6">
            <MultiStepFormContextProvider>
              {({ prevStep, nextStep, isFirstStep, isLastStep, mutation }) => (
                <div className="flex items-center justify-between">
                  <div className="flex items-center gap-2">
                    {onCancel ? (
                      <Button type="button" variant="ghost" onClick={onCancel}>
                        {t('wizard:cancel', { defaultValue: 'Cancel' })}
                      </Button>
                    ) : null}
                    {isFirstStep ? null : (
                      <Button type="button" variant="ghost" onClick={prevStep}>
                        {t('wizard:back', { defaultValue: 'Back' })}
                      </Button>
                    )}
                  </div>
                  {isLastStep ? (
                    <Button
                      type="submit"
                      disabled={mutation.isPending}
                      data-test="skill-wizard-submit"
                    >
                      {mutation.isPending
                        ? t('common:saving', { defaultValue: 'Saving...' })
                        : t('common:save', { defaultValue: 'Save' })}
                    </Button>
                  ) : (
                    <Button type="button" onClick={nextStep}>
                      {t('wizard:next', { defaultValue: 'Next' })}
                    </Button>
                  )}
                </div>
              )}
            </MultiStepFormContextProvider>
          </MultiStepFormFooter>
        </MultiStepForm>
      </Form>
      </McpToolChoicesContext.Provider>
    </SkillWorkspaceChannelsContext.Provider>
  );
}

function SkillBasicsStep() {
  const { t } = useTranslation('skills');
  const workspaceChannels = useContext(SkillWorkspaceChannelsContext);
  const { form } = useMultiStepFormContext<typeof skillWizardSchema>();
  const nameValue = form.watch('basics.name') ?? '';
  const descriptionValue = form.watch('basics.description') ?? '';
  const modality =
    (form.watch('basics.modality') as 'text' | 'voice' | 'both') ?? 'text';
  const basicsChannels = form.watch('basics.channels') ?? [];

  useEffect(() => {
    const allowed = new Set(
      skillChannelsForModality(modality, workspaceChannels).map(
        (c) => c.channel_key,
      ),
    );
    const current = form.getValues('basics.channels') ?? [];
    const filtered = current.filter((k) => allowed.has(k));
    if (filtered.length !== current.length) {
      form.setValue('basics.channels', filtered, { shouldValidate: true });
    }
  }, [modality, workspaceChannels, form]);

  return (
    <WizardSection
      title={t('skillBasicsTitle', { defaultValue: 'Skill basics' })}
      description={t('skillBasicsDescription', {
        defaultValue:
          'Identify and classify the skill before configuring behaviors.',
      })}
    >
      <FormField
        control={form.control}
        name="basics.name"
        render={({ field }) => (
          <FormItem>
            <FormLabel>
              {t('skillNameLabel', { defaultValue: 'Skill Name *' })}
            </FormLabel>
            <FormControl>
              <Input
                {...field}
                data-test="skill-wizard-name-input"
                placeholder={t('skillNamePlaceholder', {
                  defaultValue: 'e.g., customer-support',
                })}
              />
            </FormControl>
            <FormDescription>{t('nameFormatHelp')}</FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />

      <FormField
        control={form.control}
        name="basics.description"
        render={({ field }) => (
          <FormItem>
            <FormLabel className="flex items-center justify-between">
              <span>
                {t('descriptionLabel', { defaultValue: 'Description' })}
              </span>
            </FormLabel>
            <FormControl>
              <Textarea
                {...field}
                value={field.value ?? ''}
                placeholder={t('descriptionPlaceholder', {
                  defaultValue:
                    'Describe what this skill does and why it exists...',
                })}
                rows={3}
              />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />

      <FormField
        control={form.control}
        name="basics.modality"
        render={({ field }) => (
          <FormItem>
            <FormLabel>
              {t('modalityLabel', { defaultValue: 'Modality' })}
            </FormLabel>
            <Select onValueChange={field.onChange} value={field.value}>
              <FormControl>
                <SelectTrigger className="w-full">
                  <SelectValue
                    placeholder={t('selectModality', {
                      defaultValue: 'Select modality',
                    })}
                  />
                </SelectTrigger>
              </FormControl>
              <SelectContent>
                <SelectItem value="text">Text</SelectItem>
                <SelectItem value="voice">Voice</SelectItem>
                <SelectItem value="both">Both</SelectItem>
              </SelectContent>
            </Select>
            <FormDescription>
              {t('modalityDescription', {
                defaultValue:
                  'Select the communication modality for this skill.',
              })}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />

      <FormField
        control={form.control}
        name="basics.channels"
        render={({ field }) => {
          const selected = field.value ?? [];
          const toggleChannel = (channel: string, checked: boolean) => {
            if (checked) {
              field.onChange(Array.from(new Set([...selected, channel])));
            } else {
              field.onChange(selected.filter((value) => value !== channel));
            }
          };

          const channelOptions = skillChannelsForModality(
            modality,
            workspaceChannels,
          );

          if (channelOptions.length === 0) {
            return (
              <FormItem>
                <FormLabel>
                  {t('channelsLabel', { defaultValue: 'Channels' })}
                </FormLabel>
                <p className="text-sm text-muted-foreground">
                  {modality === 'voice'
                    ? 'No IVR channel is configured. Add an ivr channel under Workspace → Channels.'
                    : 'No channels are enabled for this workspace. Configure them under Workspace → Channels.'}
                </p>
                <FormMessage />
              </FormItem>
            );
          }

          return (
            <FormItem>
              <FormLabel>
                {t('channelsLabel', { defaultValue: 'Channels' })}
              </FormLabel>
              <FormControl>
                <div className="space-y-2">
                  {channelOptions.map((ch) => {
                    const isChecked = selected.includes(ch.channel_key);
                    return (
                      <label
                        key={ch.channel_key}
                        className="text-muted-foreground flex flex-wrap items-center gap-2 text-sm"
                      >
                        <Checkbox
                          checked={isChecked}
                          onCheckedChange={(checked) =>
                            toggleChannel(ch.channel_key, checked === true)
                          }
                        />
                        <span className="text-foreground">
                          {ch.display_name}
                        </span>
                        <span className="text-muted-foreground font-mono text-xs">
                          ({ch.channel_key})
                        </span>
                      </label>
                    );
                  })}
                </div>
              </FormControl>
              <FormDescription>
                {t('channelsDescription', {
                  defaultValue: 'Where can this skill be used?',
                })}
              </FormDescription>
              <FormMessage />
            </FormItem>
          );
        }}
      />
    </WizardSection>
  );
}

function SkillInstructionsStep() {
  const { t } = useTranslation('skills');
  const { form } = useMultiStepFormContext<typeof skillWizardSchema>();
  const nameValue = form.watch('basics.name') ?? '';
  const descriptionValue = form.watch('basics.description') ?? '';
  const modality = form.watch('basics.modality');
  const channels = form.watch('basics.channels') ?? [];

  return (
    <WizardSection
      title={t('instructionsTitle', { defaultValue: 'Instructions' })}
      description={t('instructionsDescription', {
        defaultValue: 'Provide detailed guidance for this skill.',
      })}
    >
      <FormField
        control={form.control}
        name="instructions.instructions"
        render={({ field }) => (
          <FormItem>
            <FormLabel>
              {t('instructionsLabel', { defaultValue: 'Instructions *' })}
            </FormLabel>
            <FormControl>
              <TemplateEditor
                value={field.value || ''}
                onChange={(value) => field.onChange(value)}
                placeholder={t('instructionsPlaceholder', {
                  defaultValue: 'Explain how this skill should behave...',
                })}
                variables={MASTRA_REQUEST_CONTEXT_VARIABLES}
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

function SkillExamplesStep({ examplesCount }: { examplesCount: number }) {
  const { t } = useTranslation('skills');
  const { form } = useMultiStepFormContext<typeof skillWizardSchema>();
  const examples = form.watch('examples.examples') ?? [];

  const updateExample = (index: number, value: string) => {
    const nextExamples = [...examples];
    nextExamples[index] = value;
    form.setValue('examples.examples', nextExamples, { shouldDirty: true });
  };

  const addExample = () => {
    if (examples.length >= 10) return;
    form.setValue('examples.examples', [...examples, ''], {
      shouldDirty: true,
    });
  };

  const removeExample = (index: number) => {
    if (examples.length <= 1) return;
    form.setValue(
      'examples.examples',
      examples.filter((_, idx) => idx !== index),
      { shouldDirty: true },
    );
  };

  return (
    <WizardSection
      title={t('examplesTitle', { defaultValue: 'Examples' })}
      description={t('examplesDescription', {
        defaultValue: 'Provide at least 5 representative examples.',
      })}
      actions={
        <span
          className={
            examplesCount >= 5
              ? 'text-sm text-green-600'
              : 'text-sm text-orange-600'
          }
        >
          {examplesCount}/5
        </span>
      }
      className="space-y-4"
    >
      {examples.map((example, idx) => (
        <div key={idx} className="flex items-center gap-2">
          <Input
            value={example}
            onChange={(event) => updateExample(idx, event.target.value)}
            placeholder={t('examplePlaceholder', {
              defaultValue: 'Enter an example interaction...',
            })}
          />
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => removeExample(idx)}
            disabled={examples.length <= 1}
          >
            {t('removeExample', { defaultValue: 'Remove' })}
          </Button>
        </div>
      ))}
      <Button
        type="button"
        variant="outline"
        onClick={addExample}
        disabled={examples.length >= 10}
      >
        {t('addExample', { defaultValue: 'Add Example' })}
      </Button>
      <FormMessage />
    </WizardSection>
  );
}

function SkillIntegrationsStep() {
  const { t } = useTranslation('skills');
  const choices = useContext(McpToolChoicesContext);
  const { form } = useMultiStepFormContext<typeof skillWizardSchema>();
  const selectedToolIds = form.watch('integrations.toolIds') ?? [];

  return (
    <WizardSection
      title={t('integrationsTitle', { defaultValue: 'Allowed MCP Tools' })}
      description={t('integrationsDescription', {
        defaultValue:
          'Control which MCP tools this skill can call during execution.',
      })}
    >
      <div data-test="skill-tools-selector">
        <McpToolSelector
          servers={choices.servers}
          tools={choices.tools}
          selectedToolIds={selectedToolIds}
          onToolsChange={(toolIds) =>
            form.setValue('integrations.toolIds', toolIds, {
              shouldDirty: true,
            })
          }
        />
      </div>
    </WizardSection>
  );
}
