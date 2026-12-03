// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The mapping between the model pages and the Control API (the REST JSON of the Models service).
// The pages use snake case field names; the API speaks camel case, keeps
// the secret apart from the settings and never returns it. Pure functions, so they are unit tested.

import type { WriteAiModel } from './schema/ai-model.schema';

/** A model as the Control API returns it (the REST gateway renders protobuf fields in camel case). */
export interface ApiModel {
  id: string;
  name: string;
  modelType: string;
  provider: string;
  providerModelId: string;
  authStrategy: string;
  authConfig?: Record<string, unknown>;
  labels?: Record<string, string>;
  isActive: boolean;
  contextWindow?: number;
  maxOutputTokens?: number;
  capabilities?: string[];
  hasCredential: boolean;
  version: number;
  /** The id of the current version of the model: what an agent pins. */
  versionId?: string;
  /** The reference to the credential in the secret store (`secret://models/<id>`); the value is never returned. */
  secretRef?: string;
  createdAt: string;
  updatedAt: string;
}

/** The `spec` of CreateModel and UpdateModel. It carries no credential: the value goes to the credential intake. */
export interface ApiModelSpec {
  name: string;
  modelType: string;
  provider: string;
  providerModelId: string;
  authStrategy: string;
  authConfig: Record<string, unknown>;
  labels: Record<string, string>;
  contextWindow?: number;
  maxOutputTokens?: number;
  capabilities: string[];
}

/** The fields of an auth config that are secrets. They leave the browser once and never come back. */
const SECRET_KEYS = new Set([
  'apiKey',
  'api_key',
  'gatewayApiKey',
  'gateway_api_key',
  'accessKey',
  'secretKey',
  'sessionToken',
  'serviceAccountJson',
  'clientSecret',
]);

const API_KEY_FIELDS = ['apiKey', 'api_key', 'gatewayApiKey', 'gateway_api_key'];

/** The credential as the Control API wants it: the key itself for api_key, a JSON object of the secrets otherwise. */
function credentialFrom(strategy: string, secret: Record<string, string>): string | undefined {
  if (strategy === 'api_key') {
    const field = API_KEY_FIELDS.find((name) => secret[name]);
    return field ? secret[field] : undefined;
  }
  return Object.keys(secret).length > 0 ? JSON.stringify(secret) : undefined;
}

/** The secret fields of the form's auth config, trimmed; the empty ones are left out. */
function secretsOf(data: WriteAiModel): Record<string, string> {
  const secret: Record<string, string> = {};
  for (const [key, value] of Object.entries(data.auth_config ?? {})) {
    if (SECRET_KEYS.has(key) && typeof value === 'string' && value.trim() !== '') secret[key] = value.trim();
  }
  return secret;
}

/** The value to write to the credential intake, or undefined when the form held none (an update then keeps the stored one). */
export function toModelCredential(data: WriteAiModel): string | undefined {
  // none (ollama) has no credential: a key left over in the form must not reach the intake.
  if (data.auth_strategy === 'none') return undefined;
  return credentialFrom(data.auth_strategy, secretsOf(data));
}

export function toModelSpec(data: WriteAiModel): ApiModelSpec {
  const authConfig: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(data.auth_config ?? {})) {
    if (!SECRET_KEYS.has(key)) authConfig[key] = value;
  }
  return {
    name: data.name,
    modelType: data.model_type,
    provider: data.provider,
    providerModelId: data.model_id,
    authStrategy: data.auth_strategy,
    authConfig,
    labels: data.labels ?? {},
    contextWindow: data.context_window ?? undefined,
    maxOutputTokens: data.max_output_tokens ?? undefined,
    capabilities: [...data.capabilities],
  };
}

/** A row of the model list, in the shape the list component was written for. */
export interface ModelRow {
  id: string;
  account_id: string;
  name: string;
  provider: string;
  model_id: string;
  auth_strategy: string;
  /** Not an id here: set only to say that a credential is stored. */
  auth_config_secret_id: string | null;
  is_active: boolean;
  /** The version the row was read at: what archive, restore and delete name as the one they were built on. */
  version: number;
  lifecycle_status: string;
  model_type: string | null;
  dimensions: number | null;
  context_window: number | null;
  max_output_tokens: number | null;
  capabilities: string[];
  validation_status: 'valid' | 'invalid' | 'blocked' | 'unknown' | 'pending' | null;
  last_validated_at: string | null;
  validation_error: string | null;
  validation_warning: string | null;
  created_at: string;
  updated_at: string;
}

export function toModelRow(model: ApiModel, accountId = ''): ModelRow {
  return {
    id: model.id,
    account_id: accountId,
    name: model.name,
    provider: model.provider,
    model_id: model.providerModelId,
    auth_strategy: model.authStrategy,
    auth_config_secret_id: model.hasCredential ? 'stored' : null,
    is_active: model.isActive,
    version: model.version,
    lifecycle_status: model.isActive ? 'active' : 'archived',
    model_type: model.modelType,
    dimensions: null,
    context_window: model.contextWindow ?? null,
    max_output_tokens: model.maxOutputTokens ?? null,
    capabilities: model.capabilities ?? [],
    validation_status: null,
    last_validated_at: null,
    validation_error: null,
    validation_warning: null,
    created_at: model.createdAt,
    updated_at: model.updatedAt,
  };
}

export type ModelFormData = Omit<WriteAiModel, 'id'>;

/** The edit form of a model. The secret fields are empty: a stored credential is not readable. */
export function toFormData(model: ApiModel): { form: ModelFormData; configVersion: number; needsCredential: boolean } {
  return {
    form: {
      name: model.name,
      provider: model.provider as ModelFormData['provider'],
      model_id: model.providerModelId,
      auth_strategy: model.authStrategy as ModelFormData['auth_strategy'],
      auth_config: { ...(model.authConfig ?? {}) },
      labels: model.labels ?? {},
      is_active: model.isActive,
      model_type: model.modelType as ModelFormData['model_type'],
      context_window: model.contextWindow ?? null,
      max_output_tokens: model.maxOutputTokens ?? null,
      capabilities: (model.capabilities ?? []) as ModelFormData['capabilities'],
    },
    configVersion: model.version,
    needsCredential: model.authStrategy !== 'none' && !model.hasCredential,
  };
}

export const PAGE_SIZE = 15;

export interface ModelsQueryState {
  query?: string;
  provider?: string;
  status?: 'active' | 'inactive';
  includeArchived?: boolean;
}

export function filterAndPage(rows: ModelRow[], query: ModelsQueryState, requestedPage: number) {
  const needle = query.query?.toLowerCase();
  const filtered = rows.filter((row) => {
    const matchesSearch = !needle || row.name.toLowerCase().includes(needle) || row.model_id.toLowerCase().includes(needle);
    const matchesProvider = !query.provider || row.provider === query.provider;
    const matchesStatus = !query.status || (query.status === 'active' ? row.is_active : !row.is_active);
    return matchesSearch && matchesProvider && matchesStatus;
  });
  const total = filtered.length;
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE));
  const page = Math.min(Math.max(1, requestedPage), pageCount);
  const offset = (page - 1) * PAGE_SIZE;
  return { data: filtered.slice(offset, offset + PAGE_SIZE), page, pageSize: PAGE_SIZE, pageCount, total };
}
