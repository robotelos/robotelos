// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { beforeEach, describe, expect, it, vi } from 'vitest';

const patch = vi.fn();
const get = vi.fn();
const del = vi.fn();

vi.mock('@robotelos/control-api', () => ({
  ControlApiError: class ControlApiError extends Error {
    constructor(
      readonly status: number,
      message: string,
    ) {
      super(message);
      this.name = 'ControlApiError';
    }
  },
  createClient: () => ({
    GET: get,
    PATCH: patch,
    POST: vi.fn(),
    DELETE: del,
  }),
  unwrap: <T>(result: { data?: T; response: { ok: boolean } }): T => {
    if (!result.response.ok) throw new Error('failed');
    return result.data as T;
  },
}));

describe('accounts-client', () => {
  beforeEach(() => {
    vi.resetModules();
    patch.mockReset();
    get.mockReset();
    del.mockReset();
  });

  it('updates the personal account through the generated client path', async () => {
    patch.mockResolvedValue({
      data: { id: 'personal-1', name: 'Alex Updated', isPersonalAccount: true, accountRole: 'owner' },
      response: { ok: true },
    });
    const { updatePersonalAccount } = await import('./accounts-client');
    const account = await updatePersonalAccount({ name: 'Alex Updated' });
    expect(account.name).toBe('Alex Updated');
    expect(patch).toHaveBeenCalledWith('/api/v1/users/me/personal-account', {
      body: { name: 'Alex Updated' },
    });
  });

  it('updates picture URL and can clear it with an empty string', async () => {
    patch.mockResolvedValue({
      data: { id: 'personal-1', pictureUrl: 'https://cdn.example.test/a.png', isPersonalAccount: true },
      response: { ok: true },
    });
    const { updatePersonalAccount } = await import('./accounts-client');
    await updatePersonalAccount({ pictureUrl: 'https://cdn.example.test/a.png' });
    expect(patch).toHaveBeenLastCalledWith('/api/v1/users/me/personal-account', {
      body: { pictureUrl: 'https://cdn.example.test/a.png' },
    });
    patch.mockResolvedValue({ data: { id: 'personal-1' }, response: { ok: true } });
    await updatePersonalAccount({ pictureUrl: '' });
    expect(patch).toHaveBeenLastCalledWith('/api/v1/users/me/personal-account', {
      body: { pictureUrl: '' },
    });
  });

  it('deletes the personal account with confirm email in the DELETE body', async () => {
    del.mockResolvedValue({ data: undefined, response: { ok: true } });
    const { deletePersonalAccount } = await import('./accounts-client');
    await deletePersonalAccount('alex@example.test');
    expect(del).toHaveBeenCalledWith('/api/v1/users/me/personal-account', {
      body: { confirmEmail: 'alex@example.test' },
    });
  });
});