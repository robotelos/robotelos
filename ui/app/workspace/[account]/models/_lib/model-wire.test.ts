// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import {
  type ApiModel,
  filterAndPage,
  toFormData,
  toModelRow,
  toModelCredential,
  toModelSpec,
} from './model-wire';

const apiModel: ApiModel = {
  id: 'm1',
  name: 'gpt',
  modelType: 'chat',
  provider: 'openai',
  providerModelId: 'gpt-4.1',
  authStrategy: 'api_key',
  authConfig: { baseURL: 'https://x.test' },
  labels: { team: 'a' },
  isActive: true,
  contextWindow: 1000,
  capabilities: ['vision'],
  hasCredential: true,
  version: 2,
  createdAt: '2026-11-17T10:00:00Z',
  updatedAt: '2026-11-17T11:00:00Z',
};

describe('toModelSpec', () => {
  const base = {
    name: 'gpt',
    provider: 'openai' as const,
    model_id: 'gpt-4.1',
    auth_strategy: 'api_key' as const,
    labels: { team: 'a' },
    is_active: true,
    model_type: 'chat' as const,
    context_window: 1000,
    max_output_tokens: null,
    capabilities: ['vision' as const],
  };

  it('sends the API key itself as the credential and keeps the rest as settings', () => {
    const data = { ...base, auth_config: { apiKey: ' sk-1 ', baseURL: 'https://x.test', apiVersion: '1' } };
    const spec = toModelSpec(data);
    expect(toModelCredential(data)).toBe('sk-1');
    expect(spec).not.toHaveProperty('credential');
    expect(spec.authConfig).toEqual({ baseURL: 'https://x.test', apiVersion: '1' });
    expect(JSON.stringify(spec.authConfig)).not.toContain('sk-1');
  });

  it('takes the key from an alias of the field and ignores other secrets for an api key strategy', () => {
    expect(toModelCredential({ ...base, auth_config: { gateway_api_key: 'gk-1', accessKey: 'a' } })).toBe('gk-1');
  });

  it('sends every secret field of the other strategies as a JSON object', () => {
    const data = { ...base, auth_strategy: 'iam' as const, auth_config: { accessKey: 'a', secretKey: 'b', region: 'eu' } };
    const spec = toModelSpec(data);
    expect(JSON.parse(toModelCredential(data) ?? '')).toEqual({ accessKey: 'a', secretKey: 'b' });
    expect(spec.authConfig).toEqual({ region: 'eu' });
  });

  it('sends no credential when no secret was entered, so an update keeps the stored one', () => {
    const data = { ...base, auth_config: { apiKey: '   ', baseURL: 'u' } };
    const spec = toModelSpec(data);
    expect(toModelCredential(data)).toBeUndefined();
    expect(spec.authConfig).toEqual({ baseURL: 'u' });
  });

  it('maps the snake case form to the REST body', () => {
    const spec = toModelSpec({ ...base, auth_config: {} });
    expect(spec).toMatchObject({
      name: 'gpt',
      modelType: 'chat',
      provider: 'openai',
      providerModelId: 'gpt-4.1',
      authStrategy: 'api_key',
      labels: { team: 'a' },
      contextWindow: 1000,
      capabilities: ['vision'],
    });
    expect(spec.maxOutputTokens).toBeUndefined();
  });
});

describe('toModelRow', () => {
  it('has the shape of the list rows and says only whether a credential exists', () => {
    const row = toModelRow(apiModel);
    expect(row).toMatchObject({
      id: 'm1',
      name: 'gpt',
      provider: 'openai',
      model_id: 'gpt-4.1',
      auth_strategy: 'api_key',
      is_active: true,
      lifecycle_status: 'active',
      model_type: 'chat',
      context_window: 1000,
      max_output_tokens: null,
      capabilities: ['vision'],
      validation_status: null,
    });
    expect(row.auth_config_secret_id).not.toBeNull();
    expect(toModelRow({ ...apiModel, hasCredential: false }).auth_config_secret_id).toBeNull();
    expect(toModelRow({ ...apiModel, isActive: false }).lifecycle_status).toBe('archived');
  });
});

describe('toModelCredential for none', () => {
  it('returns no credential even if a key is left in the form', () => {
    expect(
      toModelCredential({
        name: 'o', provider: 'ollama', model_id: 'llama3', auth_strategy: 'none',
        auth_config: { apiKey: 'leftover' }, is_active: true, model_type: 'chat', capabilities: [],
      }),
    ).toBeUndefined();
  });
});

describe('toFormData', () => {
  it('fills the form without any secret and flags a missing credential', () => {
    const { form, needsCredential } = toFormData(apiModel);
    expect(form.model_id).toBe('gpt-4.1');
    expect(form.auth_config).toEqual({ baseURL: 'https://x.test' });
    expect(needsCredential).toBe(false);
    expect(toFormData({ ...apiModel, hasCredential: false }).needsCredential).toBe(true);
  });

  it('does not ask for a credential for a strategy that has none', () => {
    expect(toFormData({ ...apiModel, authStrategy: 'iam', hasCredential: false }).needsCredential).toBe(true);
  });
});

describe('none strategy form data', () => {
  it('never asks for a credential for an ollama model with strategy none', () => {
    const none = { ...apiModel, provider: 'ollama', authStrategy: 'none', hasCredential: false };
    expect(toFormData(none).needsCredential).toBe(false);
  });
});

describe('filterAndPage', () => {
  const rows = Array.from({ length: 20 }, (_, i) =>
    toModelRow({
      ...apiModel,
      id: `m${i}`,
      name: `model-${String(i).padStart(2, '0')}`,
      provider: i % 2 ? 'anthropic' : 'openai',
      isActive: i % 4 !== 0,
    }),
  );

  it('pages by 15 and clamps a page past the end', () => {
    const first = filterAndPage(rows, {}, 1);
    expect(first.data).toHaveLength(15);
    expect(first.pageCount).toBe(2);
    expect(filterAndPage(rows, {}, 9).page).toBe(2);
    expect(filterAndPage(rows, {}, 2).data).toHaveLength(5);
  });

  it('filters by search text, provider and status', () => {
    expect(filterAndPage(rows, { query: 'MODEL-03' }, 1).total).toBe(1);
    expect(filterAndPage(rows, { provider: 'anthropic' }, 1).total).toBe(10);
    expect(filterAndPage(rows, { status: 'inactive' }, 1).total).toBe(5);
    expect(filterAndPage(rows, { status: 'active' }, 1).total).toBe(15);
  });

  it('reports one empty page when nothing matches', () => {
    const empty = filterAndPage(rows, { query: 'zzz' }, 1);
    expect(empty).toMatchObject({ total: 0, page: 1, pageCount: 1, data: [] });
  });
});
