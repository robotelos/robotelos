// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The mapping between the agent pages and the Platform API (the REST JSON of the Agents service in
// api/proto/robotelos/controlplane/v1/platform.proto). The pages use snake case field names;
// the API speaks camel case and leaves out empty fields. An agent is three things there: its record (name, description,
// category, scope; locked by `version`), its working draft (the spec; locked by `revision`) and its numbered
// releases. The draft pins VERSION ids (model, prompt, personality, skills) and, for every MCP server it
// uses, one server version with the names of the tools used. Pure functions, so they are unit tested.

import { WorkspaceScope } from '@robotelos/domain';
import type {
  AgentDependencyComparisonItem,
  AgentReleaseForComparison,
} from '@robotelos/application/agent-release-comparison';

import type { WorkingDraftStateView } from './working-draft-card';

type Struct = Record<string, unknown>;

/** The record of an agent. */
export interface ApiAgent {
  id: string;
  name: string;
  description?: string;
  category?: string;
  scope?: string;
  /** internal (the default) or public: a public team agent is offered through A2A from its next release. */
  visibility?: string;
  ownerUserId?: string;
  /** The latest created release; empty until the first one exists. */
  currentReleaseId?: string;
  /** The lock of the record: it moves with every change of the draft and every release created, not with a rename. */
  version: number;
  createTime?: string;
  updateTime?: string;
}

/** The version of one MCP server a draft pins, and the tools it uses from the catalog of that version. */
export interface ApiMcpServerPin {
  serverId: string;
  /** Empty on input: the version the draft already pins for the server, else its current version. */
  serverVersionId?: string;
  tools?: string[];
  serverName?: string;
  serverVersion?: number;
}

/** Which pinned tool carries out a product capability. The pages do not edit it; a save keeps it. */
export interface ApiAgentCapability {
  capability: string;
  serverId: string;
  tool: string;
  access: string;
  input?: Record<string, string>;
  output?: Record<string, string>;
}

/** The editable content of an agent: what the draft holds and a release freezes. */
export interface ApiAgentSpec {
  modelVersionId: string;
  promptVersionId?: string;
  personalityVersionId?: string;
  temperature?: number;
  maxSteps?: number;
  maxOutputTokens?: number;
  executionType?: string;
  /** The enum name ("AGENT_STRATEGY_REACT"). The server takes an omitted one as goal_task. */
  strategy?: string;
  interruptOn?: Struct;
  runtimeBehavior?: Struct;
  voiceSettings?: Struct;
  guardrailsInput?: unknown[];
  guardrailsOutput?: unknown[];
  skillVersionIds?: string[];
  subAgentReleaseIds?: string[];
  mcpServers?: ApiMcpServerPin[];
  capabilities?: ApiAgentCapability[];
}

export interface ApiAgentDraft {
  agentId: string;
  /** An int64, so the gateway writes it as a string; a new draft is at 0, which the gateway leaves out. */
  revision?: string | number;
  /** The draft holds changes no release has taken. */
  changedSinceVersion?: boolean;
  spec?: ApiAgentSpec;
}

/** A numbered, immutable release of an agent. */
export interface ApiAgentRelease {
  id: string;
  agentId?: string;
  number: number;
  /** published, preview or retired. */
  status?: string;
  digest?: string;
  publishTime?: string;
  /** The canonical JSON text the digest covers. Only the read of one release fills it. */
  artifact?: string;
}

const scopeOf = (value?: string) => (value === 'personal' ? WorkspaceScope.Personal : WorkspaceScope.Team);
const isEmpty = (value?: Struct | null) => !value || Object.keys(value).length === 0;

/** The revision of a draft as a number: the lock UpdateAgentDraft and CreateAgentRelease name. */
export function draftRevision(draft: Pick<ApiAgentDraft, 'revision'>): number {
  const revision = Number(draft.revision ?? 0);
  return Number.isFinite(revision) ? revision : 0;
}

// ---- A pinned tool, as the pages hold it ----

// The pages hold one id per selected tool. The API pins a server version and names tools, so the id of a selection
// is the server and the name of the tool. A server id is a UUID and has no colon; a tool name may have one.

export function toolPinKey(serverId: string, toolName: string): string {
  return `${serverId}:${toolName}`;
}

export function parseToolPinKey(key: string): { serverId: string; toolName: string } | null {
  const at = key.indexOf(':');
  if (at <= 0 || at === key.length - 1) return null;
  return { serverId: key.slice(0, at), toolName: key.slice(at + 1) };
}

/** The server pins of a selection: one per server, in the order the servers were first selected, without a version. */
export function toServerPins(toolKeys: readonly string[]): ApiMcpServerPin[] {
  const pins = new Map<string, string[]>();
  for (const key of toolKeys) {
    const parsed = parseToolPinKey(key);
    if (!parsed) continue;
    const tools = pins.get(parsed.serverId) ?? [];
    if (!tools.includes(parsed.toolName)) tools.push(parsed.toolName);
    pins.set(parsed.serverId, tools);
  }
  return [...pins].map(([serverId, tools]) => ({ serverId, tools }));
}

export type AgentVisibility = 'internal' | 'public';

/** Public only when the API says so: anything else is internal, the default. */
export function visibilityOf(value: string | undefined): AgentVisibility {
  return value === 'public' ? 'public' : 'internal';
}

/** The agent as the pages hold it: what the form edits plus what the server keeps track of. */
export interface Agent {
  id: string;
  account_id: string;
  name: string;
  description: string | null;
  category: string | null;
  agent_scope: WorkspaceScope;
  /** public or internal, as the record states it. */
  agent_visibility: AgentVisibility;
  owner_user_id: string | null;
  /** The lock of the record (Agent.version). */
  agent_record_version: number;
  /** The lock of the draft (AgentDraft.revision). */
  draft_revision: number;
  /** The id of the VERSION of the model the draft pins. */
  ai_model_id: string | null;
  ai_model_name: string | null;
  ai_model_provider: string | null;
  ai_model_identifier: string | null;
  temperature: number;
  max_steps: number;
  max_output_tokens: number | null;
  interrupt_on: Struct;
  voice_settings: Struct | null;
  runtime_behavior: Struct;
  /** The latest created release and its number; null and 0 until the first one exists. */
  current_release_id: string | null;
  version: number;
  updated_at: string | null;
}

/** What the record and the draft do not say: the number of the latest release and the name of the pinned model. */
export interface AgentExtras {
  latestReleaseNumber?: number;
  model?: { name: string; provider?: string; identifier?: string } | null;
}

export function toAgent(agent: ApiAgent, draft: ApiAgentDraft, accountId: string, extras: AgentExtras = {}): Agent {
  const spec = draft.spec ?? { modelVersionId: '' };
  return {
    id: agent.id,
    account_id: accountId,
    name: agent.name,
    description: agent.description ?? '',
    category: agent.category ?? '',
    agent_scope: scopeOf(agent.scope),
    agent_visibility: visibilityOf(agent.visibility),
    owner_user_id: agent.ownerUserId || null,
    agent_record_version: agent.version,
    draft_revision: draftRevision(draft),
    ai_model_id: spec.modelVersionId || null,
    ai_model_name: extras.model?.name ?? null,
    ai_model_provider: extras.model?.provider ?? null,
    ai_model_identifier: extras.model?.identifier ?? null,
    temperature: spec.temperature ?? 0.7,
    max_steps: spec.maxSteps ?? 20,
    max_output_tokens: spec.maxOutputTokens ?? null,
    interrupt_on: spec.interruptOn ?? {},
    voice_settings: isEmpty(spec.voiceSettings) ? null : (spec.voiceSettings as Struct),
    runtime_behavior: spec.runtimeBehavior ?? {},
    current_release_id: agent.currentReleaseId || null,
    version: extras.latestReleaseNumber ?? 0,
    updated_at: agent.updateTime ?? null,
  };
}

/** What the draft pins besides the model: what the edit session holds and saves. A tool is a `toolPinKey`. */
export interface AgentSelections {
  prompt_version_id: string | null;
  personality_prompt_version_id: string | null;
  skill_version_ids: string[];
  mcp_tool_version_ids: string[];
}

export function toAgentSelections(spec: ApiAgentSpec | undefined): AgentSelections {
  return {
    prompt_version_id: spec?.promptVersionId || null,
    personality_prompt_version_id: spec?.personalityVersionId || null,
    skill_version_ids: [...(spec?.skillVersionIds ?? [])],
    mcp_tool_version_ids: (spec?.mcpServers ?? []).flatMap((pin) => (pin.tools ?? []).map((tool) => toolPinKey(pin.serverId, tool))),
  };
}

/** A row of the agents list. The latest release is what the list names. */
export interface AgentListItem {
  id: string;
  name: string;
  description: string | null;
  category: string | null;
  scope: WorkspaceScope;
  owner_user_id: string | null;
  /** The lock of the record: what a delete from the list names. */
  record_version: number;
  /** The number of the latest release, 0 while there is none. */
  version: number;
  release_count: number;
  updated_at: string;
}

export function toAgentListItem(agent: ApiAgent, releases: { latestNumber?: number; count?: number } = {}): AgentListItem {
  return {
    id: agent.id,
    name: agent.name,
    description: agent.description || null,
    category: agent.category || null,
    scope: scopeOf(agent.scope),
    owner_user_id: agent.ownerUserId || null,
    record_version: agent.version,
    version: releases.latestNumber ?? 0,
    release_count: releases.count ?? 0,
    updated_at: agent.updateTime ?? '',
  };
}

/**
 * What the working draft card shows. An agent always has a draft; the API says whether it holds something no release
 * has taken. A new agent without a release has unreleased changes: its whole content.
 */
export function toWorkingDraftState(agent: ApiAgent, draft: ApiAgentDraft, latestReleaseNumber: number | null): WorkingDraftStateView {
  return {
    versionId: `${agent.id}:draft`,
    savedAt: agent.updateTime ?? '',
    latestReleaseNumber: latestReleaseNumber && latestReleaseNumber > 0 ? latestReleaseNumber : null,
    hasUnreleasedChanges: draft.changedSinceVersion ?? false,
  };
}

/** A release in the releases table and the pickers of the header. */
export interface AgentRelease {
  id: string;
  version: number;
  /** published, preview or retired. */
  status: string;
  created_at: string;
  /** The content address of the release ("sha256:..."). */
  digest: string;
}

/** The releases, newest first. The working draft is no release: it has its own card. */
export function toAgentReleaseRows(releases: readonly ApiAgentRelease[]): AgentRelease[] {
  return releases
    .filter((release) => release.number > 0)
    .map((release) => ({
      id: release.id,
      version: release.number,
      status: release.status || 'published',
      created_at: release.publishTime ?? '',
      digest: release.digest ?? '',
    }))
    .sort((a, b) => b.version - a.version);
}

/** What a save of the editor states, as the action receives it (the names of the page request). */
export interface AgentUpdateInput {
  agent_id: string;
  agent_record_version: number;
  draft_revision: number;
  /**
   * What the person changed: the record (name, description, category) and the draft are two resources with two
   * locks, and a save writes only the one that was edited, so it does not put back what someone else changed in the other.
   */
  changes: { record: boolean; draft: boolean };
  name: string;
  description: string | null;
  category: string | null;
  scope: string;
  /** The visibility to store; null leaves the stored one as it is (a save that did not change it). */
  visibility?: AgentVisibility | null;
  ai_model_id: string | null;
  temperature: number;
  max_steps: number;
  max_output_tokens: number | null;
  interrupt_on: Struct;
  voice_settings: Struct | null;
  runtime_behavior: Struct;
  prompt_version_id: string | null;
  personality_prompt_version_id: string | null;
  skill_version_ids: string[];
  mcp_tool_version_ids: string[];
}

/** The body of UpdateAgent besides its lock: the values replace the stored ones. */
export function toAgentRecord(
  input: Pick<AgentUpdateInput, 'name' | 'description' | 'category' | 'visibility'>,
): { name: string; description: string; category: string; visibility?: AgentVisibility } {
  const record = { name: input.name.trim(), description: input.description ?? '', category: input.category?.trim() ?? '' };
  // Left out when it did not change: the API keeps the stored value, so a rename cannot put back a stale one.
  return input.visibility ? { ...record, visibility: input.visibility } : record;
}

/**
 * The spec UpdateAgentDraft stores: what the pages edit, over what the draft holds and the pages do not edit (the
 * execution type, the strategy, the guardrails, the sub-agents, the capabilities). A state_machine agent takes no strategy. An empty
 * model keeps the pinned one. A server pin names no version: the API keeps the version the draft pins for the server,
 * or takes the current version of a server that is new to it.
 */
export function toDraftSpec(input: AgentUpdateInput, stored: ApiAgentSpec | undefined): ApiAgentSpec {
  const spec: ApiAgentSpec = {
    modelVersionId: input.ai_model_id || stored?.modelVersionId || '',
    promptVersionId: input.prompt_version_id ?? '',
    personalityVersionId: input.personality_prompt_version_id ?? '',
    temperature: input.temperature,
    maxSteps: input.max_steps,
    executionType: stored?.executionType ?? '',
    interruptOn: input.interrupt_on ?? {},
    runtimeBehavior: input.runtime_behavior ?? {},
    voiceSettings: input.voice_settings ?? {},
    guardrailsInput: stored?.guardrailsInput ?? [],
    guardrailsOutput: stored?.guardrailsOutput ?? [],
    skillVersionIds: input.skill_version_ids,
    subAgentReleaseIds: stored?.subAgentReleaseIds ?? [],
    mcpServers: toServerPins(input.mcp_tool_version_ids),
  };
  if (stored?.capabilities) spec.capabilities = stored.capabilities;
  if (input.max_output_tokens) spec.maxOutputTokens = input.max_output_tokens;
  if (stored?.strategy && spec.executionType !== 'state_machine') spec.strategy = stored.strategy;
  return spec;
}

/** What the wizard creates an agent from. */
export interface AgentCreateInput {
  name: string;
  description: string;
  category: string | null;
  scope: string;
  ai_model_version_id?: string;
  prompt_version_id: string;
  skill_version_ids: string[];
}

/** The body of CreateAgent: the record, and the pins under `spec`. */
export function toCreateAgent(input: AgentCreateInput): { name: string; description: string; category: string; scope: string; spec: ApiAgentSpec } {
  return {
    name: input.name.trim(),
    description: input.description,
    category: input.category?.trim() ?? '',
    scope: input.scope === 'personal' ? 'personal' : 'team',
    spec: {
      modelVersionId: input.ai_model_version_id ?? '',
      promptVersionId: input.prompt_version_id,
      skillVersionIds: input.skill_version_ids,
    },
  };
}

// ---- A release, for the comparison ----

/** The parts of a release artifact (schema 3, runtime/controlplane/releases) the comparison reads. */
interface ReleaseArtifact {
  model?: { versionId?: string; provider?: string; model?: string };
  instructions?: { prompt?: { versionId?: string; content?: string } | null; personality?: { versionId?: string; content?: string } | null };
  skills?: Array<{ versionId?: string; content?: string; metadata?: Struct }>;
  tools?: Array<{ versionId?: string; definition?: { name?: string }; server?: { id?: string; versionId?: string; name?: string } }>;
  subAgents?: Array<{ agentId?: string; agentName?: string; versionId?: string }>;
  settings?: {
    executionType?: string;
    temperature?: number;
    maxSteps?: number;
    maxOutputTokens?: number;
    interruptOn?: Struct;
    runtimeBehavior?: Struct;
    voiceSettings?: Struct;
  };
}

/** The names of what a release pins by version id only (a skill), from the lists of the account, where they are known. */
export type PinNames = ReadonlyMap<string, { name: string; version?: number }>;

/**
 * A release in the shape of the comparison: the artifact is what the release froze. What stays
 * the same when a version of a resource moves on is the key (the prompt, the name of a skill, the server and name of a
 * tool), so a new version of the same prompt is a change and not a removal and an addition.
 */
export function toComparisonRelease(agentId: string, release: ApiAgentRelease, names: PinNames = new Map()): AgentReleaseForComparison {
  let artifact: ReleaseArtifact = {};
  try {
    const parsed: unknown = JSON.parse(release.artifact || '{}');
    if (parsed && typeof parsed === 'object') artifact = parsed as ReleaseArtifact;
  } catch {
    // An artifact that is not JSON has nothing to compare; the release itself is still shown.
  }
  const settings = artifact.settings ?? {};
  const prompts: AgentDependencyComparisonItem[] = [];
  const instruction = (key: 'prompt' | 'personality', label: string) => {
    const pinned = artifact.instructions?.[key];
    if (!pinned?.versionId) return;
    const known = names.get(pinned.versionId);
    prompts.push({ id: pinned.versionId, comparisonKey: key, name: known?.name ?? label, type: 'prompt', version: known?.version, content: pinned.content ?? '' });
  };
  instruction('prompt', 'System prompt');
  instruction('personality', 'Personality');

  const configuration: Struct = {};
  if (settings.executionType && settings.executionType !== 'standard') configuration.execution_type = settings.executionType;
  if (!isEmpty(settings.voiceSettings)) configuration.voice_settings = settings.voiceSettings;
  if (!isEmpty(settings.runtimeBehavior)) configuration.runtime_behavior = settings.runtimeBehavior;

  return {
    id: release.id,
    agentId,
    version: release.number,
    status: release.status || 'published',
    createdAt: release.publishTime ?? null,
    aiModelVersionId: artifact.model?.versionId ?? null,
    aiModelName: artifact.model?.model,
    temperature: settings.temperature ?? null,
    maxSteps: settings.maxSteps ?? null,
    maxOutputTokens: settings.maxOutputTokens ?? null,
    interruptOn: settings.interruptOn ?? {},
    configuration,
    prompts,
    skills: (artifact.skills ?? [])
      .filter((skill) => skill.versionId)
      .map((skill) => {
        const known = names.get(skill.versionId!);
        const name = known?.name ?? (typeof skill.metadata?.name === 'string' ? skill.metadata.name : skill.versionId!);
        return { id: skill.versionId!, comparisonKey: `skill:${name}`, name, type: 'skill' as const, version: known?.version, content: skill.content ?? '' };
      }),
    resources: [],
    tools: (artifact.tools ?? [])
      .filter((tool) => tool.definition?.name)
      .map((tool) => {
        const name = tool.definition!.name!;
        const key = tool.server?.name ? `${tool.server.name}/${name}` : name;
        return { id: tool.versionId ?? key, comparisonKey: key, name, type: 'mcp_tool' as const };
      }),
    subagents: (artifact.subAgents ?? [])
      .filter((sub) => sub.versionId)
      .map((sub) => ({ id: sub.versionId!, comparisonKey: `agent:${sub.agentId ?? sub.versionId}`, name: sub.agentName ?? sub.versionId!, type: 'subagent' as const })),
  };
}

// ---- The tools an agent may pin ----

export interface AgentToolOption {
  /** A `toolPinKey`: the server and the name of the tool. */
  id: string;
  name: string;
  title: string | null;
  description: string | null;
  serverId: string;
  archived: boolean;
}

/**
 * The tools the picker offers: those of the servers that are not archived, by the name their current catalog gives them. A tool
 * the draft already pins stays in the list although its server was archived, or the current catalog dropped it, so that
 * a save does not lose it silently and its badge keeps its name.
 */
export function toAgentToolOptions(
  servers: ReadonlyArray<{ id: string; name: string; title?: string; description?: string; archivedAt?: string }>,
  tools: ReadonlyArray<{ serverId: string; name: string; title?: string; description?: string; removedAt?: string }>,
  pinned: readonly ApiMcpServerPin[],
): { servers: Array<{ id: string; name: string; title: string | null; description: string | null }>; tools: AgentToolOption[] } {
  const pinnedKeys = new Set(pinned.flatMap((pin) => (pin.tools ?? []).map((tool) => toolPinKey(pin.serverId, tool))));
  const options: AgentToolOption[] = [];
  const offered = new Set<string>();
  for (const tool of tools) {
    const server = servers.find((candidate) => candidate.id === tool.serverId);
    if (!server) continue;
    const key = toolPinKey(server.id, tool.name);
    const archived = Boolean(server.archivedAt);
    if ((archived || tool.removedAt) && !pinnedKeys.has(key)) continue;
    if (offered.has(key)) continue;
    offered.add(key);
    // The name, not the display title: the name is what the agent pins and what its release carries.
    options.push({ id: key, name: tool.name, title: null, description: tool.description || null, serverId: server.id, archived });
  }
  const shownServers = new Map<string, { id: string; name: string; title: string | null; description: string | null }>();
  for (const server of servers) {
    if (options.some((option) => option.serverId === server.id)) {
      shownServers.set(server.id, { id: server.id, name: server.name, title: server.title || null, description: server.description || null });
    }
  }
  for (const pin of pinned) {
    for (const tool of pin.tools ?? []) {
      const key = toolPinKey(pin.serverId, tool);
      if (offered.has(key)) continue;
      offered.add(key);
      options.push({ id: key, name: tool, title: null, description: null, serverId: pin.serverId, archived: true });
      if (!shownServers.has(pin.serverId)) {
        shownServers.set(pin.serverId, { id: pin.serverId, name: pin.serverName || pin.serverId, title: null, description: null });
      }
    }
  }
  return { servers: [...shownServers.values()].sort((a, b) => (a.title ?? a.name).localeCompare(b.title ?? b.name)), tools: options };
}

// ---- The choices of the pickers: the current version of a prompt, skill or model is the one an agent pins. ----

export type SkillMcpAvailability = 'none' | 'ready' | 'issue';

export interface PromptChoice {
  id: string;
  name: string;
  description: string | null;
  scope: WorkspaceScope;
  versions: Array<{ id: string; version: number; status: string; content: string | null }>;
}

export function toPromptChoices(
  prompts: ReadonlyArray<{ id: string; name: string; description?: string; version: number; versionId: string; content?: string; scope?: string }>,
): PromptChoice[] {
  return prompts.map((prompt) => ({
    id: prompt.id,
    name: prompt.name,
    description: prompt.description || null,
    scope: scopeOf(prompt.scope),
    versions: [{ id: prompt.versionId, version: prompt.version, status: 'active', content: prompt.content ?? null }],
  }));
}

export interface SkillChoice {
  id: string;
  name: string;
  description: string | null;
  scope: WorkspaceScope;
  versions: Array<{
    id: string;
    version: number;
    status: string;
    instructions: string | null;
    mcpToolCount: number;
    mcpAvailability: SkillMcpAvailability;
  }>;
}

export function toSkillChoices(
  skills: ReadonlyArray<{ id: string; name: string; description?: string; version: number; versionId: string; instructions?: string; toolIds?: string[]; scope?: string }>,
): SkillChoice[] {
  return skills.map((skill) => {
    const toolCount = skill.toolIds?.length ?? 0;
    return {
      id: skill.id,
      name: skill.name,
      description: skill.description || null,
      scope: scopeOf(skill.scope),
      versions: [
        {
          id: skill.versionId,
          version: skill.version,
          status: 'active',
          instructions: skill.instructions ?? null,
          mcpToolCount: toolCount,
          mcpAvailability: toolCount === 0 ? 'none' : 'ready',
        },
      ],
    };
  });
}

export interface ModelChoice {
  id: string;
  /** The id of the current version of the model: what an agent pins. Null for a model without one. */
  current_version_id: string | null;
  name: string;
  provider: string;
  model_id: string;
  is_active: boolean;
}

/** The active models, each by the id of its current version. A model without one is shown disabled. */
export function toModelChoices(
  models: ReadonlyArray<{ id: string; name: string; provider: string; providerModelId: string; isActive: boolean; versionId?: string }>,
): ModelChoice[] {
  return models
    .filter((model) => model.isActive)
    .map((model) => ({
      id: model.id,
      current_version_id: model.versionId || null,
      name: model.name,
      provider: model.provider,
      model_id: model.providerModelId,
      is_active: true,
    }));
}

// ---- Refusals ----

type Detail = Record<string, unknown>;

/**
 * The versions of a refused change, when the agent or its draft has moved on (ABORTED with ErrorInfo VERSION_CONFLICT).
 * For the record they are versions of the agent, for the draft revisions.
 */
export function conflictFromDetails(details: readonly Detail[]): { currentVersion: number; attemptedVersion: number } | null {
  for (const detail of details) {
    if (detail.reason !== 'VERSION_CONFLICT') continue;
    const metadata = (detail.metadata ?? {}) as Record<string, string>;
    const currentVersion = Number.parseInt(metadata.current_version ?? '', 10);
    if (!Number.isFinite(currentVersion)) continue;
    const attemptedVersion = Number.parseInt(metadata.attempted_version ?? '', 10);
    return { currentVersion, attemptedVersion: Number.isFinite(attemptedVersion) ? attemptedVersion : 0 };
  }
  return null;
}

/** The form field a violation belongs to; the first reason of a field is kept. */
function fieldsFromDetails(details: readonly Detail[]): Record<string, string> | undefined {
  const fields: Record<string, string> = {};
  for (const detail of details) {
    const violations = detail.fieldViolations;
    if (!Array.isArray(violations)) continue;
    for (const violation of violations as { field?: string; description?: string }[]) {
      const path = (violation.field ?? '').replace(/^spec\./, '');
      const name = path.replace(/_([a-z])/g, (_, c: string) => c.toUpperCase());
      if (name && !(name in fields) && violation.description) fields[name] = violation.description;
    }
  }
  return Object.keys(fields).length > 0 ? fields : undefined;
}

export interface AgentRefusal {
  code: string;
  message: string;
  fields?: Record<string, string>;
}

/**
 * A failed call the user can act on. The gateway renders FAILED_PRECONDITION and INVALID_ARGUMENT both as 400, so
 * the gRPC code of the body tells them apart (never HTTP 412, which the gateway does not send); a precondition is
 * then told by the sentence the Go side writes. A 409 is a name that is taken, or an agent that has moved on (which
 * carries VERSION_CONFLICT). A fault (500, 502 or anything unknown) is `null` and is rethrown.
 */
export function classifyAgentRefusal(error: {
  status: number;
  grpcCode?: number;
  message: string;
  details: readonly Record<string, unknown>[];
}): AgentRefusal | null {
  const { status, grpcCode, message } = error;
  switch (status) {
    case 400: {
      if (grpcCode === 9) return preconditionRefusal(message);
      return { code: 'agent_invalid', message, fields: fieldsFromDetails(error.details) };
    }
    case 403:
      return { code: 'forbidden', message: 'Your role may not manage agents.' };
    case 404:
      return { code: 'not_found', message: 'The agent no longer exists.' };
    case 409:
      if (conflictFromDetails(error.details)) {
        return { code: 'version_conflict', message: 'The agent was changed in the meantime. Reload the page and try again.' };
      }
      return { code: 'name_taken', message, fields: { name: message } };
    default:
      return null;
  }
}

function preconditionRefusal(message: string): AgentRefusal {
  const text = message.toLowerCase();
  if (text.includes('still uses') || text.includes('in use') || text.includes('uses this') || text.includes('archive it instead')) {
    return { code: 'in_use', message };
  }
  return { code: 'precondition', message };
}
