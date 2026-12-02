'use client';

import { useEffect, useMemo } from 'react';

import { isRedirectError } from 'next/dist/client/components/redirect-error';
import { useParams, useRouter } from 'next/navigation';

import { zodResolver } from '@hookform/resolvers/zod';
import { WorkspaceScope } from '@robotelos/domain';
import { useForm, useWatch } from 'react-hook-form';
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '~/components/ui/table';
import { Textarea } from '~/components/ui/textarea';
import { cn } from '~/lib/utils';
import { WizardSection, WizardStepper } from '~/components/app/multi-step-form';

import { TemplateEditor } from '~/components/template-editor/template-editor';
import { MASTRA_REQUEST_CONTEXT_VARIABLES } from '~/components/template-editor/utils/mastra-variables';
import pathsConfig from '~/config/paths.config';
import { reportDeploymentMismatch } from '~/lib/deployment-mismatch';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { readOutputSchemaField } from '../_lib/output-contract-feedback';
import { createPromptAction } from '../_lib/server/prompt-actions';

const wizardSteps = ['Basics', 'Content', 'Arguments'];

const PromptArgumentSchema = z.object({
  name: z.string(),
  description: z.string().optional().nullable(),
  required: z.boolean(),
});

const promptWizardSchema = createStepSchema({
  basics: z.object({
    name: z
      .string()
      .min(1, 'Name is required')
      .max(64, 'Name must be 64 characters or less')
      .regex(
        /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/,
        'Name must contain only lowercase letters, numbers, and hyphens. Must start and end with a letter or number.',
      )
      .refine(
        (val) => !val.includes('--'),
        'Name cannot contain consecutive hyphens (--)',
      ),
    description: z.string().max(500).optional().nullable(),
    scope: z.nativeEnum(WorkspaceScope),
  }),
  content: z.object({
    content: z.string().min(1, 'Prompt content is required'),
  }),
  arguments: z.object({
    args: z.array(PromptArgumentSchema),
    outputMode: z.enum(['text', 'object', 'array', 'enum']),
    outputSchemaText: z.string(),
    outputEnumValuesText: z.string(),
    outputExamplesText: z.string(),
    outputStrict: z.boolean(),
  }),
});

type PromptWizardFormValues = z.infer<typeof promptWizardSchema>;

export interface PromptWizardProps {
  onCompleted?: (payload: {
    promptId: string;
    promptVersionId: string;
    name: string;
    description?: string;
  }) => void;
  onCancel?: () => void;
}

// Handlebars keywords that should not be treated as variables
const HANDLEBARS_KEYWORDS = new Set([
  'if',
  'unless',
  'each',
  'with',
  'lookup',
  'log',
  'else',
  'eq',
  'ne',
  'gt',
  'lt',
  'gte',
  'lte',
  'and',
  'or',
  'not',
  'includes',
  'startsWith',
  'endsWith',
  'default',
  'join',
  'upper',
  'lower',
  'capitalize',
  'formatDate',
  'formatRelative',
  'switch',
  'case',
  'switchDefault',
]);

function extractVariables(content: string): string[] {
  // Match {{variable}}, {{#helper variable}}, {{helper (subhelper variable)}}
  const regex = /\{\{(?:[#/])?\s*(?:\w+\s+)?(?:\(\s*\w+\s+)?([a-zA-Z_][\w.]*)/g;
  const matches = content.matchAll(regex);
  const variables = new Set<string>();

  for (const match of matches) {
    const fullVar = match[1];
    if (fullVar) {
      const varName = fullVar.split('.')[0]; // Get root variable name
      if (varName && !HANDLEBARS_KEYWORDS.has(varName)) {
        variables.add(varName);
      }
    }
  }

  return Array.from(variables).sort();
}

function parseJsonArray(value: string): unknown[] {
  if (!value.trim()) return [];
  const parsed = JSON.parse(value) as unknown;
  if (!Array.isArray(parsed)) {
    throw new Error('Expected a JSON array');
  }
  return parsed;
}

function parseEnumValues(value: string): string[] {
  return value
    .split(',')
    .map((item) => item.trim())
    .filter(Boolean);
}

export function PromptWizard({
  onCompleted,
  onCancel,
}: PromptWizardProps = {}) {
  const { t } = useTranslation('prompts');
  const router = useRouter();
  const { account } = useParams<{ account: string }>();
  const workspacePromptsPath = useWorkspacePath(
    pathsConfig.app.workspacePrompts,
  );
  const form = useForm<PromptWizardFormValues>({
    resolver: zodResolver(promptWizardSchema),
    mode: 'onChange',
    defaultValues: {
      basics: {
        name: '',
        description: '',
        scope: WorkspaceScope.Team,
      },
      content: {
        content: '',
      },
      arguments: {
        args: [],
        outputMode: 'text',
        outputSchemaText: '',
        outputEnumValuesText: '',
        outputExamplesText: '',
        outputStrict: true,
      },
    },
  });

  const contentValue =
    useWatch({
      control: form.control,
      name: 'content.content',
    }) ?? '';
  const detectedVariables = useMemo(
    () => extractVariables(contentValue),
    [contentValue],
  );

  useEffect(() => {
    const currentArgs = form.getValues('arguments.args') ?? [];
    const argsMap = new Map(currentArgs.map((arg) => [arg.name, arg]));
    const nextArgs = detectedVariables.map(
      (varName) =>
        argsMap.get(varName) ?? {
          name: varName,
          description: '',
          required: true,
        },
    );
    const unchanged =
      nextArgs.length === currentArgs.length &&
      nextArgs.every(
        (arg, idx) =>
          arg.name === currentArgs[idx]?.name &&
          arg.description === currentArgs[idx]?.description &&
          arg.required === currentArgs[idx]?.required,
      );

    if (!unchanged) {
      form.setValue('arguments.args', nextArgs, { shouldDirty: true });
    }
  }, [detectedVariables, form]);

  const handleSubmit = async (values: PromptWizardFormValues) => {
    try {
      const outputMode = values.arguments.outputMode;
      // Read as the save reads it, the check it runs included (#1452), reported on the field —
      // unreadable JSON too.
      const { schema: outputSchema, error: contractError } =
        readOutputSchemaField({
          outputMode,
          outputSchemaText: values.arguments.outputSchemaText,
          outputStrict: values.arguments.outputStrict,
        });
      if (contractError) {
        form.setError('arguments.outputSchemaText', {
          type: 'validate',
          message: contractError,
        });
        toast.error("The output schema can't be saved as it is.");
        return;
      }
      const outputEnumValues = parseEnumValues(
        values.arguments.outputEnumValuesText,
      );
      if (outputMode === 'enum' && outputEnumValues.length === 0) {
        toast.error('Provide at least one enum value.');
        return;
      }
      const outputExamples = parseJsonArray(
        values.arguments.outputExamplesText,
      );

      const result = await createPromptAction(account, {
        name: values.basics.name,
        description: values.basics.description ?? '',
        scope: values.basics.scope,
        content: values.content.content,
        args: values.arguments.args.map((arg) => ({
          name: arg.name,
          description: arg.description ?? '',
          required: arg.required,
        })),
        outputMode,
        outputSchema,
        outputEnumValues,
        outputExamples,
        outputStrict: values.arguments.outputStrict,
      });
      // A refusal comes back as data (a thrown message is masked in production builds).
      if (isActionRefusal(result)) {
        toast.error(result.message);
        return;
      }
      toast.success(t('createSuccess'));
      if (onCompleted) {
        onCompleted({
          promptId: result.promptId,
          promptVersionId: result.versionId,
          name: values.basics.name,
          description: values.basics.description ?? undefined,
        });
      } else {
        router.push(workspacePromptsPath);
      }
    } catch (error) {
      if (isRedirectError(error)) throw error;

      // Before either toast: this catch covers a server action, and on a build
      // mismatch neither message is the one the user needs (#834).
      if (reportDeploymentMismatch(error)) return;

      if (
        error instanceof Error &&
        error.message.startsWith('Expected a JSON')
      ) {
        toast.error(error.message);
        return;
      }
      toast.error(t('createError'));
    }
  };

  return (
    <Form {...form}>
      <MultiStepForm
        schema={promptWizardSchema}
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
          <PromptBasicsStep />
        </MultiStepFormStep>

        <MultiStepFormStep name="content">
          <PromptContentStep detectedVariables={detectedVariables} />
        </MultiStepFormStep>

        <MultiStepFormStep name="arguments">
          <PromptArgumentsStep />
        </MultiStepFormStep>

        <MultiStepFormFooter className="border-border border-t pt-4">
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
                    data-test="prompt-wizard-submit"
                  >
                    {mutation.isPending
                      ? t('saving', { defaultValue: 'Saving...' })
                      : t('save', { defaultValue: 'Save' })}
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

function PromptBasicsStep() {
  const { form } = useMultiStepFormContext<typeof promptWizardSchema>();
  const { t } = useTranslation('prompts');
  const nameValue = form.watch('basics.name') ?? '';
  const descriptionValue = form.watch('basics.description') ?? '';

  return (
    <WizardSection
      title={t('createPrompt')}
      description={t('wizard:promptBasicsDescription', {
        defaultValue: 'Name and describe your prompt.',
      })}
    >
      <FormField
        control={form.control}
        name="basics.name"
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('name')}</FormLabel>
            <FormControl>
              <Input
                {...field}
                placeholder={t('namePlaceholder')}
                data-test="prompt-wizard-name-input"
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
              <span>{t('description')}</span>
            </FormLabel>
            <FormControl>
              <Textarea
                {...field}
                value={field.value ?? ''}
                placeholder={t('promptDescriptionPlaceholder', {
                  defaultValue: 'e.g., Generates product descriptions...',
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
        name="basics.scope"
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('promptScope', { defaultValue: 'Scope' })}</FormLabel>
            <Select value={field.value} onValueChange={field.onChange}>
              <FormControl>
                <SelectTrigger className="w-full">
                  <SelectValue />
                </SelectTrigger>
              </FormControl>
              <SelectContent>
                <SelectItem value={WorkspaceScope.Team}>
                  {t('promptScopeTeam', { defaultValue: 'Team' })}
                </SelectItem>
                <SelectItem value={WorkspaceScope.Personal}>
                  {t('promptScopePersonal', { defaultValue: 'Personal' })}
                </SelectItem>
              </SelectContent>
            </Select>
            <FormDescription>
              {field.value === WorkspaceScope.Personal
                ? t('promptScopePersonalDescription', {
                    defaultValue:
                      'Only you can view and edit this prompt in the workspace.',
                  })
                : t('promptScopeTeamDescription', {
                    defaultValue:
                      'All workspace members with prompt access can use this prompt.',
                  })}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />
    </WizardSection>
  );
}

function PromptContentStep({
  detectedVariables,
}: {
  detectedVariables: string[];
}) {
  const { form } = useMultiStepFormContext<typeof promptWizardSchema>();
  const { t } = useTranslation('prompts');
  const nameValue = form.watch('basics.name') ?? '';
  const descriptionValue = form.watch('basics.description') ?? '';

  return (
    <WizardSection
      title={t('promptContent', { defaultValue: 'Prompt Content' })}
      description={t('promptContentDescription', {
        defaultValue:
          'Use {variableName} to define arguments that can be passed to this prompt.',
      })}
    >
      <FormField
        control={form.control}
        name="content.content"
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('content')}</FormLabel>
            <FormControl>
              <div
                className={cn(
                  form.formState.errors.content?.content
                    ? 'border-destructive rounded-md border'
                    : '',
                )}
              >
                <TemplateEditor
                  value={field.value || ''}
                  onChange={(value) => field.onChange(value)}
                  placeholder={t('promptContentPlaceholder', {
                    defaultValue: 'You are an expert copywriter...',
                  })}
                  variables={MASTRA_REQUEST_CONTEXT_VARIABLES}
                  height="400px"
                />
              </div>
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />
      <div className="border-border/60 bg-muted rounded-xl border p-4">
        <p className="text-sm font-semibold">
          {t('wizard:detectedVariables', {
            defaultValue: 'Detected variables',
          })}
        </p>
        {detectedVariables.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('wizard:noVariablesDetected', {
              defaultValue:
                'Add {variable} placeholders to your prompt content.',
            })}
          </p>
        ) : (
          <div className="mt-2 flex flex-wrap gap-2">
            {detectedVariables.map((variable) => (
              <span
                key={variable}
                className="bg-muted text-muted-foreground rounded-full px-3 py-1 text-xs font-semibold"
              >
                {`{${variable}}`}
              </span>
            ))}
          </div>
        )}
      </div>
    </WizardSection>
  );
}

function PromptArgumentsStep() {
  const { form } = useMultiStepFormContext<typeof promptWizardSchema>();
  const { t } = useTranslation('prompts');
  const args = form.watch('arguments.args') ?? [];
  const outputMode = form.watch('arguments.outputMode');
  const basics = form.watch('basics');

  const updateArgDescription = (index: number, value: string) => {
    form.setValue(`arguments.args.${index}.description`, value, {
      shouldDirty: true,
    });
  };

  const updateArgRequired = (index: number, required: boolean) => {
    form.setValue(`arguments.args.${index}.required`, required, {
      shouldDirty: true,
    });
  };

  return (
    <WizardSection
      title={t('promptArguments', { defaultValue: 'Prompt Arguments' })}
      description={t('promptArgumentsDescription', {
        defaultValue:
          'Configure the arguments detected in your prompt content.',
      })}
    >
      {args.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('wizard:noArguments', {
            defaultValue:
              'No arguments detected. You can still submit this prompt.',
          })}
        </p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-[180px]">
                {t('argumentName', { defaultValue: 'Argument' })}
              </TableHead>
              <TableHead>
                {t('argumentDescription', { defaultValue: 'Description' })}
              </TableHead>
              <TableHead className="w-[100px] text-center">
                {t('required', { defaultValue: 'Required' })}
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {args.map((arg, index) => (
              <TableRow key={arg.name}>
                <TableCell className="font-mono text-sm">{`{${arg.name}}`}</TableCell>
                <TableCell>
                  <Input
                    value={arg.description ?? ''}
                    onChange={(event) =>
                      updateArgDescription(index, event.target.value)
                    }
                    placeholder={t('argumentDescriptionPlaceholder', {
                      defaultValue: 'Describe this argument...',
                    })}
                  />
                </TableCell>
                <TableCell className="text-center">
                  <div className="flex justify-center">
                    <Checkbox
                      checked={arg.required}
                      onCheckedChange={(checked) =>
                        updateArgRequired(index, checked === true)
                      }
                    />
                  </div>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}

      <div className="border-border/60 bg-muted rounded-xl border p-4">
        <p className="text-sm font-semibold">Output Contract</p>
        <div className="mt-2 space-y-3">
          <FormField
            control={form.control}
            name="arguments.outputMode"
            render={({ field }) => (
              <FormItem>
                <FormLabel>
                  {t('outputMode', { defaultValue: 'Output Mode' })}
                </FormLabel>
                <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                  {(['text', 'enum', 'object', 'array'] as const).map(
                    (mode) => (
                      <Button
                        key={mode}
                        type="button"
                        variant={field.value === mode ? 'default' : 'outline'}
                        size="sm"
                        onClick={() => field.onChange(mode)}
                      >
                        {mode}
                      </Button>
                    ),
                  )}
                </div>
                <FormMessage />
              </FormItem>
            )}
          />

          {outputMode === 'enum' && (
            <FormField
              control={form.control}
              name="arguments.outputEnumValuesText"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Enum Values</FormLabel>
                  <FormControl>
                    <Input {...field} placeholder="YES, NO" />
                  </FormControl>
                  <FormDescription>
                    Comma-separated allowed values.
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          )}

          {(outputMode === 'object' || outputMode === 'array') && (
            <FormField
              control={form.control}
              name="arguments.outputSchemaText"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>JSON Schema</FormLabel>
                  <FormControl>
                    <Textarea
                      {...field}
                      rows={8}
                      className="font-mono text-xs"
                      placeholder={`{\n  "type": "${outputMode}",\n  "properties": {}\n}`}
                    />
                  </FormControl>
                  <FormDescription>
                    Every answer is held to this JSON Schema. A schema that
                    cannot be read or can never be met is refused on save.
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          )}

          <FormField
            control={form.control}
            name="arguments.outputExamplesText"
            render={({ field }) => (
              <FormItem>
                <FormLabel>Output Examples</FormLabel>
                <FormControl>
                  <Textarea
                    {...field}
                    rows={3}
                    className="font-mono text-xs"
                    placeholder='["example"]'
                  />
                </FormControl>
                <FormDescription>
                  Optional JSON array of sample outputs.
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />

          <FormField
            control={form.control}
            name="arguments.outputStrict"
            render={({ field }) => (
              <FormItem className="flex items-start gap-3">
                <FormControl>
                  <Checkbox
                    checked={field.value}
                    onCheckedChange={field.onChange}
                    className="mt-0.5"
                  />
                </FormControl>
                <div className="space-y-1">
                  <FormLabel>Strict Validation</FormLabel>
                  <FormDescription>
                    Treat schema/enum mismatches as validation failures.
                  </FormDescription>
                </div>
              </FormItem>
            )}
          />
        </div>
      </div>

      <div className="border-border/60 bg-muted rounded-xl border p-4">
        <p className="text-sm font-semibold">
          {t('wizard:reviewSummary', { defaultValue: 'Summary' })}
        </p>
        <div className="text-muted-foreground mt-2 text-sm">
          <p>
            <strong>{t('name')}:</strong>{' '}
            {basics?.name ||
              t('wizard:notProvided', { defaultValue: 'Not provided' })}
          </p>
          <p>
            <strong>{t('description')}:</strong>{' '}
            {basics?.description ||
              t('wizard:notProvided', { defaultValue: 'Not provided' })}
          </p>
          <p>
            <strong>
              {t('wizard:argumentCount', { defaultValue: 'Arguments:' })}
            </strong>{' '}
            {args.length}
          </p>
        </div>
      </div>
    </WizardSection>
  );
}

// local stepper removed in favor of shared component
