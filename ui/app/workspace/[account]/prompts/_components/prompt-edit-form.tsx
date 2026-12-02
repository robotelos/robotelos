'use client';

import { useEffect, useMemo, useState } from 'react';

import { useParams, useRouter } from 'next/navigation';

import { zodResolver } from '@hookform/resolvers/zod';
import { REQUEST_CONTEXT_ARGS } from '@robotelos/application/prompt';
import { WorkspaceScope } from '@robotelos/domain';
import { useForm, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';

import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '~/components/ui/card';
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

import { LabelsField } from '~/components/labels/labels-field';
import {
  parseLabelsInput,
  stringifyLabels,
} from '~/components/labels/labels-field.utils';
import { TemplateEditor } from '~/components/template-editor/template-editor';
import {
  buildTemplateVariablesFromContextContract,
  generateMockData,
} from '~/components/template-editor/utils/mastra-variables';
import { ConflictDialog } from '~/components/app/conflict-dialog';
import pathsConfig from '~/config/paths.config';
import { extractContextDependencyPaths } from '~/workspace/[account]/_lib/extract-context-dependency-paths';
import { useWorkspaceCapabilities } from '~/workspace/[account]/_lib/use-workspace-capabilities';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { useOptimisticLocking } from '../../../../hooks/use-optimistic-locking';
import { outputContractFeedback } from '../_lib/output-contract-feedback';
import type { PromptDetail } from '../_lib/server/load-prompt';
import type { PromptVersionWithDetails } from '../_lib/server/load-prompt-versions';
import { updatePromptAction } from '../_lib/server/prompt-actions';

// Static example of the requestContext object injected by agent-runtime at render time.
// Shown as a read-only JSON block when "Has Request Context" is enabled.
const REQUEST_CONTEXT_MOCK = {
  request: {
    accountId: '<tenant-account-uuid>',
    userId: '<user-uuid>',
    agentReleaseId: '<agent-release-id>',
    environmentName: 'dev | stg | prod',
    channelId: 'web | app | whatsapp | ivr | a2a',
    threadId: '<thread-id>',
    metadata: {},
  },
};

interface PromptEditFormProps {
  prompt: PromptDetail;
  versions: PromptVersionWithDetails[];
  initialVersionId?: string;
  onContentChange?: (value: string) => void;
  onArgsChange?: (args: PromptArgument[]) => void;
  onOutputContractChange?: (contract: PromptOutputContract) => void;
}

interface PromptArgument {
  name: string;
  description: string;
  required: boolean;
}

type PromptOutputMode = 'text' | 'object' | 'array' | 'enum';

export interface PromptOutputContract {
  mode: PromptOutputMode;
  schema: Record<string, unknown> | null;
  enumValues: string[];
  examples: unknown[];
  strict: boolean;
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

// Extract variables from Handlebars content (e.g., {{name}}, {{topic}})
function extractVariables(content: string): string[] {
  // Match {{variable}}, {{#helper variable}}, {{helper (subhelper variable)}}
  const regex = /\{\{(?:[#/])?\s*(?:\w+\s+)?(?:\(\s*\w+\s+)?([a-zA-Z_][\w.]*)/g;
  const matches = content.matchAll(regex);
  const variables = new Set<string>();

  for (const match of matches) {
    const fullVar = match[1];
    if (fullVar) {
      const varName = fullVar.split('.')[0]; // Get root variable name
      if (
        varName &&
        !HANDLEBARS_KEYWORDS.has(varName) &&
        varName !== 'request' &&
        varName !== 'requestContext' &&
        varName !== 'runtime'
      ) {
        variables.add(varName);
      }
    }
  }

  return Array.from(variables).sort();
}

function parseJsonObject(value: string): Record<string, unknown> | null {
  if (!value.trim()) return null;
  const parsed = JSON.parse(value) as unknown;
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    throw new Error('Expected a JSON object');
  }
  return parsed as Record<string, unknown>;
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

// Create a schema for the prompt form
const PromptFormSchema = z.object({
  name: z
    .string()
    .min(1, 'Name is required')
    .max(64, 'Name must be 64 characters or less'),
  description: z.string().nullable(),
  scope: z.nativeEnum(WorkspaceScope),
  content: z.string().min(1, 'Content is required'),
  args: z
    .array(
      z.object({
        name: z.string(),
        description: z.string(),
        required: z.boolean(),
      }),
    )
    .optional(),
  version: z.number().int().min(1),
  promptType: z.enum(['chat', 'completion']),
  hasRequestContext: z.boolean(),
  outputMode: z.enum(['text', 'object', 'array', 'enum']),
  outputSchemaText: z.string(),
  outputEnumValuesText: z.string(),
  outputExamplesText: z.string(),
  outputStrict: z.boolean(),
});

type PromptFormValues = z.infer<typeof PromptFormSchema>;

export function PromptEditForm({
  prompt,
  versions,
  initialVersionId,
  onContentChange,
  onArgsChange,
  onOutputContractChange,
}: PromptEditFormProps) {
  const { t } = useTranslation('prompts');
  const router = useRouter();
  const { account } = useParams<{ account: string }>();
  const capabilities = useWorkspaceCapabilities();
  const canChangeScope = capabilities.canCreatePrompts;
  const workspacePromptsPath = useWorkspacePath(
    pathsConfig.app.workspacePrompts,
  );
  const resolvedInitialVersionId =
    (initialVersionId &&
    versions.some((version) => version.id === initialVersionId)
      ? initialVersionId
      : undefined) ??
    prompt.current_version_id ??
    versions[0]?.id ??
    '';
  const [selectedVersionId, setSelectedVersionId] = useState(
    resolvedInitialVersionId,
  );
  const [args, setArgs] = useState<PromptArgument[]>([]);
  const [labelsInput, setLabelsInput] = useState(
    stringifyLabels(
      ((prompt.features as Record<string, unknown> | null)?.labels as
        | Record<string, string>
        | undefined) ?? undefined,
    ),
  );

  // Find the selected version data
  const currentVersion = versions.find((v) => v.id === selectedVersionId);

  const hasRequestContext =
    (prompt.features as { hasRequestContext?: boolean })?.hasRequestContext ??
    false;
  const outputMode =
    (prompt.output_mode as PromptOutputMode | undefined) ?? 'text';
  const outputSchemaText = prompt.output_schema
    ? JSON.stringify(prompt.output_schema, null, 2)
    : '';
  const outputEnumValuesText = Array.isArray(prompt.output_enum_values)
    ? prompt.output_enum_values.join(', ')
    : '';
  const outputExamplesText = Array.isArray(prompt.output_examples)
    ? JSON.stringify(prompt.output_examples, null, 2)
    : '';
  const outputStrict = prompt.output_strict ?? true;

  // Initialize form with React Hook Form
  const form = useForm<PromptFormValues>({
    resolver: zodResolver(PromptFormSchema),
    mode: 'onChange',
    reValidateMode: 'onChange',
    defaultValues: {
      name: prompt.name,
      description: prompt.description ?? '',
      scope: prompt.scope ?? WorkspaceScope.Team,
      content: prompt.content ?? '',
      args: [],
      version: currentVersion?.version ?? 1,
      promptType: (prompt.prompt_type as 'chat' | 'completion') ?? 'completion',
      hasRequestContext,
      outputMode,
      outputSchemaText,
      outputEnumValuesText,
      outputExamplesText,
      outputStrict,
    },
  });

  const content = useWatch({ control: form.control, name: 'content' });
  const hasRequestContextValue = useWatch({
    control: form.control,
    name: 'hasRequestContext',
  });
  const outputModeValue = useWatch({
    control: form.control,
    name: 'outputMode',
  });
  const outputSchemaTextValue = useWatch({
    control: form.control,
    name: 'outputSchemaText',
  });
  const outputEnumValuesTextValue = useWatch({
    control: form.control,
    name: 'outputEnumValuesText',
  });
  const outputExamplesTextValue = useWatch({
    control: form.control,
    name: 'outputExamplesText',
  });
  const outputStrictValue = useWatch({
    control: form.control,
    name: 'outputStrict',
  });
  const contextVariables = useMemo(
    () => buildTemplateVariablesFromContextContract(),
    [],
  );
  const templateArgumentVariables = useMemo(
    () =>
      args.map((arg) => ({
        name: arg.name,
        type: 'string',
        description: arg.description || undefined,
      })),
    [args],
  );
  const editorVariables = useMemo(
    () => [
      ...templateArgumentVariables,
      ...(hasRequestContextValue ? contextVariables : []),
    ],
    [templateArgumentVariables, hasRequestContextValue, contextVariables],
  );
  const editorAutocompleteVariables = useMemo(
    () => [...templateArgumentVariables, ...contextVariables],
    [templateArgumentVariables, contextVariables],
  );
  const [requestContextMockData, setRequestContextMockData] = useState<
    Record<string, unknown>
  >(generateMockData(contextVariables) || REQUEST_CONTEXT_MOCK);

  // Not blocking: an advisory contract's parts that cannot be checked, a dead alternative (#1452).
  const outputContractWarning = useMemo(() => {
    if (outputModeValue !== 'object' && outputModeValue !== 'array') {
      return undefined;
    }
    let schema: Record<string, unknown> | null;
    try {
      schema = parseJsonObject(outputSchemaTextValue ?? '');
    } catch {
      return undefined;
    }
    return outputContractFeedback({
      outputMode: outputModeValue,
      outputSchema: schema,
      outputStrict: outputStrictValue ?? true,
      previous: {
        outputMode: prompt.output_mode,
        outputSchema: prompt.output_schema,
        outputStrict: prompt.output_strict,
      },
    }).warning;
  }, [
    outputModeValue,
    outputSchemaTextValue,
    outputStrictValue,
    prompt.output_mode,
    prompt.output_schema,
    prompt.output_strict,
  ]);

  useEffect(() => {
    let schema: Record<string, unknown> | null = null;
    let examples: unknown[] = [];
    try {
      schema =
        outputModeValue === 'object' || outputModeValue === 'array'
          ? parseJsonObject(outputSchemaTextValue ?? '')
          : null;
    } catch {
      schema = null;
    }
    try {
      examples = parseJsonArray(outputExamplesTextValue ?? '');
    } catch {
      examples = [];
    }

    onOutputContractChange?.({
      mode: outputModeValue ?? 'text',
      schema,
      enumValues: parseEnumValues(outputEnumValuesTextValue ?? ''),
      examples,
      strict: outputStrictValue ?? true,
    });
  }, [
    onOutputContractChange,
    outputEnumValuesTextValue,
    outputExamplesTextValue,
    outputModeValue,
    outputSchemaTextValue,
    outputStrictValue,
  ]);

  useEffect(() => {
    if (hasRequestContextValue) {
      setRequestContextMockData(generateMockData(contextVariables));
    }
  }, [contextVariables, hasRequestContextValue]);

  // Extract variables from content
  const detectedVariables = useMemo(
    () => extractVariables(content || ''),
    [content],
  );

  // Update content and args when version selection changes
  const handleVersionChange = (versionId: string) => {
    setSelectedVersionId(versionId);
    const selectedVersion = versions.find((v) => v.id === versionId);
    if (selectedVersion) {
      form.setValue('content', selectedVersion.content);
      onContentChange?.(selectedVersion.content);
      form.setValue('version', selectedVersion.version);
      form.setValue(
        'outputMode',
        (selectedVersion.output_mode as PromptOutputMode | undefined) ?? 'text',
      );
      form.setValue(
        'outputSchemaText',
        selectedVersion.output_schema
          ? JSON.stringify(selectedVersion.output_schema, null, 2)
          : '',
      );
      form.setValue(
        'outputEnumValuesText',
        Array.isArray(selectedVersion.output_enum_values)
          ? selectedVersion.output_enum_values.join(', ')
          : '',
      );
      form.setValue(
        'outputExamplesText',
        Array.isArray(selectedVersion.output_examples)
          ? JSON.stringify(selectedVersion.output_examples, null, 2)
          : '',
      );
      form.setValue('outputStrict', selectedVersion.output_strict ?? true);
      // Load args from selected version if available
      if (selectedVersion.args && Array.isArray(selectedVersion.args)) {
        const nextArgs = selectedVersion.args as unknown as PromptArgument[];
        setArgs(nextArgs);
        form.setValue(
          'args',
          selectedVersion.args as unknown as PromptArgument[],
        );
        onArgsChange?.(nextArgs);
      }
    }
  };

  useEffect(() => {
    if (
      resolvedInitialVersionId &&
      resolvedInitialVersionId !== selectedVersionId
    ) {
      handleVersionChange(resolvedInitialVersionId);
    }
    // We only want to react to deep-link target changes, not every callback recreation.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [resolvedInitialVersionId]);

  useEffect(() => {
    const nextCurrentVersionId = prompt.current_version_id ?? versions[0]?.id;
    if (!nextCurrentVersionId || nextCurrentVersionId === selectedVersionId) {
      return;
    }

    handleVersionChange(nextCurrentVersionId);
    // Intentionally sync local state to server-provided current version after refresh.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [prompt.current_version_id, versions]);

  // Sync args with detected variables
  useEffect(() => {
    setArgs((prevArgs) => {
      // Create a map of existing args
      const argsMap = new Map(prevArgs.map((arg) => [arg.name, arg]));

      // Create new args list based on detected variables
      const newArgs = detectedVariables.map((varName) => {
        const existing = argsMap.get(varName);
        return (
          existing || {
            name: varName,
            description: '',
            required: true,
          }
        );
      });

      return newArgs;
    });
  }, [detectedVariables]);

  useEffect(() => {
    form.setValue('args', args);
    onArgsChange?.(args);
  }, [args, form, onArgsChange]);

  // Initialize args from current version on mount
  useEffect(() => {
    if (currentVersion?.args && Array.isArray(currentVersion.args)) {
      const initialArgs = currentVersion.args as unknown as PromptArgument[];
      setArgs(initialArgs);
      form.setValue('args', currentVersion.args as unknown as PromptArgument[]);
      onArgsChange?.(initialArgs);
    }
    if (currentVersion?.version) {
      form.setValue('version', currentVersion.version);
    }
    form.setValue(
      'outputMode',
      (currentVersion?.output_mode as PromptOutputMode | undefined) ??
        outputMode,
    );
    form.setValue(
      'outputSchemaText',
      currentVersion?.output_schema
        ? JSON.stringify(currentVersion.output_schema, null, 2)
        : outputSchemaText,
    );
    form.setValue(
      'outputEnumValuesText',
      Array.isArray(currentVersion?.output_enum_values)
        ? currentVersion.output_enum_values.join(', ')
        : outputEnumValuesText,
    );
    form.setValue(
      'outputExamplesText',
      Array.isArray(currentVersion?.output_examples)
        ? JSON.stringify(currentVersion.output_examples, null, 2)
        : outputExamplesText,
    );
    form.setValue(
      'outputStrict',
      currentVersion?.output_strict ?? outputStrict,
    );
  }, [
    currentVersion,
    form,
    onArgsChange,
    outputEnumValuesText,
    outputExamplesText,
    outputMode,
    outputSchemaText,
    outputStrict,
  ]);

  const handleArgDescriptionChange = (name: string, description: string) => {
    setArgs((prev) =>
      prev.map((arg) => (arg.name === name ? { ...arg, description } : arg)),
    );
  };

  const handleArgRequiredChange = (name: string, required: boolean) => {
    setArgs((prev) =>
      prev.map((arg) => (arg.name === name ? { ...arg, required } : arg)),
    );
  };

  type SaveData = Omit<
    PromptFormValues,
    | 'hasRequestContext'
    | 'outputSchemaText'
    | 'outputEnumValuesText'
    | 'outputExamplesText'
  > & {
    args: PromptArgument[];
    features: {
      hasRequestContext?: boolean;
      contextDependency?: {
        requiredPaths: string[];
        optionalPaths: string[];
      };
      labels?: Record<string, string>;
    };
    outputSchema: Record<string, unknown> | null;
    outputEnumValues: string[];
    outputExamples: unknown[];
  };

  // Optimistic locking hook
  const {
    handleSave,
    isPending: savePending,
    conflict,
    showConflictDialog,
    setShowConflictDialog,
    handleForceSave,
    handleCancel,
    handleRefresh,
  } = useOptimisticLocking<SaveData>({
    onSave: async (data, forceSave = false) => {
      return await updatePromptAction(account, prompt.id, data, forceSave);
    },
    onSuccess: (result) => {
      const versionId =
        result &&
        typeof result === 'object' &&
        'versionId' in result &&
        typeof (result as { versionId?: unknown }).versionId === 'string'
          ? (result as { versionId: string }).versionId
          : null;

      if (versionId) {
        handleVersionChange(versionId);
      }
      router.refresh();
    },
    onSuccessMessage: 'Prompt updated successfully!',
    entityName: 'prompt',
  });

  // ESC key handler
  useEffect(() => {
    const handleEscape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        router.push(workspacePromptsPath);
      }
    };
    window.addEventListener('keydown', handleEscape);
    return () => window.removeEventListener('keydown', handleEscape);
  }, [router, workspacePromptsPath]);

  function buildSaveData(values: PromptFormValues): SaveData {
    const {
      hasRequestContext,
      outputSchemaText: _outputSchemaText,
      outputEnumValuesText: _outputEnumValuesText,
      outputExamplesText: _outputExamplesText,
      ...rest
    } = values;
    void _outputSchemaText;
    void _outputEnumValuesText;
    void _outputExamplesText;
    form.clearErrors([
      'outputSchemaText',
      'outputEnumValuesText',
      'outputExamplesText',
    ]);

    let outputSchema: Record<string, unknown> | null = null;
    if (values.outputMode === 'object' || values.outputMode === 'array') {
      try {
        outputSchema = parseJsonObject(values.outputSchemaText);
      } catch (error) {
        form.setError('outputSchemaText', {
          type: 'validate',
          message:
            error instanceof Error
              ? error.message
              : 'Output schema must be a valid JSON object',
        });
        throw new Error('Output schema must be a valid JSON object');
      }
      // The check the save itself runs (#1452): refused here, on the field, before a round trip.
      const { error } = outputContractFeedback({
        outputMode: values.outputMode,
        outputSchema,
        outputStrict: values.outputStrict,
        // The prompt's stored contract, as the save compares against.
        previous: {
          outputMode: prompt.output_mode,
          outputSchema: prompt.output_schema,
          outputStrict: prompt.output_strict,
        },
      });
      if (error) {
        form.setError('outputSchemaText', { type: 'validate', message: error });
        throw new Error("The output schema can't be saved as it is");
      }
    }

    const outputEnumValues = parseEnumValues(values.outputEnumValuesText);
    if (values.outputMode === 'enum' && outputEnumValues.length === 0) {
      form.setError('outputEnumValuesText', {
        type: 'validate',
        message: 'Provide at least one enum value (comma-separated)',
      });
      throw new Error('Provide at least one enum value');
    }

    let outputExamples: unknown[] = [];
    try {
      outputExamples = parseJsonArray(values.outputExamplesText);
    } catch (error) {
      form.setError('outputExamplesText', {
        type: 'validate',
        message:
          error instanceof Error
            ? error.message
            : 'Examples must be a valid JSON array',
      });
      throw new Error('Examples must be a valid JSON array');
    }
    const detectedContextPaths = extractContextDependencyPaths(values.content);

    return {
      ...rest,
      args,
      features: {
        hasRequestContext,
        contextDependency: hasRequestContext
          ? {
              requiredPaths: detectedContextPaths,
              optionalPaths: [],
            }
          : undefined,
        labels: parseLabelsInput(labelsInput),
      },
      outputSchema,
      outputEnumValues,
      outputExamples,
    };
  }

  async function handleSubmit(values: PromptFormValues) {
    let saveData: SaveData;
    try {
      saveData = buildSaveData(values);
    } catch (error) {
      // raw-message-ok: `buildSaveData` is synchronous and local -- it
      // validates the form's own output configuration and calls nothing, so
      // this message names the field at fault and no reload applies.
      toast.error(
        error instanceof Error ? error.message : 'Invalid output configuration',
      );
      return;
    }

    await handleSave(saveData);
    onContentChange?.(values.content);
    onArgsChange?.(values.args as PromptArgument[]);
  }

  return (
    <div className="space-y-6">
      {/* Save Button */}
      <div className="justify-end flex">
        <Button
          type="submit"
          form="prompt-edit-form"
          disabled={savePending}
          data-test="prompt-edit-form-submit"
        >
          {savePending
            ? t('saving', { defaultValue: 'Saving...' })
            : t('save', { defaultValue: 'Save' })}
        </Button>
      </div>

      {/* Conflict Dialog */}
      {conflict && (
        <ConflictDialog
          open={showConflictDialog}
          onOpenChange={setShowConflictDialog}
          conflictData={conflict}
          onForceSave={async () => {
            await handleForceSave();
            const currentValues = form.getValues();
            onContentChange?.(currentValues.content);
            onArgsChange?.((currentValues.args as PromptArgument[]) ?? []);
          }}
          onCancel={handleCancel}
          onRefresh={handleRefresh}
          isPending={savePending}
        />
      )}

      <Form {...form}>
        <form
          id="prompt-edit-form"
          onSubmit={form.handleSubmit(handleSubmit)}
          className="flex flex-col gap-6"
        >
          {/* Version Selection Card */}
          <Card>
            <CardHeader>
              <CardTitle>
                {t('versionSelection', { defaultValue: 'Version Selection' })}
              </CardTitle>
            </CardHeader>
            <CardContent>
              <div className="space-y-4">
                <p className="text-sm text-muted-foreground">
                  {t('versionSelectionDescription', {
                    defaultValue:
                      'Select which version to edit. Changes will be saved to the selected version.',
                  })}
                </p>
                <div className="flex flex-col gap-3">
                  <Select
                    value={selectedVersionId}
                    onValueChange={handleVersionChange}
                  >
                    <SelectTrigger
                      className="w-full"
                      data-test="prompt-edit-version-select"
                    >
                      <SelectValue placeholder="Select version" />
                    </SelectTrigger>
                    <SelectContent>
                      {versions.map((version) => (
                        <SelectItem
                          key={version.id}
                          value={version.id}
                          data-test={`prompt-edit-version-option-v${version.version}`}
                          data-version-id={version.id}
                        >
                          <div className="flex items-center gap-2">
                            <span>v{version.version}</span>
                            {version.id === prompt.current_version_id && (
                              <Badge variant="secondary" className="text-xs">
                                {t('current', { defaultValue: 'Current' })}
                              </Badge>
                            )}
                          </div>
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {selectedVersionId &&
                    (() => {
                      const currentVersion = versions.find(
                        (v) => v.id === selectedVersionId,
                      );
                      return (
                        currentVersion && (
                          <div className="text-xs text-muted-foreground">
                            Status:{' '}
                            <Badge
                              variant={
                                currentVersion.status === 'active'
                                  ? 'default'
                                  : 'secondary'
                              }
                              className="text-xs"
                            >
                              {currentVersion.status}
                            </Badge>
                          </div>
                        )
                      );
                    })()}
                </div>
              </div>
            </CardContent>
          </Card>

          {/* Basic Information Card */}
          <Card>
            <CardHeader>
              <CardTitle>
                {t('basicInformation', { defaultValue: 'Basic Information' })}
              </CardTitle>
            </CardHeader>
            <CardContent className="space-y-6">
              <FormField
                control={form.control}
                name="name"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel className="flex items-center justify-between">
                      <span>{t('name')}</span>
                    </FormLabel>
                    <FormControl>
                      <Input
                        {...field}
                        data-test="prompt-edit-name-input"
                        placeholder={t('namePlaceholder')}
                        required
                        minLength={1}
                        maxLength={64}
                        pattern="^[a-z0-9]([a-z0-9\-]*[a-z0-9])?$"
                        title={t('nameFormatHelp')}
                      />
                    </FormControl>
                    <FormDescription>{t('nameFormatHelp')}</FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name="description"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel className="flex items-center justify-between">
                      <span>{t('description')}</span>
                    </FormLabel>
                    <FormControl>
                      <Textarea
                        {...field}
                        placeholder={t('promptDescriptionPlaceholder', {
                          defaultValue:
                            'e.g., Generates product descriptions and marketing slogans for e-commerce listings.',
                        })}
                        rows={3}
                        value={field.value ?? ''}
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
                    <Select
                      value={field.value}
                      onValueChange={field.onChange}
                      disabled={!canChangeScope}
                    >
                      <FormControl>
                        <SelectTrigger className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        {canChangeScope ||
                        prompt.scope === WorkspaceScope.Team ? (
                          <SelectItem value={WorkspaceScope.Team}>
                            {t('promptScopeTeam', { defaultValue: 'Team' })}
                          </SelectItem>
                        ) : null}
                        {canChangeScope ||
                        prompt.scope === WorkspaceScope.Personal ? (
                          <SelectItem value={WorkspaceScope.Personal}>
                            {t('promptScopePersonal', {
                              defaultValue: 'Personal',
                            })}
                          </SelectItem>
                        ) : null}
                      </SelectContent>
                    </Select>
                    <FormDescription>
                      {!canChangeScope
                        ? t('promptScopeEditPermissionHint', {
                            defaultValue:
                              'Changing scope requires prompt creation permission.',
                          })
                        : field.value === WorkspaceScope.Personal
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

              <FormItem>
                <FormLabel>Labels</FormLabel>
                <FormControl>
                  <LabelsField value={labelsInput} onChange={setLabelsInput} />
                </FormControl>
              </FormItem>
            </CardContent>
          </Card>

          {/* Prompt Type Card */}
          <Card>
            <CardHeader>
              <CardTitle>
                {t('promptType', { defaultValue: 'Prompt Type' })}
              </CardTitle>
              <CardDescription>
                {t('promptTypeDescription', {
                  defaultValue:
                    'Completion prompts produce a single output. Chat prompts are used in multi-turn conversations.',
                })}
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <FormField
                control={form.control}
                name="promptType"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('type', { defaultValue: 'Type' })}</FormLabel>
                    <Select value={field.value} onValueChange={field.onChange}>
                      <FormControl>
                        <SelectTrigger className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        <SelectItem value="completion">Completion</SelectItem>
                        <SelectItem value="chat">Chat</SelectItem>
                      </SelectContent>
                    </Select>
                    <FormDescription>
                      {field.value === 'completion'
                        ? t('completionTypeDescription', {
                            defaultValue:
                              'The prompt is rendered and sent to the LLM as a single completion request.',
                          })
                        : t('chatTypeDescription', {
                            defaultValue:
                              'The prompt is rendered and used as the system message in a multi-turn chat.',
                          })}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name="hasRequestContext"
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
                      <FormLabel>
                        {t('hasRequestContext', {
                          defaultValue: 'Uses Agent Context',
                        })}
                      </FormLabel>
                      <FormDescription>
                        {t('hasRequestContextDescription', {
                          defaultValue:
                            'When enabled, request.* and runtime.* variables used in the prompt content are detected automatically.',
                        })}
                      </FormDescription>
                    </div>
                  </FormItem>
                )}
              />
            </CardContent>
          </Card>

          {/* Content Card */}
          <Card>
            <CardHeader>
              <div className="flex items-center justify-between">
                <div>
                  <CardTitle>
                    {t('promptContent', { defaultValue: 'Prompt Content' })}
                  </CardTitle>
                  <CardDescription>
                    {t('promptContentDescription', {
                      defaultValue:
                        'Use {{variableName}} to define arguments that can be passed to this prompt.',
                      interpolation: { prefix: '#{', suffix: '}' },
                    })}
                  </CardDescription>
                </div>
              </div>
            </CardHeader>
            <CardContent>
              <FormField
                control={form.control}
                name="content"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel htmlFor="content">{t('content')}</FormLabel>
                    <FormControl>
                      <TemplateEditor
                        key={`template-editor-${hasRequestContextValue ? 'with-context' : 'without-context'}`}
                        value={field.value || ''}
                        onChange={(value) => form.setValue('content', value)}
                        placeholder={t('promptContentPlaceholder', {
                          defaultValue:
                            'You are an expert copywriter. Create compelling product descriptions for {{product_name}}.\n\nTarget audience: {{target_audience}}\nProduct features: {{features}}\nTone: {{tone}}\n\nGenerate 3 variations with different angles:',
                          interpolation: { prefix: '#{', suffix: '}' },
                        })}
                        variables={editorVariables}
                        autocompleteVariables={editorAutocompleteVariables}
                        mockData={
                          hasRequestContextValue
                            ? requestContextMockData
                            : undefined
                        }
                        onMockDataChange={
                          hasRequestContextValue
                            ? (data) => setRequestContextMockData(data)
                            : undefined
                        }
                        height="400px"
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </CardContent>
          </Card>

          {/* Prompt Arguments Card */}
          {(args.length > 0 || hasRequestContextValue) && (
            <Card>
              <CardHeader>
                <CardTitle>
                  {t('promptArguments', { defaultValue: 'Prompt Arguments' })}
                </CardTitle>
                <CardDescription>
                  {t('promptArgumentsDescription', {
                    defaultValue:
                      'Configure the arguments detected in your prompt content.',
                  })}
                </CardDescription>
              </CardHeader>
              <CardContent>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead className="w-[200px]">
                        {t('argumentName', { defaultValue: 'Argument' })}
                      </TableHead>
                      <TableHead>
                        {t('argumentDescription', {
                          defaultValue: 'Description',
                        })}
                      </TableHead>
                      <TableHead className="w-[100px] text-center">
                        {t('required', { defaultValue: 'Required' })}
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {args.map((arg) => (
                      <TableRow key={arg.name}>
                        <TableCell className="font-mono text-sm">
                          {`{{${arg.name}}}`}
                        </TableCell>
                        <TableCell>
                          <Input
                            value={arg.description}
                            onChange={(e) =>
                              handleArgDescriptionChange(
                                arg.name,
                                e.target.value,
                              )
                            }
                            placeholder={t('argumentDescriptionPlaceholder', {
                              defaultValue: 'Describe this argument...',
                            })}
                            className="h-9"
                          />
                        </TableCell>
                        <TableCell className="text-center">
                          <div className="flex justify-center">
                            <Checkbox
                              id={`arg-req-${arg.name}`}
                              checked={arg.required}
                              onCheckedChange={(checked) =>
                                handleArgRequiredChange(
                                  arg.name,
                                  checked === true,
                                )
                              }
                            />
                          </div>
                        </TableCell>
                      </TableRow>
                    ))}

                    {hasRequestContextValue && (
                      <>
                        <TableRow>
                          <TableCell
                            colSpan={3}
                            className="bg-muted/40 text-muted-foreground py-2 text-xs font-medium"
                          >
                            {t('systemArguments', {
                              defaultValue:
                                'System arguments — injected by agent-runtime',
                            })}
                          </TableCell>
                        </TableRow>
                        {REQUEST_CONTEXT_ARGS.map((arg) => (
                          <TableRow key={arg.name} className="bg-muted/20">
                            <TableCell className="text-muted-foreground font-mono text-sm">
                              {`{{${arg.name}}}`}
                            </TableCell>
                            <TableCell className="text-sm text-muted-foreground">
                              {arg.description}
                            </TableCell>
                            <TableCell className="text-muted-foreground text-center text-sm">
                              {arg.required ? '✓' : '–'}
                            </TableCell>
                          </TableRow>
                        ))}
                      </>
                    )}
                  </TableBody>
                </Table>
              </CardContent>
            </Card>
          )}

          {/*
            NOT gated on `prompt_type` any more (#924). The gate had no basis
            anywhere below this form:

            - `promptType` never reaches a model call — measured, it appears
              only in type definitions and the authoring service. robotelos issues
              the same request for both types, so there is no API difference to
              mirror. (And the obvious guess is backwards: OpenAI's Structured
              Outputs are a feature OF the chat-completions API; the legacy
              completions API never had them.)
            - The runtime reads `output_mode` alone —
              `buildPublicStructuredOutputFromPrompt` and
              `assertPromptStructuredOutput` never look at the type — and it
              applies the contract on BOTH the streaming and non-streaming
              paths, since `runInstrumentedTurn` unified them (#651 B3).
            - `create-prompt` / `update-prompt` accept it for any type (#923),
              so the capability was reachable over MCP and hidden only here.

            And hiding it did damage rather than nothing: `buildSaveData` builds
            the payload from the form values UNCONDITIONALLY, so switching a
            prompt with a contract to `chat` kept submitting that contract while
            removing every way to see or change it — a setting that was still
            enforced at runtime and invisible in the product.
          */}
          <Card>
            <CardHeader>
              <CardTitle>
                {t('outputConfiguration', {
                  defaultValue: 'Output Configuration',
                })}
              </CardTitle>
              <CardDescription>
                {t('outputConfigurationDescription', {
                  defaultValue:
                    'Define and validate the expected output shape. Enforced at runtime for either prompt type.',
                })}
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <FormField
                control={form.control}
                name="outputMode"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>
                      {t('outputMode', { defaultValue: 'Output Mode' })}
                    </FormLabel>
                    <Select value={field.value} onValueChange={field.onChange}>
                      <FormControl>
                        <SelectTrigger
                          className="w-full"
                          data-test="prompt-output-mode-select"
                        >
                          <SelectValue />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        <SelectItem value="text">Text</SelectItem>
                        <SelectItem value="enum">Enum</SelectItem>
                        <SelectItem value="object">Object (JSON)</SelectItem>
                        <SelectItem value="array">Array (JSON)</SelectItem>
                      </SelectContent>
                    </Select>
                    <FormDescription>
                      {field.value === 'text'
                        ? 'No structure validation. Any text output is accepted.'
                        : field.value === 'enum'
                          ? 'Output must be one of the allowed enum values.'
                          : 'Output is parsed as JSON and validated against the schema.'}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              {outputModeValue === 'enum' && (
                <FormField
                  control={form.control}
                  name="outputEnumValuesText"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Enum Values</FormLabel>
                      <FormControl>
                        <Input {...field} placeholder="YES, NO" />
                      </FormControl>
                      <FormDescription>
                        Comma-separated allowed output values.
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              )}

              {(outputModeValue === 'object' ||
                outputModeValue === 'array') && (
                <FormField
                  control={form.control}
                  name="outputSchemaText"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>JSON Schema</FormLabel>
                      <FormControl>
                        <Textarea
                          {...field}
                          rows={10}
                          data-test="prompt-output-schema-input"
                          className="font-mono text-xs"
                          placeholder={`{\n  "type": "${outputModeValue}",\n  "properties": {}\n}`}
                        />
                      </FormControl>
                      <FormDescription>
                        Every answer is held to this JSON Schema. A schema that
                        cannot be read or can never be met is refused on save.
                      </FormDescription>
                      {outputContractWarning ? (
                        <p
                          className="text-muted-foreground text-xs whitespace-pre-line"
                          data-test="output-contract-warning"
                        >
                          {outputContractWarning}
                        </p>
                      ) : null}
                      <FormMessage />
                    </FormItem>
                  )}
                />
              )}

              <FormField
                control={form.control}
                name="outputExamplesText"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>Output Examples</FormLabel>
                    <FormControl>
                      <Textarea
                        {...field}
                        rows={4}
                        className="font-mono text-xs"
                        placeholder='["YES", "NO"]'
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
                name="outputStrict"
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
                        When enabled, playground reports schema/enum mismatches
                        as invalid output.
                      </FormDescription>
                    </div>
                  </FormItem>
                )}
              />
            </CardContent>
          </Card>
        </form>
      </Form>
    </div>
  );
}
