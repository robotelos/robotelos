// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { beforeEach, describe, expect, it, vi } from 'vitest';

import { ControlApiError, controlApi } from '~/lib/control-api';

import { toPersonaRow } from '../persona-wire';
import { deletePersonaAction } from './delete-persona-action';
import { updatePersonaAction } from './update-persona-action';

vi.mock('server-only', () => ({}));
vi.mock('next/cache', () => ({ revalidatePath: vi.fn() }));
vi.mock('~/lib/control-api', async (original) => ({
  ...(await original<typeof import('~/lib/control-api')>()),
  controlApi: vi.fn(),
}));

const api = vi.mocked(controlApi);
const input = toPersonaRow({ id: 'p1', name: 'Caller', scope: 'personal', ttsVoice: '', tone: 'Direct', knowledgeLevel: 'Expert', emotionalState: 'Neutral', version: 3 });
const moved = new ControlApiError(409, 'persona has changed', [
  { reason: 'VERSION_CONFLICT', metadata: { current_version: '5', attempted_version: '3' } },
]);
const taken = new ControlApiError(409, 'a persona with that name already exists');
const conflict = { success: false, error: 'persona has changed', conflict: 'version', currentVersion: 5 };

describe('persona actions', () => {
  beforeEach(() => {
    api.mockReset();
    api.mockResolvedValue({ version: 4 });
  });

  it('updates in one call, without re-reading the stored persona, and carries the scope', async () => {
    expect(await updatePersonaAction('acc', input)).toEqual({ success: true, version: 4 });
    expect(api).toHaveBeenCalledTimes(1);
    expect(api.mock.calls[0]![1]).toMatchObject({ method: 'PUT', body: { force: false, spec: { scope: 'personal' } } });
  });

  it('does not restore a cleared voice from the stored persona', async () => {
    api.mockResolvedValue({ version: 4, ttsVoice: 'stored', spokenLanguage: 'stored' });
    await updatePersonaAction('acc', { ...input, tts_voice: '', spoken_language: '' });
    expect(api.mock.calls.at(-1)![1]).toMatchObject({ body: { spec: { ttsVoice: '', spokenLanguage: '' } } });
  });

  it('forces an update when asked', async () => {
    await updatePersonaAction('acc', input, true);
    expect(api.mock.calls.at(-1)![1]).toMatchObject({ method: 'PUT', body: { expectedVersion: 3, force: true } });
  });

  it('forces a delete only when asked', async () => {
    await deletePersonaAction('acc', 'p1', 3);
    await deletePersonaAction('acc', 'p1', 3, true);
    expect(api.mock.calls[0]![0]).toContain('force=false');
    expect(api.mock.calls[1]![0]).toContain('force=true');
  });

  it('reports a version conflict with the current version', async () => {
    api.mockRejectedValue(moved);
    expect(await updatePersonaAction('acc', input)).toEqual(conflict);
    expect(await deletePersonaAction('acc', 'p1', 3)).toEqual(conflict);
  });

  it('reports a version conflict on delete, with the version it expected in the request', async () => {
    api.mockRejectedValue(moved);
    expect(await deletePersonaAction('acc', 'p1', 3)).toEqual(conflict);
    expect(api).toHaveBeenCalledTimes(1);
    expect(api.mock.calls[0]![0]).toContain('expectedVersion=3');
    expect(api.mock.calls[0]![1]).toMatchObject({ method: 'DELETE' });
  });

  it('does not take a 409 without the ErrorInfo for a version conflict', async () => {
    api.mockRejectedValue(taken);
    const refused = { success: false, error: taken.message };
    expect(await updatePersonaAction('acc', input)).toEqual(refused);
    expect(await deletePersonaAction('acc', 'p1', 3)).toEqual(refused);
  });

  it('rethrows a fault', async () => {
    api.mockRejectedValue(new Error('boom'));
    await expect(updatePersonaAction('acc', input)).rejects.toThrow('boom');
    await expect(deletePersonaAction('acc', 'p1', 3)).rejects.toThrow('boom');
  });
});
