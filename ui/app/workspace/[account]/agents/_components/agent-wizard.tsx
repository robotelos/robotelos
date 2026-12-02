'use client';

import { useState, useTransition } from 'react';

import { isRedirectError } from 'next/dist/client/components/redirect-error';
import { useParams, useRouter } from 'next/navigation';

import { zodResolver } from '@hookform/resolvers/zod';
import { WorkspaceScope } from '@robotelos/domain';
import { BookOpenText, PlusCircle } from 'lucide-react';
import { useForm, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';

import { isActionRefusal } from '~/lib/action-refusal';
import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '~/components/ui/card';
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

import { ModelSelector } from '~/components/model-selector';
import {
  PromptRegistryDialog,
  SkillRegistryDialog,
} from '~/components/registry-pickers';
import { TemplateEditor } from '~/components/template-editor/template-editor';
import { MASTRA_REQUEST_CONTEXT_VARIABLES } from '~/components/template-editor/utils/mastra-variables';
import pathsConfig from '~/config/paths.config';
import { feedbackFromResult } from '~/lib/action-feedback';
import {
  toastActionFeedback,
  toastCaughtError,
} from '~/lib/action-feedback-toast';
import { reportDeploymentMismatch } from '~/lib/deployment-mismatch';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { createPromptAction } from '../../prompts/_lib/server/prompt-actions';
import { createAgentAction } from '../_lib/server/actions/create-agent-action';
import type { SkillWithVersions } from '../_lib/server/load-selector-data';

const wizardSteps = ['Identity', 'Model', 'Prompt', 'Skills', 'Review'];

const agentWizardSchema = createStepSchema({
  identity: z.object({
    name: z
      .string()
      .min(1, 'Name is required')
      .max(64, 'Name must be 64 characters or less')
      .regex(
        /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/,
        'Name must be lowercase alphanumeric with hyphens',
      )
      .refine(
        (val) => !val.includes('--'),
        'Name cannot contain consecutive hyphens',
      ),
    description: z.string().optional(),
    scope: z.nativeEnum(WorkspaceScope),
    category: z.string().max(64).optional(),
  }),
  model: z.object({
    ai_model_version_id: z.string().guid().optional(),
  }),
  prompt: z.object({
    prompt_version_id: z.string().guid().optional(),
  }),
  skills: z.object({
    skill_version_ids: z.array(z.string().guid()).optional(),
  }),
  review: z.object({}),
});

type AgentWizardFormValues = z.infer<typeof agentWizardSchema>;

type WizardPromptItem = {
  id: string;
  name: string;
  description: string | null;
  scope: WorkspaceScope;
  versions: Array<{
    id: string;
    version: number;
    status: string;
    content: string | null;
  }>;
};

interface AgentWizardProps {
  prompts: WizardPromptItem[];
  skills: SkillWithVersions[];
}

export function AgentWizard({ prompts, skills }: AgentWizardProps) {
  const { t } = useTranslation('agent');
  const { account } = useParams<{ account: string }>();
  const router = useRouter();
  const [, startCreateNavigation] = useTransition();
  const agentsBasePath = useWorkspacePath(pathsConfig.app.workspaceAgents);

  const form = useForm<AgentWizardFormValues>({
    resolver: zodResolver(agentWizardSchema),
    mode: 'onChange',
    defaultValues: {
      identity: {
        name: '',
        description: '',
        scope: WorkspaceScope.Team,
        category: '',
      },
      model: {
        ai_model_version_id: undefined,
      },
      prompt: {
        // The agent needs a prompt: the first team prompt is chosen, and the step offers to change it.
        prompt_version_id: prompts.find((prompt) => prompt.scope === WorkspaceScope.Team)?.versions[0]?.id,
      },
      skills: {
        skill_version_ids: [],
      },
      review: {},
    },
  });

  const selectedSkillVersionIds = useWatch({
    control: form.control,
    name: 'skills.skill_version_ids',
  });
  const skillsCount = selectedSkillVersionIds?.length ?? 0;

  const handleSubmit = async (values: AgentWizardFormValues) => {
    try {
      const result = await createAgentAction(account, {
        name: values.identity.name,
        description: values.identity.description ?? '',
        scope: values.identity.scope,
        category: values.identity.category?.trim() || null,
        ai_model_version_id: values.model.ai_model_version_id,
        prompt_version_id: values.prompt.prompt_version_id,
        skill_version_ids: values.skills.skill_version_ids ?? [],
      });

      // #1087: a refusal the service RETURNED -- a foreign model, a field the
      // schema refuses -- shown with its own message.
      if (isActionRefusal(result)) {
        const feedback = feedbackFromResult(result);
        if (feedback) toastActionFeedback(feedback, t);
        return;
      }

      const agentId = result.agentId;
      if (!agentId || typeof agentId !== 'string') {
        toast.error(t('createError'));
        return;
      }

      toast.success(t('createSuccess'));
      startCreateNavigation(() => {
        router.push(`${agentsBasePath}/${agentId}`);
        router.refresh();
      });
    } catch (error) {
      if (isRedirectError(error)) {
        throw error;
      }
      // A build mismatch goes to the reload notice, not into this toast (#834).
      if (reportDeploymentMismatch(error)) return;

      // A server fault: its reference, never its masked message (#1087).
      toastCaughtError(error, t, t('createError'));
    }
  };

  return (
    <Form {...form}>
      <MultiStepForm
        schema={agentWizardSchema}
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

        <MultiStepFormStep name="identity">
          <AgentIdentityStep />
        </MultiStepFormStep>

        <MultiStepFormStep name="model">
          <AgentModelStep />
        </MultiStepFormStep>

        <MultiStepFormStep name="prompt">
          <AgentPromptStep prompts={prompts} />
        </MultiStepFormStep>

        <MultiStepFormStep name="skills">
          <AgentSkillsStep skills={skills} />
        </MultiStepFormStep>

        <MultiStepFormStep name="review">
          <AgentReviewStep skillsCount={skillsCount} />
        </MultiStepFormStep>

        <MultiStepFormFooter className="border-border border-t pt-6">
          <MultiStepFormContextProvider>
            {({ prevStep, nextStep, isFirstStep, isLastStep }) => (
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-2">
                  {isFirstStep ? null : (
                    <Button type="button" variant="ghost" onClick={prevStep}>
                      {t('wizard:back', { defaultValue: 'Back' })}
                    </Button>
                  )}
                </div>
                {isLastStep ? (
                  <Button
                    type="submit"
                    disabled={form.formState.isSubmitting}
                    data-test="agent-wizard-submit"
                  >
                    {form.formState.isSubmitting ? t('saving') : t('save')}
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
  );
}

function AgentIdentityStep() {
  const { t } = useTranslation('agent');
  const { form } = useMultiStepFormContext<typeof agentWizardSchema>();

  return (
    <WizardSection
      title={t('basicInformation', { defaultValue: 'Name and Description' })}
      description={t('identityDescription', {
        defaultValue: 'Name and describe your agent.',
      })}
    >
      <FormField
        control={form.control}
        name="identity.name"
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('name', { defaultValue: 'Name' })}</FormLabel>
            <FormControl>
              <Input
                {...field}
                data-test="agent-wizard-name-input"
                placeholder={t('namePlaceholder', {
                  defaultValue: 'e.g., customer-support-agent',
                })}
              />
            </FormControl>
            <FormDescription>
              {t('nameFormatHelp', {
                defaultValue: 'Lowercase, alphanumeric with hyphens only',
              })}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />

      <FormField
        control={form.control}
        name="identity.description"
        render={({ field }) => (
          <FormItem>
            <FormLabel>
              {t('description', { defaultValue: 'Description' })}
            </FormLabel>
            <FormControl>
              <Textarea
                {...field}
                value={field.value ?? ''}
                placeholder={t('descriptionPlaceholder', {
                  defaultValue:
                    'Describe what this agent does and when it should be used...',
                })}
                rows={3}
              />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />

      <div className="grid gap-4 md:grid-cols-2">
        <FormField
          control={form.control}
          name="identity.scope"
          render={({ field }) => (
            <FormItem>
              <FormLabel>
                {t('agentScope', { defaultValue: 'Scope' })}
              </FormLabel>
              <Select value={field.value} onValueChange={field.onChange}>
                <FormControl>
                  <SelectTrigger className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                </FormControl>
                <SelectContent>
                  <SelectItem value={WorkspaceScope.Team}>
                    {t('agentScopeTeam', { defaultValue: 'Team' })}
                  </SelectItem>
                  <SelectItem value={WorkspaceScope.Personal}>
                    {t('agentScopePersonal', { defaultValue: 'Personal' })}
                  </SelectItem>
                </SelectContent>
              </Select>
              <FormDescription>
                {field.value === WorkspaceScope.Personal
                  ? t('agentScopePersonalDescription', {
                      defaultValue:
                        'Visible only to you. Personal agents can use your personal MCP connections.',
                    })
                  : t('agentScopeTeamDescription', {
                      defaultValue:
                        'Visible to the workspace. Team agents can use only team MCP connections.',
                    })}
              </FormDescription>
              <FormMessage />
            </FormItem>
          )}
        />

        <FormField
          control={form.control}
          name="identity.category"
          render={({ field }) => (
            <FormItem>
              <FormLabel>
                {t('agentCategoryLabel', { defaultValue: 'Category' })}
              </FormLabel>
              <FormControl>
                <Input
                  {...field}
                  value={field.value ?? ''}
                  placeholder={t('agentCategoryPlaceholder', {
                    defaultValue: 'e.g. testing, support',
                  })}
                />
              </FormControl>
              <FormDescription>
                {t('agentCategoryHint', {
                  defaultValue:
                    'Optional free-text label used to group agents.',
                })}
              </FormDescription>
              <FormMessage />
            </FormItem>
          )}
        />
      </div>
    </WizardSection>
  );
}

function AgentModelStep() {
  const { t } = useTranslation('agent');
  const { form } = useMultiStepFormContext<typeof agentWizardSchema>();

  return (
    <WizardSection
      title={t('modelSelection', { defaultValue: 'AI Model Selection' })}
      description={t('modelDescription', {
        defaultValue: 'Select the AI model this agent should use.',
      })}
    >
      <FormField
        control={form.control}
        name="model.ai_model_version_id"
        render={({ field }) => (
          <FormItem>
            <FormControl>
              <ModelSelector
                selectedModelId={field.value ?? ''}
                onModelChange={(modelId) =>
                  field.onChange(modelId || undefined)
                }
              />
            </FormControl>
            <FormDescription>
              {t('modelOptional', {
                defaultValue:
                  'If not selected, the newest active model will be used.',
              })}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />
    </WizardSection>
  );
}

function AgentPromptStep({ prompts }: { prompts: WizardPromptItem[] }) {
  const { t } = useTranslation('agent');
  const { account } = useParams<{ account: string }>();
  const { form } = useMultiStepFormContext<typeof agentWizardSchema>();
  const [isCreatingPrompt, startCreatePrompt] = useTransition();
  const [newPromptName, setNewPromptName] = useState('');
  const [newPromptDescription, setNewPromptDescription] = useState('');
  const [newPromptContent, setNewPromptContent] = useState('');

  const selectedPromptVersionId = form.watch('prompt.prompt_version_id');

  const selectedPromptMeta = ((): {
    name: string;
    version: number;
  } | null => {
    if (!selectedPromptVersionId) return null;
    for (const prompt of prompts) {
      const version = prompt.versions.find(
        (v) => v.id === selectedPromptVersionId,
      );
      if (version) return { name: prompt.name, version: version.version };
    }
    return null;
  })();

  const handleCreatePrompt = () => {
    startCreatePrompt(async () => {
      try {
        const result = await createPromptAction(account, {
          name: newPromptName,
          description: newPromptDescription || null,
          content: newPromptContent,
          args: [],
          promptType: 'completion',
          features: {},
        });

        // A refusal comes back as data (a taken name, a role without the right).
        if (isActionRefusal(result)) {
          toast.error(result.message);
          return;
        }

        form.setValue('prompt.prompt_version_id', result.versionId, {
          shouldDirty: true,
        });
        toast.success('Prompt created and selected');
      } catch (error) {
        // A build mismatch goes to the reload notice, not into this toast (#834).
        if (reportDeploymentMismatch(error)) return;

        toast.error(
          error instanceof Error ? error.message : 'Failed to create prompt',
        );
      }
    });
  };

  return (
    <WizardSection
      title={t('promptSelection', { defaultValue: 'Prompt Selection' })}
      description={t('promptDescription', {
        defaultValue:
          'Create a new prompt inline or select an existing template version from the prompt registry.',
      })}
    >
      <FormField
        control={form.control}
        name="prompt.prompt_version_id"
        render={({ field }) => (
          <FormItem className="space-y-4">
            <Card className="border-primary/30 bg-primary/5">
              <CardHeader className="pb-3">
                <CardTitle className="flex items-center gap-2 text-sm">
                  <BookOpenText className="text-primary h-4 w-4" />
                  Selected Prompt Version
                </CardTitle>
                <CardDescription>
                  {field.value
                    ? 'A prompt version is selected for this agent.'
                    : 'No prompt selected yet.'}
                </CardDescription>
              </CardHeader>
              <CardContent className="pt-0">
                {field.value ? (
                  <Badge variant="secondary" className="text-sm">
                    {selectedPromptMeta
                      ? `${selectedPromptMeta.name} · v${selectedPromptMeta.version}`
                      : 'Loading selected prompt...'}
                  </Badge>
                ) : (
                  <span className="text-sm text-muted-foreground">
                    Choose or create one below
                  </span>
                )}
                <div className="mt-4">
                  <PromptRegistryDialog
                    selectedPromptVersionId={field.value ?? ''}
                    onSelectPromptVersion={(value) =>
                      field.onChange(value || undefined)
                    }
                    initialItems={prompts}
                  />
                </div>
              </CardContent>
            </Card>

            <Card>
              <CardHeader>
                <CardTitle className="flex items-center gap-2 text-sm">
                  <PlusCircle className="text-primary h-4 w-4" />
                  Create New Prompt
                </CardTitle>
                <CardDescription>
                  Start with a custom prompt now and automatically select it for
                  this agent.
                </CardDescription>
              </CardHeader>
              <CardContent className="space-y-4">
                <div className="grid gap-4 md:grid-cols-2">
                  <div className="space-y-2">
                    <FormLabel>Prompt Name</FormLabel>
                    <Input
                      placeholder="e.g., customer-support-response"
                      value={newPromptName}
                      onChange={(e) => setNewPromptName(e.target.value)}
                    />
                  </div>
                  <div className="space-y-2">
                    <FormLabel>Description</FormLabel>
                    <Input
                      placeholder="What this prompt is for"
                      value={newPromptDescription}
                      onChange={(e) => setNewPromptDescription(e.target.value)}
                    />
                  </div>
                </div>

                <div className="space-y-2">
                  <FormLabel>Prompt Content</FormLabel>
                  <TemplateEditor
                    value={newPromptContent}
                    onChange={setNewPromptContent}
                    placeholder="You are a helpful assistant..."
                    variables={MASTRA_REQUEST_CONTEXT_VARIABLES}
                    height="300px"
                  />
                </div>

                <div className="justify-end flex">
                  <Button
                    type="button"
                    onClick={handleCreatePrompt}
                    disabled={
                      isCreatingPrompt ||
                      !newPromptName.trim() ||
                      !newPromptContent.trim()
                    }
                  >
                    {isCreatingPrompt
                      ? 'Creating Prompt...'
                      : 'Create Prompt and Use It'}
                  </Button>
                </div>
              </CardContent>
            </Card>

            <FormControl>
              <input
                type="hidden"
                value={selectedPromptVersionId || ''}
                readOnly
              />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />
    </WizardSection>
  );
}

function AgentSkillsStep({ skills }: { skills: SkillWithVersions[] }) {
  const { t } = useTranslation('agent');
  const { form } = useMultiStepFormContext<typeof agentWizardSchema>();
  const selectedSkillVersionIds = form.watch('skills.skill_version_ids') ?? [];

  return (
    <WizardSection
      title={t('skills', { defaultValue: 'Skills' })}
      description={t('skillsDescription', {
        defaultValue: 'Attach existing skills to extend this agent.',
      })}
    >
      <SkillRegistryDialog
        selectedSkillVersionIds={selectedSkillVersionIds}
        onSkillVersionChange={(ids) =>
          form.setValue('skills.skill_version_ids', ids, { shouldDirty: true })
        }
        initialItems={skills}
        triggerLabel={t('manageSkills', { defaultValue: 'Manage Skills' })}
        title={t('manageSkills', { defaultValue: 'Manage Skills' })}
        description={t('skillsDescription', {
          defaultValue: 'Attach existing skills to extend this agent.',
        })}
      />
    </WizardSection>
  );
}

function AgentReviewStep({ skillsCount }: { skillsCount: number }) {
  const { t } = useTranslation('agent');
  const { form } = useMultiStepFormContext<typeof agentWizardSchema>();
  const identity = form.watch('identity');
  const promptConfigured = !!form.watch('prompt.prompt_version_id');

  return (
    <WizardSection
      title={t('review', { defaultValue: 'Review' })}
      description={t('reviewDescription', {
        defaultValue: 'Confirm before creating your agent.',
      })}
      className="text-sm text-muted-foreground"
    >
      <div>
        <strong>{t('name', { defaultValue: 'Name' })}:</strong>{' '}
        {identity?.name || t('notProvided', { defaultValue: 'Not provided' })}
      </div>
      <div>
        <strong>{t('description', { defaultValue: 'Description' })}:</strong>{' '}
        {identity?.description ||
          t('notProvided', { defaultValue: 'Not provided' })}
      </div>
      <div>
        <strong>
          {t('agentCategoryLabel', { defaultValue: 'Category' })}:
        </strong>{' '}
        {identity?.category ||
          t('notProvided', { defaultValue: 'Not provided' })}
      </div>
      <div>
        <strong>{t('promptSelection', { defaultValue: 'Prompt' })}:</strong>{' '}
        {promptConfigured
          ? t('promptConfigured', { defaultValue: 'Configured' })
          : t('notProvided', { defaultValue: 'Not provided' })}
      </div>
      <div>
        <strong>{t('skills', { defaultValue: 'Skills' })}:</strong>{' '}
        {skillsCount}
      </div>
    </WizardSection>
  );
}
