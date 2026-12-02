// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The mapping between the prompt pages and the Control API (the REST JSON of the Prompts service).
// The pages use snake case field names; the API speaks camel case. Pure
// functions, so they are unit tested.

import { WorkspaceScope } from '@robotelos/domain';

import type { WritePromptSchema } from './schema/write-prompt.schema';

/** A prompt as the Control API returns it, with the version shown. The gateway leaves out empty fields. */
export interface ApiPrompt {
  id: string;
  name: string;
  description?: string;
  promptType?: string;
  scope?: string;
  ownerUserId?: string;
  features?: Record<string, unknown>;
  version: number;
  versionId: string;
  versionCount?: number;
  content: string;
  args?: Record<string, unknown>[];
  messages?: unknown[];
  outputMode?: string;
  outputSchema?: Record<string, unknown>;
  outputEnumValues?: string[];
  outputExamples?: unknown[];
  outputStrict?: boolean;
  createdAt?: string;
  updatedAt?: string;
}

export interface ApiPromptVersion {
  id: string;
  promptId: string;
  version: number;
  isCurrent?: boolean;
  content: string;
  args?: Record<string, unknown>[];
  messages?: unknown[];
  outputMode?: string;
  outputSchema?: Record<string, unknown>;
  outputEnumValues?: string[];
  outputExamples?: unknown[];
  outputStrict?: boolean;
  createdAt?: string;
  createdBy?: string;
}

/** The body of CreatePrompt and UpdatePrompt. */
export interface ApiPromptSpec {
  name: string;
  description: string;
  promptType: string;
  scope: string;
  content: string;
  args: unknown[];
  features: Record<string, unknown>;
  outputMode: string;
  outputSchema?: Record<string, unknown>;
  outputEnumValues: string[];
  outputExamples: unknown[];
  outputStrict: boolean;
}

export interface ApiContractProblem {
  pointer?: string;
  message?: string;
}

const scopeOf = (value?: string) => (value === 'personal' ? WorkspaceScope.Personal : WorkspaceScope.Team);

export interface PromptDetail {
  id: string;
  name: string;
  description: string;
  current_version_id: string | null;
  account_id: string;
  prompt_type: string;
  features: Record<string, unknown>;
  scope: WorkspaceScope;
  owner_user_id: string | null;
  version: number;
  content: string;
  args: unknown;
  messages: unknown;
  output_mode: string;
  output_schema: unknown;
  output_enum_values: string[] | null;
  output_examples: unknown;
  output_strict: boolean;
  status: string;
  visibility: string;
  updated_at: string;
}

export function toPromptDetail(prompt: ApiPrompt, accountId: string): PromptDetail {
  return {
    id: prompt.id,
    name: prompt.name,
    description: prompt.description ?? '',
    current_version_id: prompt.versionId || null,
    account_id: accountId,
    prompt_type: prompt.promptType ?? 'completion',
    features: prompt.features ?? {},
    scope: scopeOf(prompt.scope),
    owner_user_id: prompt.ownerUserId || null,
    version: prompt.version,
    content: prompt.content,
    args: prompt.args ?? [],
    messages: prompt.messages ?? null,
    output_mode: prompt.outputMode ?? 'text',
    output_schema: prompt.outputSchema ?? null,
    output_enum_values: prompt.outputEnumValues ?? [],
    output_examples: prompt.outputExamples ?? [],
    output_strict: prompt.outputStrict ?? false,
    status: 'published',
    visibility: 'private',
    updated_at: prompt.updatedAt ?? '',
  };
}

export interface PromptListItem {
  id: string;
  account_id: string;
  name: string;
  description: string | null;
  current_version_id: string | null;
  prompt_type: string;
  features: Record<string, unknown>;
  scope: WorkspaceScope;
  owner_user_id: string | null;
  created_at: string;
  updated_at: string;
  created_by: string | null;
  updated_by: string | null;
  version_count: number;
  version: string;
}

export function toPromptListItem(prompt: ApiPrompt, accountId: string): PromptListItem {
  return {
    id: prompt.id,
    account_id: accountId,
    name: prompt.name,
    description: prompt.description || null,
    current_version_id: prompt.versionId || null,
    prompt_type: prompt.promptType ?? 'completion',
    features: prompt.features ?? {},
    scope: scopeOf(prompt.scope),
    owner_user_id: prompt.ownerUserId || null,
    created_at: prompt.createdAt ?? '',
    updated_at: prompt.updatedAt ?? '',
    created_by: null,
    updated_by: null,
    version_count: prompt.versionCount ?? 0,
    version: String(prompt.version),
  };
}

export interface PromptVersionRecord {
  id: string;
  prompt_id: string;
  version: number;
  content: string;
  args: unknown;
  messages: unknown;
  output_mode: string;
  output_schema: unknown;
  output_enum_values: string[] | null;
  output_examples: unknown;
  output_strict: boolean;
  status: string;
  visibility: string;
  created_at: string;
  updated_at: string;
  created_by: string | null;
  updated_by: string | null;
}

export interface PromptVersionEnvironmentUsage {
  environment_id: string;
  environment_name: string;
  environment_label: string | null;
  published_at: string;
  used_directly: boolean;
  root_agent_release_ids: string[];
  root_agent_names: string[];
}

export function toVersionRecord(version: ApiPromptVersion): PromptVersionRecord {
  return {
    id: version.id,
    prompt_id: version.promptId,
    version: version.version,
    content: version.content,
    args: version.args ?? [],
    messages: version.messages ?? null,
    output_mode: version.outputMode ?? 'text',
    output_schema: version.outputSchema ?? null,
    output_enum_values: version.outputEnumValues ?? [],
    output_examples: version.outputExamples ?? [],
    output_strict: version.outputStrict ?? false,
    status: 'published',
    visibility: 'private',
    created_at: version.createdAt ?? '',
    updated_at: version.createdAt ?? '',
    created_by: version.createdBy || null,
    updated_by: version.createdBy || null,
  };
}

/** Who made a version, as the pages label it. */
export function actorLabel(actorId: string | null, currentUserId: string): string {
  if (!actorId) return '—';
  if (actorId === currentUserId) return 'You';
  return `User ${actorId.slice(0, 8)}`;
}

export function toVersionWithDetails(version: ApiPromptVersion, currentUserId: string) {
  const record = toVersionRecord(version);
  return {
    ...record,
    is_current: version.isCurrent ?? false,
    // Environments and agents come with their own slices; a version is used by none yet.
    environments: [] as PromptVersionEnvironmentUsage[],
    created_by_label: actorLabel(record.created_by, currentUserId),
    updated_by_label: actorLabel(record.updated_by, currentUserId),
    used_by_agents: [] as never[],
  };
}

/**
 * The features as they are stored: what the form fills in when nothing was set (a request context that is
 * off, no labels) is left out. Otherwise a save without a change would differ from the stored prompt in
 * spelling only, and store a new version.
 */
function canonicalFeatures(features: Record<string, unknown> | undefined): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(features ?? {})) {
    if (value === undefined || value === null || value === false) continue;
    if (key === 'labels' && typeof value === 'object' && Object.keys(value as object).length === 0) continue;
    out[key] = value;
  }
  return out;
}

/** What the form saves, as the body of CreatePrompt and UpdatePrompt. An absent schema is left out. */
export function toPromptSpec(data: WritePromptSchema): ApiPromptSpec {
  return {
    name: data.name,
    description: data.description ?? '',
    promptType: data.promptType ?? 'completion',
    scope: data.scope ?? 'team',
    content: data.content,
    args: data.args ?? [],
    features: canonicalFeatures(data.features),
    outputMode: data.outputMode ?? 'text',
    ...(data.outputSchema ? { outputSchema: data.outputSchema as Record<string, unknown> } : {}),
    outputEnumValues: data.outputEnumValues ?? [],
    outputExamples: data.outputExamples ?? [],
    outputStrict: data.outputStrict ?? true,
  };
}

type Detail = Record<string, unknown>;

/** The versions of a refused update, when the prompt has moved on (ABORTED with ErrorInfo VERSION_CONFLICT). */
export function conflictFromDetails(
  details: readonly Detail[],
): { currentVersion: number; attemptedVersion: number } | null {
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
export function fieldsFromDetails(details: readonly Detail[]): Record<string, string> | undefined {
  const fields: Record<string, string> = {};
  for (const detail of details) {
    const violations = detail.fieldViolations;
    if (!Array.isArray(violations)) continue;
    for (const violation of violations as { field?: string; description?: string }[]) {
      const path = (violation.field ?? '').replace(/^spec\./, '');
      const name = path.startsWith('output_schema') ? 'outputSchemaText' : path.replace(/_([a-z])/g, (_, c: string) => c.toUpperCase());
      if (name && !(name in fields) && violation.description) fields[name] = violation.description;
    }
  }
  return Object.keys(fields).length > 0 ? fields : undefined;
}
