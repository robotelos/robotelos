// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { beforeEach, describe, expect, it, vi } from 'vitest';

// What the client sends against the Skills service (api/proto/robotelos/controlplane/v1/skills.proto), call by call:
// the spec under "spec", the lock as expectedVersion or force, lists by page token.
const controlApi = vi.fn();
vi.mock('server-only', () => ({}));
vi.mock('~/lib/control-api', () => ({ controlApi }));

const api = await import('./skill-api');

const spec = {
  name: 's',
  description: 'd',
  scope: 'team',
  instructions: 'do it',
  modality: 'text',
  channels: ['web'],
  examples: ['a'],
  toolIds: [],
  features: {},
} as never;

beforeEach(() => controlApi.mockReset());

describe('skill api client', () => {
  it('creates with the spec under "spec"', async () => {
    controlApi.mockResolvedValue({ id: 's1' });
    await api.createApiSkill('a1', spec);
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/skills', { method: 'POST', body: { spec } });
  });

  it('updates naming the version the spec was built on, and no force', async () => {
    controlApi.mockResolvedValue({ id: 's1' });
    await api.updateApiSkill('a1', 's1', spec, 3, false);
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/skills/s1', { method: 'PUT', body: { spec, expectedVersion: 3 } });
  });

  it('forces an update without naming a version', async () => {
    controlApi.mockResolvedValue({ id: 's1' });
    await api.updateApiSkill('a1', 's1', spec, 3, true);
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/skills/s1', { method: 'PUT', body: { spec, force: true } });
  });

  it('deletes naming the version in the query', async () => {
    controlApi.mockResolvedValue(undefined);
    await api.deleteApiSkill('a1', 's1', { expectedVersion: 5 });
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/skills/s1?expectedVersion=5', { method: 'DELETE' });
  });

  it('reads the page asked for by walking the tokens, and sends the search with every request', async () => {
    controlApi
      .mockResolvedValueOnce({ skills: [{ id: 'a' }], nextPageToken: 't1', totalSize: 12 })
      .mockResolvedValueOnce({ skills: [{ id: 'b' }], totalSize: 12 });
    const result = await api.listApiSkills('a1', { page: 2, pageSize: 10, query: ' x ' });
    expect(controlApi).toHaveBeenNthCalledWith(1, '/api/v1/accounts/a1/skills?pageSize=10&query=x');
    expect(controlApi).toHaveBeenNthCalledWith(2, '/api/v1/accounts/a1/skills?pageSize=10&query=x&pageToken=t1');
    expect(result).toEqual({ skills: [{ id: 'b' }], total: 12, page: 2, pageSize: 10, pageCount: 2 });
  });

  it('reads every version of a skill, page by page', async () => {
    controlApi.mockResolvedValueOnce({ versions: [{ id: 'v2' }], nextPageToken: 'x' }).mockResolvedValueOnce({ versions: [{ id: 'v1' }] });
    expect((await api.listApiSkillVersions('a1', 's1')).map((v) => v.id)).toEqual(['v2', 'v1']);
    expect(controlApi).toHaveBeenNthCalledWith(1, '/api/v1/accounts/a1/skills/s1/versions?pageSize=100');
    expect(controlApi).toHaveBeenNthCalledWith(2, '/api/v1/accounts/a1/skills/s1/versions?pageSize=100&pageToken=x');
  });
});
