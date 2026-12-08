'use client';

import { useEffect, useMemo, useRef, useState, useTransition } from 'react';

import Link from 'next/link';
import { useParams } from 'next/navigation';

import { WorkspaceScope } from '@robotelos/domain';
import {
  Bot,
  Box,
  Brain,
  Cpu,
  ExternalLink,
  FileText,
  X,
  Zap,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { Badge } from '~/components/ui/badge';
import { Button } from '~/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '~/components/ui/card';
import { Input } from '~/components/ui/input';
import { Label } from '~/components/ui/label';
import { toast } from 'sonner';
import { Textarea } from '~/components/ui/textarea';
import { Switch } from '~/components/ui/switch';

import { ModelSelector } from '~/components/model-selector';
import {
  PromptRegistryDialog,
  SkillRegistryDialog,
} from '~/components/registry-pickers';
import pathsConfig, { createWorkspaceAccountPath } from '~/config/paths.config';
import { deepEqual } from '~/lib/utils/deep-equal';
import type { VoiceCatalogEntry } from '~/lib/voice/voice-catalog';

import { useAgentEditSession } from '../../agents/[id]/_components/agent-edit-session';
import type { AgentEditSnapshot } from '../../agents/[id]/_lib/agent-edit-session';
import { duplicatePersonalAgentAction } from '../../agents/_lib/server/actions/agent-actions';
import {
  McpToolSelector,
  type McpSelectorServer,
  type McpSelectorTool,
} from '../../skills/_components/mcp-tool-selector';
import {
  buildMcpToolVersionLabelMap,
  resolveMcpToolSelectionLabel,
} from '../_lib/mcp-tool-label';
import {
  type Agent,
  type AgentSelections,
  type PromptChoice,
  type SkillChoice,
  type SkillMcpAvailability,
} from '../_lib/agent-wire';
import { agentCardPreview } from '../_lib/agent-card';
import { EntitySelectorDialog } from './entity-selector-dialog';
import {
  VoiceLanguageTable,
  type PlatformVoiceDefaults,
  type VoiceLanguageMap,
} from './voice-language-table';

/** What the form edits: the agent as the pages hold it. */
type AgentConfig = Agent;

interface SelectionSnapshot {
  prompt: string;
  personality: string;
  skills: string[];
  subagents: string[];
  resources: string[];
  mcpTools: string[];
}

interface AIModel {
  id: string;
  current_version_id: string | null;
  name: string;
  provider: string;
  model_id: string;
  is_active: boolean | null;
}

/**
 * The page of an agent the form is drawn for (#1881). The edited state is the
 * agent's, shared by every page; a page shows only its part of it.
 */
export type AgentFormSection =
  | 'configuration'
  | 'skills'
  | 'tools'
  | 'linkedAgents'
  | 'general'
  | 'model'
  | 'runtime';

interface AgentFormProps {
  /** Which part of the agent this page shows. Configuration when omitted. */
  section?: AgentFormSection;
  configuration?: Agent | null;
  prompts?: PromptChoice[];
  personalities?: PromptChoice[];
  skills?: SkillChoice[];
  initialSelections?: AgentSelections;
  mcpServers?: McpSelectorServer[];
  /** The id of a tool here is the id of its current VERSION: that is what an agent pins. */
  mcpTools?: McpSelectorTool[];
  /** Labels of the tool versions the agent pins (and of the current ones), by version id. */
  mcpToolVersions?: Array<{
    id: string;
    mcp_tool_id: string;
    name: string;
    title: string | null;
  }>;
  selectableVoices?: readonly VoiceCatalogEntry[];
  platformVoiceDefaults?: PlatformVoiceDefaults;
}

type SelectionSource = {
  prompt_version_id?: string | null;
  personality_prompt_version_id?: string | null;
  skill_version_ids?: string[] | null;
  mcp_tool_version_ids?: string[] | null;
};

function createDefaultAgentConfig(base?: Agent | null): AgentConfig {
  const fallback: AgentConfig = {
    account_id: '',
    id: 'default',
    name: '',
    description: '',
    category: null,
    agent_scope: WorkspaceScope.Team,
    agent_visibility: 'internal',
    owner_user_id: null,
    agent_record_version: 1,
    draft_revision: 0,
    ai_model_id: null,
    ai_model_name: null,
    ai_model_provider: null,
    ai_model_identifier: null,
    temperature: 0.7,
    max_steps: 20,
    max_output_tokens: null,
    interrupt_on: {},
    voice_settings: null,
    runtime_behavior: {},
    current_release_id: null,
    version: 0,
    updated_at: null,
  };

  if (!base) {
    return fallback;
  }

  return {
    ...fallback,
    ...base,
    interrupt_on: base.interrupt_on ? { ...base.interrupt_on } : fallback.interrupt_on,
    runtime_behavior: base.runtime_behavior ?? fallback.runtime_behavior,
  };
}

/**
 * An object stored as it is typed: JSON. The text is the person's until it parses to an object; a text that does
 * not says so and changes nothing.
 */
function JsonObjectField(props: {
  id: string;
  testId: string;
  label: string;
  value: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
}) {
  const { t } = useTranslation('agent');
  const format = (value: Record<string, unknown>) =>
    Object.keys(value).length > 0 ? JSON.stringify(value, null, 2) : '';
  const [text, setText] = useState(() => format(props.value));
  const [invalid, setInvalid] = useState(false);

  // Discarding the changes (or a save that moved the value on) puts the text back to the value.
  useEffect(() => {
    try {
      const parsed = text.trim() ? JSON.parse(text) : {};
      if (!deepEqual(parsed, props.value)) setText(format(props.value));
    } catch {
      // The text is not JSON right now: the person is typing.
    }
    // The text is the person's; only a value that moved on replaces it.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [props.value]);

  return (
    <div className="space-y-2">
      <Label htmlFor={props.id}>{props.label}</Label>
      <Textarea
        id={props.id}
        data-test={props.testId}
        className="min-h-24 font-mono text-xs"
        value={text}
        aria-invalid={invalid}
        placeholder="{}"
        onChange={(event) => {
          const next = event.target.value;
          setText(next);
          try {
            const parsed: unknown = next.trim() ? JSON.parse(next) : {};
            if (
              parsed === null ||
              typeof parsed !== 'object' ||
              Array.isArray(parsed)
            ) {
              setInvalid(true);
              return;
            }
            setInvalid(false);
            props.onChange(parsed as Record<string, unknown>);
          } catch {
            setInvalid(true);
          }
        }}
      />
      {invalid ? (
        <p className="text-destructive text-xs" role="alert">
          {t('jsonObjectInvalid', {
            defaultValue: 'This is not a JSON object. It is not saved.',
          })}
        </p>
      ) : null}
    </div>
  );
}

export function AgentForm({
  section = 'configuration',
  configuration,
  prompts = [],
  personalities = [],
  skills = [],
  initialSelections,
  mcpServers = [],
  mcpTools = [],
  mcpToolVersions = [],
  selectableVoices = [],
  platformVoiceDefaults = {
    sttModel: 'elevenlabs/scribe_v2_realtime',
    ttsModel: 'elevenlabs/eleven_turbo_v2_5',
    ttsVoice: 'Xb7hH8MSUJpSbSDYk0k2',
  },
}: AgentFormProps) {
  const { t } = useTranslation('agent');
  const params = useParams<{ account: string }>();
  const [isPending, startTransition] = useTransition();

  const createSelectionSnapshot = (
    selections?: SelectionSource | AgentSelections | null,
  ): SelectionSnapshot => {
    const source = selections as SelectionSource | AgentSelections | undefined;
    return {
      prompt: source?.prompt_version_id || '',
      personality: source?.personality_prompt_version_id || '',
      skills: source?.skill_version_ids ? [...source.skill_version_ids] : [],
      subagents: [],
      resources: [],
      mcpTools: source?.mcp_tool_version_ids
        ? [...source.mcp_tool_version_ids]
        : [],
    };
  };

  /** Avoid resetting client edits when `configuration` is a new object reference with the same server identity. */
  const configurationRef = useRef(configuration);
  configurationRef.current = configuration;

  const configurationServerSyncKey = useMemo(() => {
    if (!configuration?.id) {
      return '';
    }

    return [
      configuration.id,
      String(configuration.agent_record_version),
      configuration.updated_at ?? '',
      configuration.current_release_id ?? '',
    ].join('|');
  }, [
    configuration?.id,
    configuration?.agent_record_version,
    configuration?.updated_at,
    configuration?.current_release_id,
  ]);

  // #1880: the edited state lives in the agent's edit session, in its
  // layout, so it outlives this page and is saved together with the other
  // pages' changes by the save bar. This page hands over what it loaded and
  // reads and writes the edited state there.
  const session = useAgentEditSession();
  const serverSnapshot = useMemo<AgentEditSnapshot>(() => {
    const latest = configurationRef.current;
    return {
      config: createDefaultAgentConfig(latest) as unknown as Record<
        string,
        unknown
      >,
      selections: createSelectionSnapshot(initialSelections),
      labelsInput: '',
    };
    // The server identity, not the object reference, decides (see above).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [configurationServerSyncKey, initialSelections]);

  const { register } = session;
  useEffect(() => {
    register(serverSnapshot);
  }, [register, serverSnapshot]);

  const edited = session.current ?? serverSnapshot;
  const config = edited.config as unknown as AgentConfig;
  const voiceSettings = config.voice_settings ?? {};
  const voiceLanguages = voiceSettings.languages && typeof voiceSettings.languages === 'object'
    ? voiceSettings.languages as VoiceLanguageMap
    : {};

  const savedConfig = session.saved?.config as
    | { name?: string; agent_visibility?: string }
    | undefined;
  const cardPreview = agentCardPreview({
    scope: config.agent_scope,
    name: config.name ?? '',
    visibility: config.agent_visibility === 'public' ? 'public' : 'internal',
    saved: savedConfig
      ? {
          name: savedConfig.name ?? '',
          visibility: savedConfig.agent_visibility === 'public' ? 'public' : 'internal',
        }
      : null,
  });

  const updateConfig = (updater: (prev: AgentConfig) => AgentConfig) => {
    session.update((current) => ({
      ...current,
      config: updater(
        current.config as unknown as AgentConfig,
      ) as unknown as Record<string, unknown>,
    }));
  };
  const setConfig = (
    next: AgentConfig | ((prev: AgentConfig) => AgentConfig),
  ) => updateConfig(typeof next === 'function' ? next : () => next);

  function selectionSetter<K extends keyof SelectionSnapshot>(key: K) {
    return (
      next:
        | SelectionSnapshot[K]
        | ((prev: SelectionSnapshot[K]) => SelectionSnapshot[K]),
    ) =>
      session.update((current) => ({
        ...current,
        selections: {
          ...current.selections,
          [key]:
            typeof next === 'function'
              ? (next as (prev: SelectionSnapshot[K]) => SelectionSnapshot[K])(
                  current.selections[key],
                )
              : next,
        },
      }));
  }

  const selectedPromptVersionId = edited.selections.prompt;
  const setSelectedPromptVersionId = selectionSetter('prompt');
  const selectedPersonalityPromptVersionId = edited.selections.personality;
  const setSelectedPersonalityPromptVersionId = selectionSetter('personality');
  const selectedSkillVersionIds = edited.selections.skills;
  const setSelectedSkillVersionIds = selectionSetter('skills');
  const selectedMcpToolIds = edited.selections.mcpTools;
  const setSelectedMcpToolIds = selectionSetter('mcpTools');
  const changeMcpTools = (toolIds: string[]) =>
    setSelectedMcpToolIds(toolIds);

  // The session decides which pages hold changes; this page only needs to
  // know whether there are any.
  const isDirty = session.pages.length > 0;
  const savePending = session.saving;

  // Enter in a field saves, as the save bar does: everything at once.
  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (isDirty) session.save();
  };

  // Helper to find prompt name
  const selectedPrompt = useMemo(() => {
    if (!selectedPromptVersionId) return null;
    return prompts.find((p) =>
      p.versions.some((v) => v.id === selectedPromptVersionId),
    );
  }, [selectedPromptVersionId, prompts]);
  const selectedPromptVersion = useMemo(() => {
    if (!selectedPrompt || !selectedPromptVersionId) return null;
    return (
      selectedPrompt.versions.find(
        (version) => version.id === selectedPromptVersionId,
      ) || null
    );
  }, [selectedPrompt, selectedPromptVersionId]);
  const selectedPromptHref = useMemo(() => {
    if (!selectedPrompt || !selectedPromptVersionId || !params.account)
      return null;
    const basePath = createWorkspaceAccountPath(
      pathsConfig.app.workspacePrompt.replace(':id', selectedPrompt.id),
      params.account,
    );
    return `${basePath}?versionId=${selectedPromptVersionId}`;
  }, [selectedPrompt, selectedPromptVersionId, params.account]);

  const selectedPersonality = useMemo(() => {
    if (!selectedPersonalityPromptVersionId) return null;
    return personalities.find((personality) =>
      personality.versions.some(
        (version) => version.id === selectedPersonalityPromptVersionId,
      ),
    );
  }, [personalities, selectedPersonalityPromptVersionId]);

  const selectedPersonalityVersion = useMemo(() => {
    if (!selectedPersonality || !selectedPersonalityPromptVersionId)
      return null;
    return (
      selectedPersonality.versions.find(
        (version) => version.id === selectedPersonalityPromptVersionId,
      ) || null
    );
  }, [selectedPersonality, selectedPersonalityPromptVersionId]);

  const selectedPersonalityHref = useMemo(() => {
    if (
      !selectedPersonality ||
      !selectedPersonalityPromptVersionId ||
      !params.account
    )
      return null;
    const basePath = createWorkspaceAccountPath(
      pathsConfig.app.workspacePersonality.replace(
        ':id',
        selectedPersonality.id,
      ),
      params.account,
    );
    return `${basePath}?versionId=${selectedPersonalityPromptVersionId}`;
  }, [selectedPersonality, selectedPersonalityPromptVersionId, params.account]);

  // Helper to get selected skills count
  const selectedSkillsCount = selectedSkillVersionIds.length;
  const selectedMcpToolsCount = selectedMcpToolIds.length;

  const mcpToolVersionLabelById = useMemo(
    () => buildMcpToolVersionLabelMap(mcpToolVersions),
    [mcpToolVersions],
  );

  const handleCreatePersonalCopy = () => {
    if (!config.id || config.id === 'default' || !params.account) {
      toast.error(
        t('personalCopyUnavailable', {
          defaultValue:
            'This agent must be saved before creating a personal copy.',
        }),
      );
      return;
    }

    if (isDirty) {
      toast.error(
        t('saveBeforePersonalCopy', {
          defaultValue:
            'Save this shared agent first, then create your personal copy so the clone includes the latest changes.',
        }),
      );
      return;
    }

    startTransition(async () => {
      try {
        const result = await duplicatePersonalAgentAction(params.account, {
          id: config.id,
        });
        if (!result.success) {
          throw new Error(result.message);
        }
        const nextAgentId = result.agentId ?? null;

        if (!nextAgentId) {
          throw new Error('Failed to create a personal copy of this agent.');
        }

        // The copy is made for its own tool connections, so it opens on the
        // Tools page, where the person was (#1345).
        const nextPath = `${createWorkspaceAccountPath(
          pathsConfig.app.workspaceAgent,
          params.account,
        ).replace(':id', nextAgentId)}/tools`;

        toast.success(
          t('personalCopyCreated', {
            defaultValue: 'Personal copy created. Redirecting...',
          }),
        );
        window.location.assign(nextPath);
      } catch (error) {
        const message =
          error instanceof Error
            ? error.message
            : t('personalCopyError', {
                defaultValue: 'Failed to create personal copy',
              });
        toast.error(message);
      }
    });
  };

  return (
    <form onSubmit={handleSubmit} className="flex flex-col gap-6">
      {/* No save button here: the save bar above the page saves this
          page's changes with every other page's (#1880). */}

      <div className="space-y-6">
        <>
          {section === 'general' ? (
            <>
              {/* Identity Section */}
              <Card>
                <CardHeader>
                  <CardTitle className="flex items-center gap-2">
                    <Bot className="h-5 w-5" />
                    {t('identity', { defaultValue: 'Identity' })}
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-4">
                  <div className="grid grid-cols-1 gap-4">
                    <div className="space-y-2">
                      <Label htmlFor="name">
                        {t('agentNameLabel', { defaultValue: 'Agent Name' })}
                      </Label>
                      <Input
                        id="name"
                        data-test="agent-edit-name-input"
                        value={config.name || ''}
                        readOnly
                        aria-describedby="agent-name-fixed"
                        maxLength={64}
                        autoComplete="off"
                      />
                      <p
                        id="agent-name-fixed"
                        className="text-xs text-muted-foreground"
                        data-test="agent-name-fixed"
                      >
                        {t('agentNameFixedDesc', {
                          defaultValue:
                            'The name never changes: it is how other systems address this agent. Make a new agent to use another name.',
                        })}
                      </p>
                    </div>
                    <div className="space-y-2">
                      <Label htmlFor="description">
                        {t('descriptionLabel', { defaultValue: 'Description' })}
                      </Label>
                      <Input
                        id="description"
                        data-test="agent-description-input"
                        value={config.description || ''}
                        onChange={(e) =>
                          updateConfig((prev) => ({
                            ...prev,
                            description: e.target.value,
                          }))
                        }
                        placeholder={t('descriptionPlaceholder', {
                          defaultValue: 'Short description',
                        })}
                      />
                    </div>
                    <div className="space-y-2">
                      <Label htmlFor="category">
                        {t('agentCategoryLabel', { defaultValue: 'Category' })}
                      </Label>
                      <Input
                        id="category"
                        value={config.category || ''}
                        onChange={(e) =>
                          updateConfig((prev) => ({
                            ...prev,
                            category: e.target.value,
                          }))
                        }
                        placeholder={t('agentCategoryPlaceholder', {
                          defaultValue: 'e.g. testing, support',
                        })}
                        maxLength={64}
                      />
                    </div>
                    <div className="space-y-2">
                      <div className="flex items-start justify-between gap-4 rounded-md border p-3">
                        <div className="space-y-1">
                          <Label htmlFor="agent-visibility">
                            {t('agentVisibilityLabel', { defaultValue: 'Visibility' })}
                          </Label>
                          <p className="text-xs text-muted-foreground">
                            {t('agentVisibilityOfferDesc', {
                              defaultValue:
                                'A public agent is offered to other systems through A2A. Its card shows the name, the description and the arguments, never the instructions.',
                            })}
                          </p>
                        </div>
                        <div className="flex items-center gap-2">
                          <span className="text-sm">
                            {config.agent_visibility === 'public'
                              ? t('agentVisibilityPublic', { defaultValue: 'Public' })
                              : t('agentVisibilityInternal', { defaultValue: 'Internal' })}
                          </span>
                          <Switch
                            id="agent-visibility"
                            data-test="agent-visibility-switch"
                            aria-label={t('agentVisibilityPublic', { defaultValue: 'Public' })}
                            checked={config.agent_visibility === 'public'}
                            disabled={cardPreview.state === 'personal'}
                            onCheckedChange={(checked) =>
                              updateConfig((prev) => ({
                                ...prev,
                                agent_visibility: checked ? 'public' : 'internal',
                              }))
                            }
                          />
                        </div>
                      </div>
                      {cardPreview.state === 'personal' ? (
                        <p className="text-xs text-muted-foreground" data-test="agent-card-personal">
                          {t('agentCardPersonal', {
                            defaultValue:
                              'A personal agent is never deployed, so it cannot be offered through A2A. Make a team copy first.',
                          })}
                        </p>
                      ) : null}
                      {cardPreview.state === 'unsaved' ? (
                        <p className="text-xs text-muted-foreground" data-test="agent-card-unsaved">
                          {t('agentCardUnsaved', {
                            defaultValue: 'Save the changes to offer this agent. The card follows the next release.',
                          })}
                        </p>
                      ) : null}
                      {cardPreview.state === 'public' ? (
                        <div className="space-y-1 text-xs text-muted-foreground" data-test="agent-card-public">
                          <p>
                            {t('agentCardPublic', {
                              defaultValue:
                                'Offered from the next release that is created and served. A change of the name or the description reaches the card the same way; to withdraw it, make the agent internal and create a release.',
                            })}
                          </p>
                          {cardPreview.path ? (
                            <p>
                              <span>{t('agentCardPath', { defaultValue: 'Card' })}: </span>
                              <code className="break-all" data-test="agent-card-path">
                                {cardPreview.path}
                              </code>
                            </p>
                          ) : null}
                        </div>
                      ) : null}
                    </div>
                  </div>
                </CardContent>
              </Card>
            </>
          ) : null}

          {section === 'configuration' ? (
            <>
              {/* System Prompt Section */}
              <Card>
                <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
                  <div className="space-y-1">
                    <CardTitle className="flex items-center gap-2">
                      <Brain className="h-5 w-5" />
                      {t('systemPrompt', { defaultValue: 'System Prompt' })}
                    </CardTitle>
                    <CardDescription>
                      {t('systemPromptDesc', {
                        defaultValue:
                          'Define how the agent behaves and responds',
                      })}
                    </CardDescription>
                  </div>
                  <div className="flex items-center gap-2">
                    {selectedPromptHref && (
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-8 px-3"
                        asChild
                      >
                        <Link href={selectedPromptHref}>
                          <ExternalLink className="mr-1 h-3.5 w-3.5" />
                          {t('edit', { defaultValue: 'Edit' })}
                        </Link>
                      </Button>
                    )}
                    <PromptRegistryDialog
                      selectedPromptVersionId={selectedPromptVersionId}
                      onSelectPromptVersion={setSelectedPromptVersionId}
                      initialItems={prompts}
                      triggerFullWidth={false}
                      triggerClassName="h-8 px-3"
                      triggerLabel={
                        selectedPromptVersionId
                          ? t('change', { defaultValue: 'Change' })
                          : t('select', { defaultValue: 'Select' })
                      }
                      title={t('selectPrompt', {
                        defaultValue: 'Select System Prompt',
                      })}
                      description={t('systemPromptDesc', {
                        defaultValue:
                          'Define how the agent behaves and responds',
                      })}
                    />
                  </div>
                </CardHeader>
                <CardContent>
                  <div className="bg-muted/30 rounded-lg border p-4">
                    {selectedPromptVersionId ? (
                      <div className="space-y-3">
                        <Link
                          href={selectedPromptHref || '#'}
                          className="group focus-visible:ring-primary/60 block rounded-md outline-none focus-visible:ring-2"
                        >
                          <div className="group-hover:bg-accent/40 flex items-start gap-3 rounded-md p-2 transition-colors">
                            <FileText className="text-primary mt-0.5 h-5 w-5" />
                            <div>
                              <p className="text-sm font-medium">
                                {selectedPrompt?.name ||
                                  t('promptVersion', {
                                    defaultValue: 'Selected Prompt Version',
                                  })}
                              </p>
                              {selectedPromptVersion ? (
                                <p className="text-muted-foreground mt-1 text-xs">
                                  v{selectedPromptVersion.version}
                                </p>
                              ) : null}
                            </div>
                          </div>
                        </Link>

                        <div className="space-y-1">
                          <p className="text-muted-foreground text-xs font-medium">
                            {t('promptContentPreview', {
                              defaultValue: 'Prompt Content (read-only)',
                            })}
                          </p>
                          <div className="bg-background/60 max-h-64 overflow-auto rounded-md border p-3 font-mono text-xs leading-6 whitespace-pre-wrap">
                            {selectedPromptVersion?.content?.trim()
                              ? selectedPromptVersion.content
                              : t('noPromptContent', {
                                  defaultValue:
                                    'No prompt content available for this version.',
                                })}
                          </div>
                        </div>
                      </div>
                    ) : (
                      <div className="text-muted-foreground py-6 text-center text-sm">
                        {t('noPromptSelected', {
                          defaultValue:
                            'No system prompt selected. The agent will use default behaviors.',
                        })}
                      </div>
                    )}
                  </div>
                </CardContent>
              </Card>
            </>
          ) : null}

          {section === 'configuration' ? (
            <>
              {/* Personality */}
              <Card>
                <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
                  <div className="space-y-1">
                    <CardTitle className="flex items-center gap-2">
                      <Bot className="h-5 w-5" />
                      {t('personalityTitle', { defaultValue: 'Personality' })}
                    </CardTitle>
                    <CardDescription>
                      {t('personalityDescription', {
                        defaultValue:
                          'Optional reusable personality (tone, style) combined with the system prompt at runtime.',
                      })}
                    </CardDescription>
                  </div>
                  <div className="flex items-center gap-2">
                    {selectedPersonalityHref && (
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-8 px-3"
                        asChild
                      >
                        <Link href={selectedPersonalityHref}>
                          <ExternalLink className="mr-1 h-3.5 w-3.5" />
                          {t('edit', { defaultValue: 'Edit' })}
                        </Link>
                      </Button>
                    )}
                    <PromptRegistryDialog
                      promptType="personality"
                      selectedPromptVersionId={
                        selectedPersonalityPromptVersionId
                      }
                      onSelectPromptVersion={
                        setSelectedPersonalityPromptVersionId
                      }
                      initialItems={personalities}
                      triggerFullWidth={false}
                      triggerClassName="h-8 px-3"
                      triggerLabel={
                        selectedPersonalityPromptVersionId
                          ? t('change', { defaultValue: 'Change' })
                          : t('select', { defaultValue: 'Select' })
                      }
                      title={t('selectPersonality', {
                        defaultValue: 'Select Personality',
                      })}
                      description={t('personalityDescription', {
                        defaultValue:
                          'Optional reusable personality (tone, style) combined with the system prompt at runtime.',
                      })}
                    />
                  </div>
                </CardHeader>
                <CardContent>
                  {selectedPersonalityPromptVersionId ? (
                    <div className="space-y-3">
                      <Link
                        href={selectedPersonalityHref || '#'}
                        className="group focus-visible:ring-primary/60 block rounded-md outline-none focus-visible:ring-2"
                      >
                        <div className="group-hover:bg-accent/40 flex items-start gap-3 rounded-md p-2 transition-colors">
                          <Bot className="text-primary mt-0.5 h-5 w-5" />
                          <div>
                            <p className="text-sm font-medium">
                              {selectedPersonality?.name ||
                                t('personalitySelected', {
                                  defaultValue: 'Selected Personality',
                                })}
                            </p>
                            {selectedPersonalityVersion ? (
                              <p className="text-muted-foreground mt-1 text-xs">
                                v{selectedPersonalityVersion.version}
                              </p>
                            ) : null}
                          </div>
                        </div>
                      </Link>

                      <div className="space-y-1">
                        <p className="text-muted-foreground text-xs font-medium">
                          {t('personalityContentPreview', {
                            defaultValue: 'Personality Text (read-only)',
                          })}
                        </p>
                        <div className="bg-background/60 max-h-64 overflow-auto rounded-md border p-3 font-mono text-xs leading-6 whitespace-pre-wrap">
                          {selectedPersonalityVersion?.content?.trim()
                            ? selectedPersonalityVersion.content
                            : t('noPersonalityContent', {
                                defaultValue:
                                  'No personality content available for this version.',
                              })}
                        </div>
                      </div>
                    </div>
                  ) : (
                    <p className="text-muted-foreground text-sm italic">
                      {t('noPersonalitySelected', {
                        defaultValue:
                          'No personality selected. The agent will use only the system prompt.',
                      })}
                    </p>
                  )}
                </CardContent>
              </Card>
            </>
          ) : null}
        </>

        <>
          {section === 'model' ? (
            <>
              {/* AI Model Config */}
              <Card>
                <CardHeader>
                  <CardTitle className="flex items-center gap-2 text-base">
                    <Cpu className="size-4" />
                    {t('modelConfiguration', {
                      defaultValue: 'Model Configuration',
                    })}
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-4">
                  <div className="space-y-2">
                    <Label className="text-muted-foreground text-xs font-semibold tracking-wider uppercase">
                      {t('aiModelLabel', { defaultValue: 'Model' })}
                    </Label>
                    <ModelSelector
                      selectedModelId={config.ai_model_id || ''}
                      onModelChange={(modelId: string, modelInfo: AIModel) => {
                        setConfig({
                          ...config,
                          ai_model_id: modelId,
                          ai_model_name: modelInfo.name,
                          ai_model_provider: modelInfo.provider,
                          ai_model_identifier: modelInfo.model_id,
                        });
                      }}
                    />
                  </div>

                  <div className="space-y-4 border-t pt-4">
                    <div className="space-y-2">
                      <div className="flex justify-between">
                        <Label className="text-xs" htmlFor="temperature">
                          {t('temperatureLabel', {
                            defaultValue: 'Temperature',
                          })}
                        </Label>
                        <span className="text-xs text-muted-foreground">
                          {config.temperature}
                        </span>
                      </div>
                      <Input
                        id="temperature"
                        type="number"
                        min="0"
                        max="2"
                        step="0.1"
                        className="h-8"
                        value={config.temperature || 0.7}
                        onChange={(e) =>
                          setConfig({
                            ...config,
                            temperature: parseFloat(e.target.value) || 0.7,
                          })
                        }
                      />
                    </div>

                    <div className="space-y-2">
                      <div className="flex justify-between">
                        <Label className="text-xs" htmlFor="max_steps">
                          {t('maxStepsLabel', { defaultValue: 'Max Steps' })}
                        </Label>
                        <span className="text-xs text-muted-foreground">
                          {config.max_steps}
                        </span>
                      </div>
                      <Input
                        id="max_steps"
                        type="number"
                        min="1"
                        max="50"
                        className="h-8"
                        value={config.max_steps || 20}
                        onChange={(e) =>
                          setConfig({
                            ...config,
                            max_steps: parseInt(e.target.value) || 20,
                          })
                        }
                      />
                    </div>
                  </div>
                </CardContent>
              </Card>
            </>
          ) : null}

          {section === 'runtime' ? (
            <section className="space-y-4 rounded-lg border p-4">
              <div className="space-y-1.5">
                <h3 className="flex items-center gap-2 text-base font-semibold">
                  <Zap className="size-4" />
                  {t('runtimeSettingsTitle', {
                    defaultValue: 'Runtime settings',
                  })}
                </h3>
                <p className="text-sm text-muted-foreground">
                  {t('runtimeStoredDescription', {
                    defaultValue:
                      'Voice settings, runtime behavior and the tools that need a human approval are stored with the agent release as JSON objects. Nothing acts on them yet.',
                  })}
                </p>
              </div>

              <div className="space-y-3 border-t pt-4">
                <div className="space-y-0.5">
                  <div className="text-sm font-medium">{t('voiceLanguages')}</div>
                  <p className="text-xs text-muted-foreground">{t('voiceLanguagesDesc')}</p>
                </div>
                <VoiceLanguageTable
                  value={voiceLanguages}
                  defaultLanguage={typeof voiceSettings.defaultLanguage === 'string' ? voiceSettings.defaultLanguage : undefined}
                  selectableVoices={selectableVoices}
                  platformDefaults={platformVoiceDefaults}
                  onChange={(languages) => updateConfig((prev) => ({
                    ...prev,
                    voice_settings: { ...(prev.voice_settings ?? {}), languages },
                  }))}
                  onDefaultLanguageChange={(defaultLanguage) => updateConfig((prev) => ({
                    ...prev,
                    voice_settings: { ...(prev.voice_settings ?? {}), defaultLanguage },
                  }))}
                />
                <div className="flex items-center justify-between gap-4 border-t pt-4">
                  <div className="space-y-0.5">
                    <div className="text-sm font-medium">{t('midCallLanguageSwitch')}</div>
                    <p className="text-xs text-muted-foreground">{t('midCallLanguageSwitchDesc')}</p>
                  </div>
                  <Switch
                    aria-label={t('midCallLanguageSwitch')}
                    checked={voiceSettings.midCallLanguageSwitch === true}
                    onCheckedChange={(checked) => updateConfig((prev) => ({
                      ...prev,
                      voice_settings: { ...(prev.voice_settings ?? {}), midCallLanguageSwitch: checked },
                    }))}
                  />
                </div>
              </div>
              <JsonObjectField
                id="runtime-behavior"
                testId="agent-runtime-behavior-input"
                label={t('runtimeBehaviorLabel', {
                  defaultValue: 'Runtime behavior',
                })}
                value={config.runtime_behavior ?? {}}
                onChange={(next) =>
                  updateConfig((prev) => ({ ...prev, runtime_behavior: next }))
                }
              />
              <JsonObjectField
                id="interrupt-on"
                testId="agent-interrupt-on-input"
                label={t('interruptOnLabel', {
                  defaultValue: 'Human approval per tool',
                })}
                value={config.interrupt_on ?? {}}
                onChange={(next) =>
                  updateConfig((prev) => ({ ...prev, interrupt_on: next }))
                }
              />
            </section>
          ) : null}

          {section === 'skills' ? (
            <Card>
              <CardContent className="space-y-6">
                {/* Skills */}
                <div className="space-y-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <Box className="text-muted-foreground h-4 w-4" />
                    <Label className="font-medium">
                      {t('skills', { defaultValue: 'Skills' })}
                    </Label>
                    <Badge variant="outline" className="text-[10px]">
                      {selectedSkillsCount}
                    </Badge>
                    <SkillRegistryDialog
                      selectedSkillVersionIds={selectedSkillVersionIds}
                      onSkillVersionChange={setSelectedSkillVersionIds}
                      initialItems={skills}
                      triggerFullWidth={false}
                      triggerClassName="h-8 px-3"
                      triggerLabel={t('manage', { defaultValue: 'Manage' })}
                      title={t('manageSkills', {
                        defaultValue: 'Manage Skills',
                      })}
                      description={t('skillsDescription', {
                        defaultValue:
                          'Attach existing skills to extend this agent.',
                      })}
                    />
                  </div>

                  <div className="flex flex-wrap gap-2">
                    {selectedSkillVersionIds.length > 0 ? (
                      selectedSkillVersionIds.map((id) => {
                        const skill = skills.find((s) =>
                          s.versions.some((v) => v.id === id),
                        );
                        const version = skill?.versions.find(
                          (v) => v.id === id,
                        );
                        const label = skill?.name ?? id.slice(0, 8);
                        const toolCount = version?.mcpToolCount ?? 0;
                        const mcpAvailability: SkillMcpAvailability =
                          version?.mcpAvailability ??
                          (toolCount === 0 ? 'none' : 'issue');
                        return (
                          <Badge
                            key={id}
                            variant="secondary"
                            className="inline-flex max-w-full items-center gap-0.5 py-0.5 pr-0.5 pl-2 text-xs"
                          >
                            {toolCount > 0 ? (
                              <span
                                className={`inline-block h-1.5 w-1.5 shrink-0 rounded-full ${
                                  mcpAvailability === 'ready'
                                    ? 'bg-emerald-500'
                                    : 'bg-amber-500'
                                }`}
                                title={
                                  mcpAvailability === 'ready'
                                    ? t('skillMcpStatusReady')
                                    : t('skillMcpStatusIssue')
                                }
                              />
                            ) : null}
                            <span className="min-w-0 truncate">
                              {t('skillVersionBadge', {
                                name: label,
                                count: toolCount,
                              })}
                            </span>
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon"
                              className="text-muted-foreground hover:text-foreground h-6 w-6 shrink-0 rounded-sm"
                              aria-label={t('removeSkill', { name: label })}
                              onClick={() =>
                                setSelectedSkillVersionIds((prev) =>
                                  prev.filter((vid) => vid !== id),
                                )
                              }
                            >
                              <X className="h-3.5 w-3.5" aria-hidden />
                            </Button>
                          </Badge>
                        );
                      })
                    ) : (
                      <span className="text-muted-foreground text-xs italic">
                        No skills enabled
                      </span>
                    )}
                  </div>
                </div>
              </CardContent>
            </Card>
          ) : null}

          {section === 'tools' ? (
            <Card>
              <CardContent className="space-y-6">
                {/* MCP Tools */}
                <div className="space-y-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <Zap className="text-muted-foreground h-4 w-4" />
                    <Label className="font-medium">
                      {t('tools', { defaultValue: 'MCP Tools' })}
                    </Label>
                    <Badge variant="outline" className="text-[10px] uppercase">
                      {config.agent_scope === WorkspaceScope.Personal
                        ? t('agentScopePersonal', {
                            defaultValue: 'Personal',
                          })
                        : t('agentScopeTeam', {
                            defaultValue: 'Team',
                          })}
                    </Badge>
                    <Badge variant="outline" className="text-[10px]">
                      {selectedMcpToolsCount}
                    </Badge>
                    <EntitySelectorDialog
                      title={t('manageTools', {
                        defaultValue: 'Manage MCP Tools',
                      })}
                      triggerLabel={t('manage', { defaultValue: 'Manage' })}
                      selectedCount={selectedMcpToolsCount}
                      triggerFullWidth={false}
                      triggerClassName="h-8 px-3"
                    >
                      <McpToolSelector
                        servers={mcpServers}
                        tools={mcpTools}
                        selectedToolIds={selectedMcpToolIds}
                        onToolsChange={changeMcpTools}
                      />
                    </EntitySelectorDialog>
                  </div>

                  <p className="text-xs text-muted-foreground">
                    {config.agent_scope === WorkspaceScope.Personal
                      ? t('personalMcpToolsDescription', {
                          defaultValue:
                            'A personal agent is yours alone. It can pin any prompt and skill of the project.',
                        })
                      : t('teamMcpToolsDescription', {
                          defaultValue:
                            'A team agent can pin only team prompts and skills. Create a personal copy to use your personal ones.',
                        })}
                  </p>

                  {config.agent_scope === WorkspaceScope.Team ? (
                    <div className="flex flex-wrap items-center gap-2">
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={handleCreatePersonalCopy}
                        disabled={savePending || isPending}
                        data-test="create-personal-copy-button"
                      >
                        {t('createPersonalCopy', {
                          defaultValue: 'Create Personal Copy',
                        })}
                      </Button>

                      <span className="text-xs text-muted-foreground">
                        {t('createPersonalCopyDescription', {
                          defaultValue:
                            'Use a personal copy to try your own prompts and skills without changing the shared agent.',
                        })}
                      </span>
                    </div>
                  ) : null}

                  <div className="flex flex-wrap gap-2">
                    {selectedMcpToolIds.length > 0 ? (
                      selectedMcpToolIds.map((id) => {
                        const label = resolveMcpToolSelectionLabel(
                          id,
                          mcpTools.map((tool) => ({
                            id: tool.id,
                            name: tool.name,
                            title: tool.title ?? null,
                            current_version_id: tool.id,
                          })),
                          mcpToolVersionLabelById,
                        );
                        return (
                          <Badge
                            key={id}
                            variant="secondary"
                            className="inline-flex max-w-full items-center gap-0.5 py-0.5 pr-0.5 pl-2 text-xs"
                          >
                            <span className="min-w-0 truncate">{label}</span>
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon"
                              className="text-muted-foreground hover:text-foreground h-6 w-6 shrink-0 rounded-sm"
                              aria-label={t('removeMcpTool', { name: label })}
                              onClick={() =>
                                setSelectedMcpToolIds((prev) =>
                                  prev.filter((vid) => vid !== id),
                                )
                              }
                            >
                              <X className="h-3.5 w-3.5" aria-hidden />
                            </Button>
                          </Badge>
                        );
                      })
                    ) : (
                      <span className="text-muted-foreground text-xs italic">
                        No tools enabled
                      </span>
                    )}
                  </div>
                </div>
              </CardContent>
            </Card>
          ) : null}
        </>
      </div>
    </form>
  );
}
