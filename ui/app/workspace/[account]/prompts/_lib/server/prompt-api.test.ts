// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { beforeEach, describe, expect, it, vi } from 'vitest';

// What the client sends against the Prompts service (api/proto/robotelos/controlplane/v1/prompts.proto), call by call:
// the spec under "spec", the lock as expectedVersion or force, lists by page token.
const controlApi = vi.fn();
vi.mock('server-only', () => ({}));
vi.mock('~/lib/control-api', () => ({ controlApi }));

const api = await import('./prompt-api');

const spec = {
  name: 'p',
  description: '',
  promptType: 'chat',
  scope: 'team',
  content: 'hi',
  args: [],
  features: {},
  outputMode: '',
  outputEnumValues: [],
  outputExamples: [],
  outputStrict: false,
};

beforeEach(() => controlApi.mockReset());

describe('prompt api client', () => {
  it('creates with the spec under "spec"', async () => {
    controlApi.mockResolvedValue({ prompt: { id: 'p1' } });
    await api.createApiPrompt('a1', spec);
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/prompts', { method: 'POST', body: { spec } });
  });

  it('updates naming the version the spec was built on, and no force', async () => {
    controlApi.mockResolvedValue({ prompt: { id: 'p1' } });
    await api.updateApiPrompt('a1', 'p1', spec, 4, false);
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/prompts/p1', { method: 'PUT', body: { spec, expectedVersion: 4 } });
  });

  it('forces an update without naming a version', async () => {
    controlApi.mockResolvedValue({ prompt: { id: 'p1' } });
    await api.updateApiPrompt('a1', 'p1', spec, 4, true);
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/prompts/p1', { method: 'PUT', body: { spec, force: true } });
  });

  it('deletes naming the version in the query', async () => {
    controlApi.mockResolvedValue(undefined);
    await api.deleteApiPrompt('a1', 'p1', { expectedVersion: 2 });
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/prompts/p1?expectedVersion=2', { method: 'DELETE' });
  });

  it('duplicates without a body', async () => {
    controlApi.mockResolvedValue({ id: 'p2' });
    await api.duplicateApiPrompt('a1', 'p1');
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/prompts/p1:duplicate', { method: 'POST' });
  });

  it('reads the page asked for by walking the tokens, and sends the filters with every request', async () => {
    controlApi
      .mockResolvedValueOnce({ prompts: [{ id: 'a' }], nextPageToken: 't1', totalSize: 3 })
      .mockResolvedValueOnce({ prompts: [{ id: 'b' }], nextPageToken: 't2', totalSize: 3 });
    const result = await api.listApiPrompts('a1', { page: 2, pageSize: 1, query: ' need ', promptType: 'chat', scope: 'team' });
    expect(controlApi).toHaveBeenNthCalledWith(1, '/api/v1/accounts/a1/prompts?pageSize=1&query=need&promptType=chat&scope=team');
    expect(controlApi).toHaveBeenNthCalledWith(2, '/api/v1/accounts/a1/prompts?pageSize=1&query=need&promptType=chat&scope=team&pageToken=t1');
    expect(result).toEqual({ prompts: [{ id: 'b' }], total: 3, page: 2, pageSize: 1, pageCount: 3 });
  });

  it('clamps a page past the end to the last page', async () => {
    controlApi
      .mockResolvedValueOnce({ prompts: [{ id: 'a' }], nextPageToken: 't1', totalSize: 2 })
      .mockResolvedValueOnce({ prompts: [{ id: 'b' }], totalSize: 2 });
    const result = await api.listApiPrompts('a1', { page: 99, pageSize: 1 });
    expect(result).toMatchObject({ prompts: [{ id: 'b' }], page: 2, pageCount: 2 });
  });

  it('reads every version of a prompt, page by page', async () => {
    controlApi
      .mockResolvedValueOnce({ versions: [{ id: 'v2' }], nextPageToken: 'x' })
      .mockResolvedValueOnce({ versions: [{ id: 'v1' }] });
    const versions = await api.listApiPromptVersions('a1', 'p1');
    expect(versions.map((v) => v.id)).toEqual(['v2', 'v1']);
    expect(controlApi).toHaveBeenNthCalledWith(1, '/api/v1/accounts/a1/prompts/p1/versions?pageSize=100');
    expect(controlApi).toHaveBeenNthCalledWith(2, '/api/v1/accounts/a1/prompts/p1/versions?pageSize=100&pageToken=x');
  });
});
