// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { beforeEach, describe, expect, it, vi } from 'vitest';

const patch = vi.fn();
const get = vi.fn();
const del = vi.fn();
const post = vi.fn();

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
    POST: post,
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
    post.mockReset();
  });

  it('creates an account with the kind and returns the one the server set', async () => {
    post.mockResolvedValue({
      data: { id: 'team-1', name: 'Shop', accountRole: 'owner', kind: 'customers' },
      response: { ok: true },
    });
    const { createAccount } = await import('./accounts-client');
    const account = await createAccount('Shop', 'customers');
    expect(post).toHaveBeenCalledWith('/api/v1/accounts', { body: { name: 'Shop', kind: 'customers' } });
    expect(account.kind).toBe('customers');
  });

  it('leaves the kind out when none is chosen, so the server default applies', async () => {
    post.mockResolvedValue({ data: { id: 'team-2', name: 'Docs' }, response: { ok: true } });
    const { createAccount } = await import('./accounts-client');
    await createAccount('Docs');
    expect(post).toHaveBeenCalledWith('/api/v1/accounts', { body: { name: 'Docs' } });
  });

  it("asks for a conversation token for one environment and fleet, always naming both", async () => {
    post.mockResolvedValue({
      data: { accessToken: "jwt", expiresAt: "2026-12-13T12:05:00Z", participantId: "par_1", accountId: "acct-1" },
      response: { ok: true },
    });
    const { issueConversationToken } = await import("./accounts-client");
    const token = await issueConversationToken("acct-1", { environment: "dev", fleetId: "6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f" });
    expect(token).toEqual({ accessToken: "jwt", expiresAt: "2026-12-13T12:05:00Z", participantId: "par_1", accountId: "acct-1" });
    expect(post).toHaveBeenCalledWith("/api/v1/accounts/{accountId}/conversation-token", {
      params: { path: { accountId: "acct-1" } },
      body: { environment: "dev", fleetId: "6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f" },
    });
  });

  it("refuses a response without a token", async () => {
    post.mockResolvedValue({ data: {}, response: { ok: true } });
    const { issueConversationToken } = await import("./accounts-client");
    await expect(issueConversationToken("acct-1", { environment: "dev", fleetId: "f" })).rejects.toThrow();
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
