// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { beforeEach, describe, expect, it, vi } from 'vitest';

// What the client sends, call by call, against the Models service (api/proto/robotelos/controlplane/v1/models.proto)
// and as the CLI sends it (runtime/cmd/robotelos/modelcmds.go): the spec under "spec", the lock as expectedVersion
// (or force), the list by page token, and no credential in the spec.
const controlApi = vi.fn();
const putCredential = vi.fn();
vi.mock('server-only', () => ({}));
vi.mock('~/lib/control-api', () => ({ controlApi, putCredential }));

const api = await import('./model-api');

const spec = {
  name: 'gpt',
  modelType: 'chat',
  provider: 'openai',
  providerModelId: 'gpt-4.1',
  authStrategy: 'api_key',
  authConfig: {},
  labels: {},
  capabilities: [],
};

beforeEach(() => {
  controlApi.mockReset();
  putCredential.mockReset();
});

describe('model api client', () => {
  it('creates with the spec under "spec"', async () => {
    controlApi.mockResolvedValue({ id: 'm1' });
    await api.createApiModel('a1', spec);
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/models', { method: 'POST', body: { spec } });
  });

  it('updates with the spec and the version the change was built on', async () => {
    controlApi.mockResolvedValue({ id: 'm1' });
    await api.updateApiModel('a1', 'm1', spec, { expectedVersion: 3 });
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/models/m1', { method: 'PUT', body: { spec, expectedVersion: 3 } });
  });

  it('forces an update only when asked to, and then names no version', async () => {
    controlApi.mockResolvedValue({ id: 'm1' });
    await api.updateApiModel('a1', 'm1', spec, { force: true });
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/models/m1', { method: 'PUT', body: { spec, force: true } });
  });

  it('archives and unarchives naming the version in the query', async () => {
    controlApi.mockResolvedValue({ id: 'm1' });
    await api.setApiModelArchived('a1', 'm1', true, { expectedVersion: 2 });
    await api.setApiModelArchived('a1', 'm1', false, { expectedVersion: 2 });
    expect(controlApi).toHaveBeenNthCalledWith(1, '/api/v1/accounts/a1/models/m1:archive?expectedVersion=2', { method: 'POST' });
    expect(controlApi).toHaveBeenNthCalledWith(2, '/api/v1/accounts/a1/models/m1:unarchive?expectedVersion=2', { method: 'POST' });
  });

  it('deletes naming the version, or forced', async () => {
    controlApi.mockResolvedValue(undefined);
    await api.deleteApiModel('a1', 'm1', { expectedVersion: 4 });
    await api.deleteApiModel('a1', 'm1', { force: true });
    expect(controlApi).toHaveBeenNthCalledWith(1, '/api/v1/accounts/a1/models/m1?expectedVersion=4', { method: 'DELETE' });
    expect(controlApi).toHaveBeenNthCalledWith(2, '/api/v1/accounts/a1/models/m1?force=true', { method: 'DELETE' });
  });

  it('lists every page by token, asking for the largest page', async () => {
    controlApi
      .mockResolvedValueOnce({ models: [{ id: 'a' }], nextPageToken: 'tok 1' })
      .mockResolvedValueOnce({ models: [{ id: 'b' }] });
    const models = await api.listApiModels('a1', true);
    expect(models.map((m) => m.id)).toEqual(['a', 'b']);
    expect(controlApi).toHaveBeenNthCalledWith(1, '/api/v1/accounts/a1/models?pageSize=100&includeArchived=true');
    expect(controlApi).toHaveBeenNthCalledWith(2, '/api/v1/accounts/a1/models?pageSize=100&includeArchived=true&pageToken=tok+1');
  });

  it('writes the credential to the intake under the reference of the model', async () => {
    await api.setApiModelCredential('a1', { id: 'm1', secretRef: 'secret://models/m1' }, 'sk-1');
    expect(putCredential).toHaveBeenCalledWith('a1', 'secret://models/m1', 'sk-1');
  });

  it('falls back to the conventional reference when the model carries none', async () => {
    await api.setApiModelCredential('a1', { id: 'm1' }, 'sk-1');
    expect(putCredential).toHaveBeenCalledWith('a1', 'secret://models/m1', 'sk-1');
  });
});
