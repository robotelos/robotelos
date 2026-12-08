// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// The client of the Agents service of the Platform API (api/proto/robotelos/controlplane/v1/platform.proto). Each test
// states the exact request a function sends (method, path, query, JSON body), as the gateway takes it and as the CLI
// sends it (runtime/cmd/robotelos/agentcmds.go), against a fetch that records what it was asked.

vi.mock('server-only', () => ({}));
vi.mock('next/headers', () => ({
  headers: async () => new Headers({ cookie: 'session=abc', host: 'web.test' }),
}));
// The request cache of React belongs to a server render; here every call goes out.
vi.mock('react', async (original) => ({
  ...(await original<typeof import('react')>()),
  cache: <T>(fn: T) => fn,
}));

const api = await import('./agent-api');

interface Sent {
  method: string;
  path: string;
  query: Record<string, string>;
  body: unknown;
}

let sent: Sent[] = [];
let answer: unknown = {};

beforeEach(() => {
  sent = [];
  answer = {};
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: URL | string, init?: RequestInit) => {
      const url = new URL(String(input));
      sent.push({
        method: init?.method ?? 'GET',
        path: url.pathname,
        query: Object.fromEntries(url.searchParams),
        body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
      });
      return new Response(JSON.stringify(answer), { status: 200, headers: { 'content-type': 'application/json' } });
    }),
  );
});

afterEach(() => vi.unstubAllGlobals());

const ACCOUNT = 'acc-1';
const AGENTS = `/api/v1/accounts/${ACCOUNT}/agents`;
const spec = { modelVersionId: 'mv-1', promptVersionId: 'pv-1', temperature: 0.4, mcpServers: [{ serverId: 's-1', tools: ['echo'] }] };

describe('the agents client of the Platform API', () => {
  it('lists a page by size and token, with the filters that are set and the order', async () => {
    answer = { agents: [{ id: 'a', name: 'a', version: 1 }], nextPageToken: 'next', totalSize: 7 };
    const page = await api.listApiAgents(ACCOUNT, { pageSize: 10, pageToken: 'tok', query: ' greet ', scope: 'personal', category: 'support', orderBy: 'name' });

    expect(sent).toEqual([
      { method: 'GET', path: AGENTS, query: { pageSize: '10', pageToken: 'tok', query: 'greet', scope: 'personal', category: 'support', orderBy: 'name' }, body: undefined },
    ]);
    expect(page).toEqual({ agents: [{ id: 'a', name: 'a', version: 1 }], nextPageToken: 'next', totalSize: 7 });
  });

  it('lists the first page without a token, and leaves out a scope the API does not know and empty filters', async () => {
    await api.listApiAgents(ACCOUNT, { pageSize: 50, scope: 'everything', query: '', category: ' ' });

    expect(sent[0]).toEqual({ method: 'GET', path: AGENTS, query: { pageSize: '50' }, body: undefined });
  });

  it('reads an agent and its draft at their own addresses', async () => {
    await api.getApiAgent(ACCOUNT, 'agent 1');
    await api.getApiAgentDraft(ACCOUNT, 'agent 1');

    expect(sent.map((request) => `${request.method} ${request.path}`)).toEqual([`GET ${AGENTS}/agent%201`, `GET ${AGENTS}/agent%201/draft`]);
  });

  it('creates an agent with its record beside the spec, which goes under "spec"', async () => {
    answer = { agent: { id: 'a-1', name: 'greeter', version: 1 }, draft: { agentId: 'a-1', revision: '0', spec } };
    const created = await api.createApiAgent(ACCOUNT, { name: 'greeter', description: 'Says hello', category: 'support', scope: 'team', spec });

    expect(sent).toEqual([{ method: 'POST', path: AGENTS, query: {}, body: { name: 'greeter', description: 'Says hello', category: 'support', scope: 'team', spec } }]);
    expect(created.agent.id).toBe('a-1');
  });

  it('updates the record (name, description, category) on the version it was built on', async () => {
    await api.updateApiAgent(ACCOUNT, 'a-1', { name: 'greeter', description: 'd', category: 'c' }, { expectedVersion: 4 });

    expect(sent).toEqual([{ method: 'PUT', path: `${AGENTS}/a-1`, query: {}, body: { name: 'greeter', description: 'd', category: 'c', expectedVersion: 4 } }]);
  });

  it('sends the visibility of the record when it is given', async () => {
    await api.updateApiAgent(ACCOUNT, 'a-1', { name: 'greeter', description: '', category: '', visibility: 'public' }, { expectedVersion: 4 });

    expect(sent[0]?.body).toEqual({ name: 'greeter', description: '', category: '', visibility: 'public', expectedVersion: 4 });
  });

  it('forces an update of the record without naming a version', async () => {
    await api.updateApiAgent(ACCOUNT, 'a-1', { name: 'greeter', description: '', category: '' }, { force: true });

    expect(sent[0]?.body).toEqual({ name: 'greeter', description: '', category: '', force: true });
  });

  it('replaces the draft on the revision it was built on, the spec under "spec"', async () => {
    await api.updateApiAgentDraft(ACCOUNT, 'a-1', spec, 3, false);

    expect(sent).toEqual([{ method: 'PUT', path: `${AGENTS}/a-1/draft`, query: {}, body: { spec, expectedRevision: 3, force: false } }]);
  });

  it('forces the draft on top of whatever revision it is at', async () => {
    await api.updateApiAgentDraft(ACCOUNT, 'a-1', spec, 3, true);

    expect(sent[0]?.body).toEqual({ spec, expectedRevision: 3, force: true });
  });

  it('creates a release from the draft at the revision the caller saw', async () => {
    answer = { id: 'v-2', agentId: 'a-1', number: 2, status: 'published' };
    const release = await api.createApiAgentRelease(ACCOUNT, 'a-1', 5);

    expect(sent).toEqual([{ method: 'POST', path: `${AGENTS}/a-1/releases`, query: {}, body: { expectedRevision: 5 } }]);
    expect(release.number).toBe(2);
  });

  it('lists the releases by page size, token and order', async () => {
    answer = { releases: [{ id: 'v-2', number: 2 }], totalSize: 2 };
    const page = await api.listApiAgentReleases(ACCOUNT, 'a-1', { pageSize: 1, orderBy: 'number desc' });
    await api.listApiAgentReleases(ACCOUNT, 'a-1', { pageSize: 100, pageToken: 'tok' });

    expect(sent).toEqual([
      { method: 'GET', path: `${AGENTS}/a-1/releases`, query: { pageSize: '1', orderBy: 'number desc' }, body: undefined },
      { method: 'GET', path: `${AGENTS}/a-1/releases`, query: { pageSize: '100', pageToken: 'tok' }, body: undefined },
    ]);
    expect(page).toEqual({ releases: [{ id: 'v-2', number: 2 }], nextPageToken: '', totalSize: 2 });
  });

  it('reads one release, with its artifact, by its number', async () => {
    await api.getApiAgentRelease(ACCOUNT, 'a-1', 3);

    expect(sent).toEqual([{ method: 'GET', path: `${AGENTS}/a-1/releases/3`, query: {}, body: undefined }]);
  });

  it('duplicates an agent as a team agent, or as a personal one of the caller', async () => {
    answer = { agent: { id: 'a-2', name: 'greeter-2', version: 1 }, draft: { agentId: 'a-2', revision: '0', spec } };
    await api.duplicateApiAgent(ACCOUNT, 'a-1', false);
    const copy = await api.duplicateApiAgent(ACCOUNT, 'a-1', true);

    expect(sent).toEqual([
      { method: 'POST', path: `${AGENTS}/a-1:duplicate`, query: {}, body: { personal: false } },
      { method: 'POST', path: `${AGENTS}/a-1:duplicate`, query: {}, body: { personal: true } },
    ]);
    expect(copy.agent.id).toBe('a-2');
  });

  it('deletes an agent on the version the delete was decided on, named in the query', async () => {
    await api.deleteApiAgent(ACCOUNT, 'a-1', { expectedVersion: 6 });

    expect(sent).toEqual([{ method: 'DELETE', path: `${AGENTS}/a-1`, query: { expectedVersion: '6' }, body: undefined }]);
  });

  it('forces a delete without naming a version', async () => {
    await api.deleteApiAgent(ACCOUNT, 'a-1', { force: true });

    expect(sent[0]).toEqual({ method: 'DELETE', path: `${AGENTS}/a-1`, query: { force: 'true' }, body: undefined });
  });

  it('sends the session of the signed-in user and the web origin on a write', async () => {
    await api.duplicateApiAgent(ACCOUNT, 'a-1', false);

    const init = vi.mocked(fetch).mock.calls[0]?.[1];
    const sentHeaders = new Headers(init?.headers);
    expect(sentHeaders.get('cookie')).toBe('session=abc');
    expect(sentHeaders.get('origin')).toBe('http://web.test');
  });
});
