// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { filterMcpOAuthClients, parseStatus, toMcpOAuthClientRow } from './mcp-oauth-client-wire';

const rows = [
  toMcpOAuthClientRow({ id: 'u1', clientId: 'c1', name: 'Codex', redirectUris: ['http://127.0.0.1:33333/callback'], status: 'pending', sessions: 2 }),
  toMcpOAuthClientRow({ id: 'u2', clientId: 'c2', name: 'Claude', redirectUris: ['https://claude.ai/api/mcp/auth_callback'], status: 'trusted' }),
  toMcpOAuthClientRow({ id: 'u3', clientId: 'c3', name: '', status: 'blocked' }),
];

describe('toMcpOAuthClientRow', () => {
  it('keeps the fields and names a client without a name as none', () => {
    expect(rows[0]).toEqual({ id: 'u1', client_id: 'c1', client_name: 'Codex', redirect_uris: ['http://127.0.0.1:33333/callback'], status: 'pending', sessions: 2 });
    expect(rows[2]!.client_name).toBeNull();
    expect(rows[1]!.sessions).toBe(0);
  });

  it('treats an unknown status as pending, the cautious reading', () => {
    expect(toMcpOAuthClientRow({ id: 'x', status: 'whatever' }).status).toBe('pending');
  });
});

describe('filterMcpOAuthClients', () => {
  it('drops an unknown status instead of returning nothing', () => {
    expect(parseStatus('nope')).toBeUndefined();
    expect(filterMcpOAuthClients(rows, { status: 'nope' })).toHaveLength(3);
  });

  it('filters by status and by name, client id or redirect URI, ignoring case', () => {
    expect(filterMcpOAuthClients(rows, { status: 'trusted' }).map((r) => r.id)).toEqual(['u2']);
    expect(filterMcpOAuthClients(rows, { query: 'CODEX' }).map((r) => r.id)).toEqual(['u1']);
    expect(filterMcpOAuthClients(rows, { query: 'claude.ai' }).map((r) => r.id)).toEqual(['u2']);
    expect(filterMcpOAuthClients(rows, { query: 'c3' }).map((r) => r.id)).toEqual(['u3']);
    expect(filterMcpOAuthClients(rows, { query: 'codex', status: 'trusted' })).toEqual([]);
  });
});