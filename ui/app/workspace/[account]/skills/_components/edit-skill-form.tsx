'use client';
import { useEffect, useId, useMemo, useState } from 'react';

import { useParams, useRouter } from 'next/navigation';

import { zodResolver } from '@hookform/resolvers/zod';
import { WorkspaceScope } from '@robotelos/domain';
import { useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';

import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import { Card } from '~/components/ui/card';
import { Input } from '~/components/ui/input';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '~/components/ui/select';
import { Textarea } from '~/components/ui/textarea';

import { LabelsField } from '~/components/labels/labels-field';
import {
  parseLabelsInput,
  stringifyLabels,
} from '~/components/labels/labels-field.utils';
import { TemplateEditor } from '~/components/template-editor/template-editor';
import type { TemplateTool } from '~/components/template-editor/types';
import { buildTemplateVariablesFromContextContract } from '~/components/template-editor/utils/mastra-variables';
import pathsConfig from '~/config/paths.config';
import { extractContextDependencyPaths } from '~/workspace/[account]/_lib/extract-context-dependency-paths';
import { useWorkspacePath } from '~/workspace/[account]/_lib/use-workspace-path';

import { ConflictDialog } from '~/components/app/conflict-dialog';
import { useOptimisticLocking } from '../../../../hooks/use-optimistic-locking';
import { EditSkillFormSchema } from '../_lib/schema/edit-skill-form.schema';
import { SkillVersionWithEnvironments } from '../_lib/server/load-skill-versions';
import { updateSkillCompleteAction } from '../_lib/server/update-skill-complete-action';
import type { McpToolChoices } from '../_lib/server/load-mcp-tool-options';
import { skillChannelsForModality } from '../_lib/skill-workspace-channel-options';
import type { SkillWorkspaceChannelRow } from '../_lib/skill-workspace-channel-options';
import { McpToolSelector } from './mcp-tool-selector';
import { SkillWorkspaceChannelFields } from './skill-workspace-channel-fields';

interface EditSkillFormProps {
  skill: z.infer<typeof EditSkillFormSchema> & {
    id: string;
    version: number;
    currentVersionId?: string;
    workspaceScope?: WorkspaceScope;
    tool_ids?: string[];
  };
  versions: SkillVersionWithEnvironments[];
  workspaceChannels: SkillWorkspaceChannelRow[];
  /** The tools of the account's servers that the skill may allow. */
  toolChoices: McpToolChoices;
}

export function EditSkillForm({
  skill,
  versions,
  workspaceChannels,
  toolChoices,
}: EditSkillFormProps) {
  const { t } = useTranslation('skills');
  const skillNameFieldId = useId();
  const router = useRouter();
  const { account } = useParams<{ account: string }>();
  const [labelsInput, setLabelsInput] = useState(
    stringifyLabels(skill.features?.labels),
  );
  const workspaceSkillsPath = useWorkspacePath(pathsConfig.app.workspaceSkills);
  const currentVersionId = (skill as { current_version_id?: string | null })
    .current_version_id;
  const [selectedVersionId, setSelectedVersionId] = useState<string>(
    currentVersionId ?? versions[0]?.id ?? '',
  );

  // Find the selected version data
  const selectedVersion = versions.find((v) => v.id === selectedVersionId);
  // The tools the version allows; the whole list is stated on every save.
  const [selectedToolIds, setSelectedToolIds] = useState<string[]>(
    skill.tool_ids ?? [],
  );

  const form = useForm<z.input<typeof EditSkillFormSchema>>({
    resolver: zodResolver(EditSkillFormSchema),
    mode: 'onChange',
    reValidateMode: 'onChange',
    defaultValues: skill,
  });
  const { errors, submitCount } = form.formState;

  const [examples, setExamples] = useState<string[]>(
    skill.examples && Array.isArray(skill.examples) ? skill.examples : [''],
  );
  const examplesCount = examples.filter((e) => e.trim().length > 0).length;
  const examplesMet = examplesCount >= 5;
  // The tools the skill allows are the ones the editor offers for its instructions.
  const enabledTools: TemplateTool[] = selectedToolIds.flatMap((toolId) => {
    const tool = toolChoices.tools.find((candidate) => candidate.id === toolId);
    return tool
      ? [
          {
            id: tool.id,
            name: tool.name,
            title: tool.title,
            serverName: tool.serverName,
          },
        ]
      : [];
  });
  const contextVariables = useMemo(
    () => buildTemplateVariablesFromContextContract(),
    [],
  );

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
  } = useOptimisticLocking({
    onSave: async (
      data: z.input<typeof EditSkillFormSchema>,
      forceSave = false,
    ) => {
      return await updateSkillCompleteAction(
        account,
        {
        skill_id: skill.id,
        name: data.name,
        description: data.description ?? '',
        version: skill.version,
        instructions: data.instructions,
        modality: data.modality,
        channels: data.channels,
        examples: data.examples,
        tool_ids: selectedToolIds,
        features: {
          contextDependency: {
            requiredPaths: extractContextDependencyPaths(data.instructions),
            optionalPaths: [],
          },
          labels: parseLabelsInput(labelsInput),
        },
        },
        forceSave,
      );
    },
    onSuccess: (result) => {
      const nextVersionId =
        result &&
        typeof result === 'object' &&
        'skillVersionId' in result &&
        typeof (result as { skillVersionId?: unknown }).skillVersionId ===
          'string'
          ? (result as { skillVersionId: string }).skillVersionId
          : null;

      if (nextVersionId) {
        setSelectedVersionId(nextVersionId);
      }
      router.refresh();
    },
    onSuccessMessage: 'Skill updated successfully!',
    entityName: 'skill',
  });

  // ESC key handler
  useEffect(() => {
    const handleEscape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        router.push(workspaceSkillsPath);
      }
    };
    window.addEventListener('keydown', handleEscape);
    return () => window.removeEventListener('keydown', handleEscape);
  }, [router, workspaceSkillsPath]);

  const updateExample = (idx: number, value: string) => {
    const updated = [...examples];
    updated[idx] = value;
    setExamples(updated);
    form.setValue('examples', updated);
  };

  const addExample = () => {
    setExamples((prev) => {
      const next = [...prev, ''];
      form.setValue('examples', next);
      return next;
    });
  };

  const removeExample = (idx: number) => {
    if (examples.length === 1) return;
    const updated = examples.filter((_, i) => i !== idx);
    setExamples(updated);
    form.setValue('examples', updated);
  };

  useEffect(() => {
    const nextCurrentVersionId = currentVersionId ?? versions[0]?.id ?? '';
    if (nextCurrentVersionId && nextCurrentVersionId !== selectedVersionId) {
      setSelectedVersionId(nextCurrentVersionId);
    }
  }, [currentVersionId, versions, selectedVersionId]);

  const modality = form.watch('modality');

  useEffect(() => {
    const allowed = new Set(
      skillChannelsForModality(modality, workspaceChannels).map(
        (c) => c.channel_key,
      ),
    );
    const current = form.getValues('channels') ?? [];
    const filtered = current.filter((k) => allowed.has(k));
    if (filtered.length !== current.length) {
      form.setValue('channels', filtered, { shouldValidate: true });
    }
  }, [modality, workspaceChannels, form]);

  // Update form values when version changes
  useEffect(() => {
    if (selectedVersion) {
      form.reset({
        name: skill.name,
        description: skill.description,
        instructions: selectedVersion.instructions || '',
        modality: (selectedVersion.modality || 'text') as
          | 'text'
          | 'voice'
          | 'both',
        channels: selectedVersion.channels || [],
        examples: selectedVersion.examples || [''],
      });
      setExamples(selectedVersion.examples || ['']);
      setSelectedToolIds(selectedVersion.tool_ids ?? []);
    }
  }, [selectedVersion, skill.name, skill.description, form]);

  async function handleSubmit(values: z.input<typeof EditSkillFormSchema>) {
    const filteredExamples = (values.examples || [])
      .map((e: string) => e.trim())
      .filter(Boolean);

    // Use the optimistic locking hook
    await handleSave({
      ...values,
      examples: filteredExamples,
    });
  }

  return (
    <form
      id="skill-edit-form"
      onSubmit={form.handleSubmit(handleSubmit)}
      className="flex flex-col gap-6"
    >
      {/* Save Button */}
      <div className="justify-end flex">
        <Button
          type="submit"
          disabled={savePending}
          data-test="skill-edit-form-submit"
        >
          {savePending
            ? t('common:saving', { defaultValue: 'Saving...' })
            : t('common:save', { defaultValue: 'Save' })}
        </Button>
      </div>

      {/* Conflict Dialog */}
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

      {/* Version Selection Card */}
      <Card className="p-6">
        <h3 className="mb-4 text-lg font-semibold">Version Selection</h3>
        <div className="space-y-4">
          <p className="text-sm text-muted-foreground">
            Select which version to edit. Changes will be saved to the selected
            version.
          </p>
          <div className="flex flex-col gap-3">
            <Select
              value={selectedVersionId}
              onValueChange={setSelectedVersionId}
            >
              <SelectTrigger
                className="w-full"
                data-test="skill-edit-version-select"
              >
                <SelectValue placeholder="Select version" />
              </SelectTrigger>
              <SelectContent>
                {versions.map((version) => (
                  <SelectItem
                    key={version.id}
                    value={version.id}
                    data-test={`skill-edit-version-option-v${version.version}`}
                    data-version-id={version.id}
                  >
                    <div className="flex items-center gap-2">
                      <span>v{version.version}</span>
                      {version.id === currentVersionId && (
                        <Badge variant="secondary" className="text-xs">
                          Current
                        </Badge>
                      )}
                    </div>
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {selectedVersion && (
              <div className="text-xs text-muted-foreground">
                Status:{' '}
                <Badge
                  variant={
                    selectedVersion.status === 'published'
                      ? 'default'
                      : 'secondary'
                  }
                  className="text-xs"
                >
                  {selectedVersion.status}
                </Badge>
              </div>
            )}
          </div>
        </div>
      </Card>

      <div className="flex flex-col gap-6">
        {/* Basic Information Section */}
        <Card className="p-6">
          <h3 className="mb-4 text-lg font-semibold">
            {t('basicInformation', { defaultValue: 'Basic Information' })}
          </h3>
          <div className="space-y-4">
            <div>
              <label
                htmlFor={skillNameFieldId}
                className="mb-2 block text-sm font-medium"
              >
                {t('skillNameLabel', { defaultValue: 'Skill Name *' })}
              </label>
              <Input
                id={skillNameFieldId}
                data-test="skill-edit-name-input"
                {...form.register('name', { required: true })}
                required
                placeholder={t('skillNamePlaceholder', {
                  defaultValue: 'e.g., "Explain Bill"',
                })}
              />
              {submitCount > 0 && errors.name?.message ? (
                <span className="mt-1 block text-xs text-red-600">
                  {errors.name.message as string}
                </span>
              ) : null}
            </div>

            <div>
              <div className="mb-2 flex items-center justify-between">
                <label className="mb-2 block text-sm font-medium">
                  {t('descriptionLabel', { defaultValue: 'Description *' })}
                </label>
              </div>
              <Textarea
                {...form.register('description', { required: true })}
                required
                placeholder={t('skillDescriptionPlaceholder', {
                  defaultValue:
                    'e.g., Processes spreadsheet data and creates visual reports. Use when users mention Excel, CSV files, data analysis, or need charts.',
                })}
                rows={3}
              />
            </div>

            <div className="space-y-2">
              <label className="mb-2 block text-sm font-medium">Labels</label>
              <LabelsField value={labelsInput} onChange={setLabelsInput} />
            </div>
          </div>
        </Card>

        {/* Instructions Section */}
        <Card className="p-6">
          <h3 className="mb-4 text-lg font-semibold">Instructions</h3>
          <div>
            <div className="mb-2 flex items-center justify-between">
              <label className="text-sm font-medium">
                {t('instructionsLabel', { defaultValue: 'Instructions *' })}
              </label>
            </div>
            <TemplateEditor
              value={form.watch('instructions') || ''}
              onChange={(value) => form.setValue('instructions', value)}
              placeholder={t('skillInstructionsPlaceholder', {
                defaultValue:
                  '1. Import and validate data format\n2. Clean and normalize data\n3. Generate appropriate visualizations\n4. Provide data insights summary\n\nKeep responses concise and actionable.',
              })}
              variables={contextVariables}
              height="400px"
              availableTools={enabledTools}
            />
            <span className="text-muted-foreground mt-1 block text-xs">
              Provide detailed instructions for how the AI should handle this
              skill. Supports markdown, Handlebars, and typing{' '}
              <kbd className="bg-muted rounded px-1 py-0.5">@</kbd> to insert
              enabled tools.
            </span>

            {/* Additional Template Editor Section (if needed for separate template field) */}
            <div className="mt-6 hidden">
              <label className="mb-2 block text-sm font-medium">
                Template Editor (Handlebars)
              </label>
              <TemplateEditor
                value={form.watch('instructions') || ''}
                onChange={(value) => form.setValue('instructions', value)}
                variables={contextVariables}
                showPreview
                showMockDataEditor
                height="500px"
                placeholder="Enter Handlebars template with {{requestContext.variable}} syntax..."
                availableTools={enabledTools}
              />
              <span className="text-muted-foreground mt-1 block text-xs">
                Use Handlebars syntax with RequestContext variables. Type{' '}
                <kbd className="bg-muted rounded px-1.5 py-0.5 text-xs font-semibold">
                  {'{{ '}
                </kbd>{' '}
                to trigger autocomplete.
              </span>
            </div>
            {submitCount > 0 && errors.instructions?.message ? (
              <span className="mt-1 block text-xs text-red-600">
                {errors.instructions.message as string}
              </span>
            ) : null}
          </div>
        </Card>

        {/* Examples Section */}
        <Card className="p-6">
          <div className="mb-4 flex items-center justify-between">
            <h3 className="text-lg font-semibold">User Utterance Examples</h3>
            <span
              className={`text-xs font-semibold ${examplesMet ? 'text-green-600' : 'text-red-600'}`}
            >
              {examplesCount}/5
            </span>
          </div>
          <div>
            <label className="mb-2 block text-sm font-medium">
              {t('examplesLabel', { defaultValue: 'Examples *' })}
            </label>
            <div className="flex flex-col gap-2">
              {examples.map((example, idx) => (
                <div key={idx} className="flex items-center gap-2">
                  <Input
                    value={example}
                    onChange={(e) => updateExample(idx, e.target.value)}
                    placeholder={t('examplesPlaceholder', {
                      defaultValue: `e.g., Example ${idx + 1}`,
                    })}
                    required
                  />
                  {examples.length > 1 && (
                    <Button
                      type="button"
                      size="icon"
                      variant="ghost"
                      onClick={() => removeExample(idx)}
                      aria-label="Remove example"
                    >
                      &minus;
                    </Button>
                  )}
                </div>
              ))}
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={addExample}
                className="mt-1 w-fit"
              >
                + {t('addExampleButton', { defaultValue: 'Add Example' })}
              </Button>
            </div>
            <span
              className={`mt-1 block text-xs ${examplesMet ? 'text-green-600' : 'text-red-600'}`}
            >
              {errors.examples?.message ??
                'Provide at least 5 real-world user utterances that trigger this skill.'}
            </span>
          </div>
        </Card>

        {/* Configuration Section */}
        <Card className="p-6">
          <h3 className="mb-4 text-lg font-semibold">Configuration</h3>
          <div className="space-y-4">
            <div>
              <label className="mb-2 block text-sm font-medium">
                {t('modalityLabel', { defaultValue: 'Modality *' })}
              </label>
              <div className="flex flex-col gap-2">
                <label className="flex items-center gap-2">
                  <input
                    type="radio"
                    {...form.register('modality', { required: true })}
                    value="text"
                  />{' '}
                  Text
                </label>
                <label className="flex items-center gap-2">
                  <input
                    type="radio"
                    {...form.register('modality', { required: true })}
                    value="voice"
                  />{' '}
                  Voice
                </label>
                <label className="flex items-center gap-2">
                  <input
                    type="radio"
                    {...form.register('modality', { required: true })}
                    value="both"
                  />{' '}
                  Both
                </label>
              </div>
              {submitCount > 0 && errors.modality?.message ? (
                <span className="mt-1 block text-xs text-red-600">
                  {errors.modality.message as string}
                </span>
              ) : null}
            </div>

            <div>
              <label className="mb-2 block text-sm font-medium">
                {t('channelsLabel', {
                  defaultValue: 'Activate for Channels *',
                })}
              </label>
              <SkillWorkspaceChannelFields
                modality={modality}
                workspaceChannels={workspaceChannels}
                register={form.register}
                submitCount={submitCount}
                errors={errors}
              />
            </div>
          </div>
        </Card>

        {/* MCP Tool Selection Section */}
        <Card className="p-6">
          <h3 className="mb-4 text-lg font-semibold">Allowed MCP Tools</h3>
          <div data-test="skill-tools-selector">
            <McpToolSelector
              servers={toolChoices.servers}
              tools={toolChoices.tools}
              selectedToolIds={selectedToolIds}
              onToolsChange={setSelectedToolIds}
            />
          </div>
        </Card>
      </div>
    </form>
  );
}
