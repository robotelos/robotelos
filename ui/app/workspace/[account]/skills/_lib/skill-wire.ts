// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The mapping between the skill pages and the Control API (the REST JSON of the Skills service). The pages
// use snake case field names; the API speaks camel case. Pure functions, so they
// are unit tested.

import { WorkspaceScope } from '@robotelos/domain';

/** A skill as the Control API returns it, with the version shown. The gateway leaves out empty fields. */
export interface ApiSkill {
  id: string;
  name: string;
  description?: string;
  scope?: string;
  ownerUserId?: string;
  version: number;
  versionId: string;
  versionCount?: number;
  instructions: string;
  modality?: string;
  channels?: string[];
  examples?: string[];
  features?: Record<string, unknown>;
  /** The MCP tools the version shown allows. */
  toolIds?: string[];
  createdAt?: string;
  updatedAt?: string;
}

export interface ApiSkillVersion {
  id: string;
  skillId: string;
  version: number;
  isCurrent?: boolean;
  instructions: string;
  modality?: string;
  channels?: string[];
  examples?: string[];
  features?: Record<string, unknown>;
  toolIds?: string[];
  createdAt?: string;
  createdBy?: string;
}

/** The body of CreateSkill and UpdateSkill. */
export interface ApiSkillSpec {
  name: string;
  description: string;
  scope: string;
  instructions: string;
  modality: string;
  channels: string[];
  examples: string[];
  features: Record<string, unknown>;
  /** The MCP tools the version allows. The whole list is stated on every save. */
  toolIds: string[];
}

type Modality = 'text' | 'voice' | 'both';
const modalityOf = (value?: string): Modality => (value === 'voice' || value === 'both' ? value : 'text');
const scopeOf = (value?: string) => (value === 'personal' ? WorkspaceScope.Personal : WorkspaceScope.Team);

export interface SkillFeatures {
  contextDependency?: { requiredPaths: string[]; optionalPaths: string[] };
  labels?: Record<string, string>;
}

function featuresOf(raw?: Record<string, unknown>): SkillFeatures {
  const out: SkillFeatures = {};
  const dependency = raw?.contextDependency as { requiredPaths?: string[]; optionalPaths?: string[] } | undefined;
  if (dependency) {
    out.contextDependency = { requiredPaths: dependency.requiredPaths ?? [], optionalPaths: dependency.optionalPaths ?? [] };
  }
  if (raw?.labels) out.labels = raw.labels as Record<string, string>;
  return out;
}

export interface SkillDetail {
  id: string;
  name: string;
  description: string;
  current_version_id: string | null;
  version: number;
  instructions: string;
  modality: Modality;
  channels: string[];
  examples: string[];
  features: SkillFeatures;
  tool_ids: string[];
  workspaceScope: WorkspaceScope;
  updated_at: string;
}

export function toSkillDetail(skill: ApiSkill): SkillDetail {
  return {
    id: skill.id,
    name: skill.name,
    description: skill.description ?? '',
    current_version_id: skill.versionId || null,
    version: skill.version,
    instructions: skill.instructions,
    modality: modalityOf(skill.modality),
    channels: skill.channels ?? [],
    examples: skill.examples ?? [],
    features: featuresOf(skill.features),
    tool_ids: skill.toolIds ?? [],
    workspaceScope: scopeOf(skill.scope),
    updated_at: skill.updatedAt ?? '',
  };
}

export interface SkillWithVersion {
  id: string;
  name: string;
  description: string | null;
  updated_at: string;
  current_version_id: string | null;
  version: string;
  status: string;
  visibility: string;
  version_count: number;
  enabled_tools_count: number;
  examples_count: number;
  owner_user_id: string | null;
}

export function toSkillListItem(skill: ApiSkill): SkillWithVersion {
  return {
    id: skill.id,
    name: skill.name,
    description: skill.description || null,
    updated_at: skill.updatedAt ?? '',
    current_version_id: skill.versionId || null,
    version: String(skill.version),
    // The model has no status or visibility of a version yet; the list shows these fixed values.
    status: 'active',
    visibility: 'private',
    version_count: skill.versionCount ?? 0,
    enabled_tools_count: (skill.toolIds ?? []).length,
    examples_count: (skill.examples ?? []).length,
    owner_user_id: skill.ownerUserId || null,
  };
}

export interface SkillVersionEnvironment {
  environment_id: string;
  environment_name: string;
  environment_label: string | null;
  published_at: string;
  used_directly: boolean;
  root_agent_release_ids: string[];
  root_agent_names: string[];
}

export function toVersionWithEnvironments(version: ApiSkillVersion) {
  return {
    // Environments come with their own slice; a version is published to none yet.
    environments: [] as SkillVersionEnvironment[],
    id: version.id,
    skill_id: version.skillId,
    version: version.version,
    instructions: version.instructions,
    modality: version.modality ?? 'text',
    channels: version.channels ?? [],
    examples: version.examples ?? [],
    features: featuresOf(version.features),
    status: 'active',
    visibility: 'private',
    created_at: version.createdAt ?? '',
    updated_at: version.createdAt ?? '',
    created_by: version.createdBy || null,
    updated_by: version.createdBy || null,
    tools_count: (version.toolIds ?? []).length,
    tool_ids: version.toolIds ?? [],
  };
}

/**
 * The features as they are stored: what the form fills in when nothing was set (no labels, no context paths) is
 * left out. Otherwise a save without a change would differ from the stored skill in spelling only, and store a
 * new version.
 */
function canonicalFeatures(features: Record<string, unknown> | undefined): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(features ?? {})) {
    if (value === undefined || value === null) continue;
    if (key === 'labels' && Object.keys(value as object).length === 0) continue;
    if (key === 'contextDependency') {
      const dependency = value as { requiredPaths?: string[]; optionalPaths?: string[] };
      if ((dependency.requiredPaths ?? []).length === 0 && (dependency.optionalPaths ?? []).length === 0) continue;
    }
    out[key] = value;
  }
  return out;
}

export interface SkillFormData {
  name: string;
  description?: string | null;
  scope?: string;
  instructions: string;
  modality: string;
  channels: string[];
  examples: string[];
  features?: Record<string, unknown>;
  toolIds?: string[];
}

/** What the form saves, as the body of CreateSkill and UpdateSkill. An empty scope keeps the stored one. */
export function toSkillSpec(data: SkillFormData): ApiSkillSpec {
  return {
    name: data.name,
    description: data.description ?? '',
    scope: data.scope ?? '',
    instructions: data.instructions,
    modality: data.modality,
    channels: data.channels,
    examples: data.examples,
    features: canonicalFeatures(data.features),
    toolIds: data.toolIds ?? [],
  };
}

type Detail = Record<string, unknown>;

/** The versions of a refused update, when the skill has moved on (ABORTED with ErrorInfo VERSION_CONFLICT). */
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
export function fieldsFromDetails(details: readonly Detail[]): Record<string, string> | undefined {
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
