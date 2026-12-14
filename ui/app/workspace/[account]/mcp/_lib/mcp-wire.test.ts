// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import {
  type ApiMcpBinding,
  type ApiMcpServer,
  type ApiMcpTool,
  type ApiMcpToolCall,
  bindingSecrets,
  classifyRefusal,
  primaryBinding,
  selectServers,
  selectTools,
  serverListNeedsArchived,
  toBindingCredential,
  toBindingSpec,
  toCallOutcome,
  toServerDetail,
  toServerRow,
  toServerSpec,
  toToolDetail,
  toToolOptions,
  toToolRow,
} from './mcp-wire';

const server = (over: Partial<ApiMcpServer> = {}): ApiMcpServer => ({
  id: 's1',
  name: 'billing',
  title: 'Billing',
  transport: 'streamable_http',
  authType: 'api_key',
  authConfig: { header: 'X-Api-Key' },
  version: 4,
  environments: ['all'],
  toolCount: 3,
  lastSyncedAt: '2026-11-02T10:00:00Z',
  createdAt: '2026-11-01T10:00:00Z',
  updatedAt: '2026-11-02T10:00:00Z',
  ...over,
});

const binding = (over: Partial<ApiMcpBinding> = {}): ApiMcpBinding => ({
  id: 'b1',
  serverId: 's1',
  environment: 'all',
  url: 'https://billing.example.test/mcp',
  secretRef: 'secret://mcp-bindings/b1',
  hasCredential: true,
  status: 'healthy',
  healthPercentage: 90,
  version: 2,
  ...over,
});

const tool = (over: Partial<ApiMcpTool> = {}): ApiMcpTool => ({
  id: 't1',
  serverId: 's1',
  name: 'list-invoices',
  description: 'Lists invoices',
  inputSchema: { type: 'object', properties: { limit: { type: 'number' } } },
  needsApproval: false,
  version: 1,
  ...over,
});

describe('server spec', () => {
  it('sends the contract and the header of the api key as the only config, with no address and no secret', () => {
    expect(
      toServerSpec({
        name: 'billing',
        title: undefined,
        description: undefined,
        url: 'https://billing.example.test/mcp',
        transport_type: 'streamable_http',
        auth_type: 'api_key',
        api_key: 'k-123',
        header_name: 'X-Api-Key',
        forward_user_token: false,
      }),
    ).toEqual({
      name: 'billing',
      title: '',
      description: '',
      transport: 'streamable_http',
      authType: 'api_key',
      authConfig: { header: 'X-Api-Key' },
      forwardUserToken: false,
    });
  });

  it('takes the address as the first binding, in the environment the form names', () => {
    expect(toBindingSpec({ url: 'https://billing.example.test/mcp', environment_name: 'prod' })).toEqual({ environment: 'prod', url: 'https://billing.example.test/mcp' });
  });

  it('makes it the default binding, for every environment, when none is named', () => {
    expect(toBindingSpec({ url: 'https://billing.example.test/mcp' })).toEqual({ environment: 'all', url: 'https://billing.example.test/mcp' });
  });

  it('sends the user name of basic authentication as config and the password as the credential', () => {
    const spec = toServerSpec({
      name: 'a',
      url: 'https://a.example.test',
      transport_type: 'sse',
      auth_type: 'basic_auth',
      username: 'alex',
      password: 'pw',
    });
    expect(spec.authConfig).toEqual({ username: 'alex' });
    expect(spec).not.toHaveProperty('secret');
    expect(toBindingCredential({ name: 'a', url: 'https://a.example.test', transport_type: 'sse', auth_type: 'basic_auth', username: 'alex', password: 'pw' })).toBe('pw');
    expect(spec.transport).toBe('sse');
  });

  it('sends no config and no secret without authentication, and leaves an empty header out', () => {
    const none = toServerSpec({ name: 'a', url: 'https://a.example.test', transport_type: 'sse', auth_type: 'none', api_key: 'left over' });
    expect(none.authConfig).toEqual({});
    expect(toBindingCredential({ name: 'a', url: 'https://a.example.test', transport_type: 'sse', auth_type: 'none', api_key: 'left over' })).toBeUndefined();
    const key = toServerSpec({ name: 'a', url: 'https://a.example.test', transport_type: 'sse', auth_type: 'api_key', api_key: '', header_name: '' });
    expect(key.authConfig).toEqual({});
    expect(toBindingCredential({ name: 'a', url: 'https://a.example.test', transport_type: 'sse', auth_type: 'api_key', api_key: '  ', header_name: '' })).toBeUndefined();
    expect(toBindingCredential({ name: 'a', url: 'https://a.example.test', transport_type: 'sse', auth_type: 'api_key', api_key: 'k-9' })).toBe('k-9');
  });
});

describe('server mapping', () => {
  it('maps a server to the detail the edit form reads, without any secret', () => {
    expect(toServerDetail(server(), binding())).toMatchObject({
      id: 's1',
      name: 'billing',
      title: 'Billing',
      description: '',
      url: 'https://billing.example.test/mcp',
      transport_type: 'streamable_http',
      auth_type: 'api_key',
      header_name: 'X-Api-Key',
      username: '',
      has_secret: true,
      forward_user_token: false,
      status: 'healthy',
      binding_environment: 'all',
      version: 4,
    });
  });

  it('fills what the API leaves out: sse and no authentication', () => {
    const bare = toServerDetail({ id: 's', name: 'n', version: 1 } as ApiMcpServer);
    expect(bare).toMatchObject({ url: '', transport_type: 'sse', auth_type: 'none', header_name: '', username: '', has_secret: false, status: 'unknown', binding_environment: 'all' });
  });

  it('maps a list row, with the archived state and the health', () => {
    expect(toServerRow(server(), binding())).toMatchObject({
      id: 's1',
      name: 'billing',
      title: 'Billing',
      url: 'https://billing.example.test/mcp',
      status: 'healthy',
      healthPercentage: 90,
      version: 4,
      environment: '',
      toolCount: 3,
      authType: 'api_key',
      archived: false,
      lastSyncedAt: '2026-11-02T10:00:00Z',
    });
    expect(toServerRow(server({ archivedAt: '2026-11-03T10:00:00Z' })).archived).toBe(true);
    expect(toServerRow(server()).status).toBe('unknown'); // no binding read: no health
    expect(toServerRow(server(), binding({ environment: 'prod' })).environment).toBe('prod');
  });
});

describe('server list', () => {
  const servers = [
    server({ id: 'a', name: 'alpha' }),
    server({ id: 'b', name: 'beta', title: 'Payments' }),
    server({ id: 'c', name: 'gamma', archivedAt: '2026-11-03T10:00:00Z' }),
  ];
  const bindings = new Map([
    ['a', binding({ serverId: 'a', status: 'healthy', url: 'https://alpha.example.test/mcp' })],
    ['b', binding({ serverId: 'b', status: 'unhealthy', url: 'https://beta.example.test/mcp' })],
  ]);

  it('shows the active servers by default and for connected', () => {
    expect(selectServers(servers, {}).rows.map((s) => s.id)).toEqual(['a', 'b']);
    expect(selectServers(servers, { status: 'connected' }).rows.map((s) => s.id)).toEqual(['a', 'b']);
  });

  it('shows the archived servers for disconnected', () => {
    expect(selectServers(servers, { status: 'disconnected' }).rows.map((s) => s.id)).toEqual(['c']);
  });

  it('filters by health, and ignores a status it does not know', () => {
    expect(selectServers(servers, { status: 'unhealthy' }, bindings).rows.map((s) => s.id)).toEqual(['b']);
    expect(selectServers(servers, { status: 'bogus' }, bindings).rows.map((s) => s.id)).toEqual(['a', 'b']);
  });

  it('searches name, title and url, ignoring case', () => {
    expect(selectServers(servers, { query: 'PAYMENTS' }).rows.map((s) => s.id)).toEqual(['b']);
    expect(selectServers(servers, { query: 'alp' }).rows.map((s) => s.id)).toEqual(['a']);
    expect(selectServers(servers, { query: 'beta.example' }, bindings).rows.map((s) => s.id)).toEqual(['b']);
  });

  it('pages the result and reports the total', () => {
    const many = Array.from({ length: 25 }, (_, i) => server({ id: `s${i}`, name: `srv-${String(i).padStart(2, '0')}` }));
    const second = selectServers(many, { page: 2, pageSize: 10 });
    expect(second.rows.map((s) => s.id)).toEqual(many.slice(10, 20).map((s) => s.id));
    expect(second).toMatchObject({ count: 25, pageCount: 3, page: 2, pageSize: 10 });
    expect(selectServers([], {})).toMatchObject({ count: 0, pageCount: 1 });
  });

  it('asks the API for archived servers only when the filter needs them', () => {
    expect(serverListNeedsArchived('disconnected')).toBe(true);
    expect(serverListNeedsArchived('connected')).toBe(false);
    expect(serverListNeedsArchived(undefined)).toBe(false);
  });
});

describe('the binding a page shows', () => {
  it('is the default binding when there is one, otherwise the first', () => {
    const dev = binding({ id: 'd', environment: 'dev' });
    const all = binding({ id: 'a', environment: 'all' });
    expect(primaryBinding([dev, all])).toBe(all);
    expect(primaryBinding([dev])).toBe(dev);
    expect(primaryBinding([])).toBeUndefined();
  });
});

describe('the credentials of the bindings', () => {
  it('names one secret per binding by the binding id, labelled with its environment', () => {
    const out = bindingSecrets([
      binding({ id: 'b-all', environment: 'all', secretRef: 'secret://mcp-bindings/b-all' }),
      binding({ id: 'b-dev', environment: 'dev', secretRef: 'secret://mcp-bindings/b-dev' }),
    ]);
    expect(out).toEqual([
      { id: 'b-all', label: 'Binding: all environments' },
      { id: 'b-dev', label: 'Binding: dev' },
    ]);
  });

  it('leaves out a binding without a reference of its kind', () => {
    expect(bindingSecrets([binding({ id: 'b1', secretRef: undefined }), binding({ id: 'b2', secretRef: 'secret://models/b2' })])).toEqual([]);
  });
});

describe('tools', () => {
  const servers = [server({ id: 's1', name: 'billing' }), server({ id: 's2', name: 'support', title: undefined })];
  const tools = [
    tool({ id: 't1', serverId: 's1', name: 'list-invoices' }),
    tool({ id: 't2', serverId: 's1', name: 'refund', title: 'Refund a payment', description: 'Pays money back', needsApproval: true }),
    tool({ id: 't3', serverId: 's2', name: 'list-tickets', description: 'Lists tickets' }),
  ];

  it('maps a row with the server name and the approval', () => {
    expect(toToolRow(tools[1]!, servers)).toMatchObject({ id: 't2', name: 'refund', title: 'Refund a payment', needsApproval: true, serverName: 'billing', serverId: 's1' });
    expect(toToolRow(tool({ serverId: 'gone' }), servers).serverName).toBe('');
  });

  it('filters by server and by text, and pages', () => {
    expect(selectTools(tools, servers, { serverId: 's2' }).rows.map((t) => t.id)).toEqual(['t3']);
    expect(selectTools(tools, servers, { query: 'payment' }).rows.map((t) => t.id)).toEqual(['t2']);
    expect(selectTools(tools, servers, { query: 'LIST' }).rows.map((t) => t.id)).toEqual(['t1', 't3']);
    expect(selectTools(tools, servers, { pageSize: 2, page: 2 })).toMatchObject({ count: 3, pageCount: 2 });
  });

  it('maps a tool to the detail of the test page', () => {
    expect(toToolDetail(tools[0]!)).toMatchObject({
      id: 't1',
      server_id: 's1',
      name: 'list-invoices',
      title: null,
      description: 'Lists invoices',
      input_schema: { type: 'object', properties: { limit: { type: 'number' } } },
      output_schema: null,
      needs_approval: false,
    });
  });
});

describe('tool options of a skill', () => {
  const servers = [
    server({ id: 's1', name: 'billing', title: 'Billing' }),
    server({ id: 's2', name: 'old', title: undefined, archivedAt: '2026-11-03T10:00:00Z' }),
  ];
  const tools = [tool({ id: 't1', serverId: 's1' }), tool({ id: 't2', serverId: 's2', name: 'legacy' })];

  it('offers the tools of servers that are not archived, labelled by server', () => {
    expect(toToolOptions(servers, tools)).toEqual([
      { id: 't1', name: 'list-invoices', title: null, description: 'Lists invoices', serverId: 's1', serverName: 'Billing', archived: false },
    ]);
  });

  it('keeps a tool the skill already allows although its server was archived, so a save does not drop it', () => {
    const options = toToolOptions(servers, tools, ['t2']);
    expect(options.map((o) => o.id)).toEqual(['t1', 't2']);
    expect(options[1]).toMatchObject({ archived: true, serverName: 'old' });
  });
});

describe('the outcome of a test call', () => {
  const attempt = (over: Partial<ApiMcpToolCall>): ApiMcpToolCall => ({ id: 'a1', toolId: 't1', status: 'SUCCEEDED', approved: false, ...over });

  it('is a success with the result', () => {
    expect(toCallOutcome(attempt({ result: { ok: true } }))).toEqual({ kind: 'succeeded', result: { ok: true }, error: '' });
  });

  it('is a failure with the error of the server', () => {
    expect(toCallOutcome(attempt({ status: 'FAILED', error: 'boom' }))).toEqual({ kind: 'failed', result: null, error: 'boom' });
  });

  it('keeps an unknown outcome unknown: the tool may have run', () => {
    expect(toCallOutcome(attempt({ status: 'UNKNOWN', error: 'timeout' })).kind).toBe('unknown');
  });

  it('never shows an attempt that is still pending, or one it cannot read, as a success or a failure', () => {
    expect(toCallOutcome(attempt({ status: 'PENDING' })).kind).toBe('unknown');
    expect(toCallOutcome(attempt({ status: 'SOMETHING' })).kind).toBe('unknown');
  });
});

describe('refusals', () => {
  const refuse = (status: number, grpcCode: number, message: string) => classifyRefusal({ status, grpcCode, message, details: [] });

  it('reads a taken name as a field error on the name', () => {
    expect(refuse(409, 6, 'an MCP server with this name already exists')).toMatchObject({ code: 'name_taken', fields: { name: 'an MCP server with this name already exists' } });
  });

  it('tells a server in use from an invalid request, both are a 400 on the wire', () => {
    expect(refuse(400, 9, 'a skill version or an agent uses a tool of this server; archive the server instead')).toMatchObject({ code: 'in_use' });
    expect(refuse(400, 3, 'name: value does not match')).toMatchObject({ code: 'mcp_invalid' });
  });

  it('names the other preconditions', () => {
    expect(refuse(400, 9, 'the MCP server is archived')).toMatchObject({ code: 'archived' });
    expect(refuse(400, 9, 'the tool needs an explicit confirmation')).toMatchObject({ code: 'approval_required' });
    expect(refuse(400, 9, 'the address is not allowed')).toMatchObject({ code: 'blocked_address' });
    expect(refuse(400, 9, 'the server URL is not allowed')).toMatchObject({ code: 'blocked_address' });
    expect(refuse(400, 9, 'the server refused the authentication')).toMatchObject({ code: 'server_refused' });
  });

  it('maps an unreachable server and a timeout to their own codes', () => {
    expect(refuse(503, 14, 'the server cannot be reached')).toMatchObject({ code: 'unreachable' });
    expect(refuse(504, 4, 'the server did not answer in time')).toMatchObject({ code: 'timeout' });
  });

  it('maps forbidden and not found, and leaves a fault alone', () => {
    expect(refuse(403, 7, 'x')).toMatchObject({ code: 'forbidden' });
    expect(refuse(404, 5, 'x')).toMatchObject({ code: 'not_found' });
    expect(refuse(500, 13, 'the MCP server operation failed')).toBeNull();
    expect(refuse(502, 0, 'The Control API is not reachable.')).toBeNull();
  });

  it('carries the field violations of an invalid request', () => {
    const refusal = classifyRefusal({
      status: 400,
      grpcCode: 3,
      message: 'invalid',
      details: [{ fieldViolations: [{ field: 'spec.url', description: 'must be a URI' }] }],
    });
    expect(refusal).toMatchObject({ code: 'mcp_invalid', fields: { url: 'must be a URI' } });
  });
});
