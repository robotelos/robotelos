// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { beforeEach, describe, expect, it, vi } from 'vitest';

// What the client sends against the McpServers service (api/proto/robotelos/controlplane/v1/mcp_servers.proto), call by
// call, as the CLI does (runtime/cmd/robotelos/mcpservercmds.go): a server is created with its first binding, the address
// and the health belong to the binding, the credential goes to the credential intake at the binding's reference.
const controlApi = vi.fn();
const putCredential = vi.fn();
vi.mock('server-only', () => ({}));
vi.mock('~/lib/control-api', () => ({ controlApi, putCredential }));

const api = await import('./mcp-api');

const spec = {
  name: 'billing',
  title: '',
  description: '',
  transport: 'streamable_http',
  authType: 'none',
  authConfig: {},
  forwardUserToken: false,
};

beforeEach(() => {
  controlApi.mockReset();
  putCredential.mockReset();
});

describe('mcp server api client', () => {
  it('creates with the spec and the initial binding, which holds the address', async () => {
    controlApi.mockResolvedValue({ id: 's1' });
    await api.createApiMcpServer('a1', spec, { environment: 'all', url: 'https://x.test/mcp' });
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/mcp-servers', {
      method: 'POST',
      body: { spec, initialBinding: { environment: 'all', url: 'https://x.test/mcp' } },
    });
  });

  it('updates naming the version, or forced and then without one', async () => {
    controlApi.mockResolvedValue({ id: 's1' });
    await api.updateApiMcpServer('a1', 's1', spec, 3, false);
    await api.updateApiMcpServer('a1', 's1', spec, 3, true);
    expect(controlApi).toHaveBeenNthCalledWith(1, '/api/v1/accounts/a1/mcp-servers/s1', { method: 'PUT', body: { spec, expectedVersion: 3 } });
    expect(controlApi).toHaveBeenNthCalledWith(2, '/api/v1/accounts/a1/mcp-servers/s1', { method: 'PUT', body: { spec, force: true } });
  });

  it('archives, unarchives and deletes naming the version in the query', async () => {
    controlApi.mockResolvedValue({});
    await api.archiveApiMcpServer('a1', 's1', { expectedVersion: 2 });
    await api.unarchiveApiMcpServer('a1', 's1', { expectedVersion: 2 });
    await api.deleteApiMcpServer('a1', 's1', { expectedVersion: 2 });
    expect(controlApi).toHaveBeenNthCalledWith(1, '/api/v1/accounts/a1/mcp-servers/s1:archive?expectedVersion=2', { method: 'POST' });
    expect(controlApi).toHaveBeenNthCalledWith(2, '/api/v1/accounts/a1/mcp-servers/s1:unarchive?expectedVersion=2', { method: 'POST' });
    expect(controlApi).toHaveBeenNthCalledWith(3, '/api/v1/accounts/a1/mcp-servers/s1?expectedVersion=2', { method: 'DELETE' });
  });

  it('lists every page by token, with archived servers only when asked', async () => {
    controlApi.mockResolvedValueOnce({ servers: [{ id: 'a' }], nextPageToken: 'x' }).mockResolvedValueOnce({ servers: [{ id: 'b' }] });
    expect((await api.listApiMcpServers('a1', true)).map((s) => s.id)).toEqual(['a', 'b']);
    expect(controlApi).toHaveBeenNthCalledWith(1, '/api/v1/accounts/a1/mcp-servers?pageSize=100&includeArchived=true');
    expect(controlApi).toHaveBeenNthCalledWith(2, '/api/v1/accounts/a1/mcp-servers?pageSize=100&includeArchived=true&pageToken=x');
  });

  it('lists every page of the tools of a server', async () => {
    controlApi.mockResolvedValueOnce({ tools: [{ id: 't1' }], nextPageToken: 'x' }).mockResolvedValueOnce({ tools: [{ id: 't2' }] });
    expect((await api.listApiMcpTools('a1', 's1')).map((t) => t.id)).toEqual(['t1', 't2']);
    expect(controlApi).toHaveBeenNthCalledWith(1, '/api/v1/accounts/a1/mcp-servers/s1/tools?pageSize=100');
    expect(controlApi).toHaveBeenNthCalledWith(2, '/api/v1/accounts/a1/mcp-servers/s1/tools?pageSize=100&pageToken=x');
  });

  it('syncs and checks health in the environment given, and in the default one without it', async () => {
    controlApi.mockResolvedValue({ tools: [] });
    await api.syncApiMcpServerTools('a1', 's1');
    await api.syncApiMcpServerTools('a1', 's1', 'prod');
    await api.checkApiMcpServerHealth('a1', 's1', 'stg');
    expect(controlApi).toHaveBeenNthCalledWith(1, '/api/v1/accounts/a1/mcp-servers/s1:syncTools', { method: 'POST' });
    expect(controlApi).toHaveBeenNthCalledWith(2, '/api/v1/accounts/a1/mcp-servers/s1:syncTools?environment=prod', { method: 'POST' });
    expect(controlApi).toHaveBeenNthCalledWith(3, '/api/v1/accounts/a1/mcp-servers/s1:checkHealth?environment=stg', { method: 'POST' });
  });
});

describe('mcp binding api client', () => {
  it('lists the bindings of a server', async () => {
    controlApi.mockResolvedValue({ bindings: [{ id: 'b1', environment: 'all' }] });
    expect(await api.listApiMcpBindings('a1', 's1')).toEqual([{ id: 'b1', environment: 'all' }]);
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/mcp-servers/s1/bindings');
  });

  it('changes the address of the binding of an environment, naming the binding version', async () => {
    controlApi.mockResolvedValue({ id: 'b1' });
    await api.updateApiMcpBinding('a1', 's1', 'all', 'https://y.test/mcp', { expectedVersion: 2 });
    expect(controlApi).toHaveBeenCalledWith('/api/v1/accounts/a1/mcp-servers/s1/bindings/all', {
      method: 'PUT',
      body: { url: 'https://y.test/mcp', expectedVersion: 2 },
    });
  });

  it('writes the credential of a binding to the intake, at the reference the binding names', async () => {
    await api.setApiMcpBindingCredential('a1', { id: 'b1', secretRef: 'secret://mcp-bindings/b1' }, 'k-1');
    expect(putCredential).toHaveBeenCalledWith('a1', 'secret://mcp-bindings/b1', 'k-1');
  });

  it('falls back to the conventional reference of a binding', async () => {
    await api.setApiMcpBindingCredential('a1', { id: 'b1' }, 'k-1');
    expect(putCredential).toHaveBeenCalledWith('a1', 'secret://mcp-bindings/b1', 'k-1');
  });
});
