// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The mapping between the MCP pages and the Control API (the REST JSON of the McpServers service). The pages
// use snake case field names; the API speaks camel case and leaves out empty
// fields. Pure functions, so they are unit tested. There is no server side paging or filtering: the loaders
// list everything and these functions select the page.

import { fieldsFromDetails } from '../../skills/_lib/skill-wire';

type Struct = Record<string, unknown>;

/**
 * A server as the Control API returns it: the contract (transport, kind of authentication) and the catalog of its
 * tools. It has no address, no credential and no health: they belong to its bindings (`ApiMcpBinding`).
 */
export interface ApiMcpServer {
  id: string;
  name: string;
  title?: string;
  description?: string;
  transport?: string;
  authType?: string;
  authConfig?: Record<string, string>;
  forwardUserToken?: boolean;
  /** The optimistic lock: the number of the current version, sent back as expectedVersion. */
  version: number;
  versionId?: string;
  /** The environments the server has a binding for ("all" is the binding that serves every environment). */
  environments?: string[];
  toolCount?: number;
  archivedAt?: string;
  lastSyncedAt?: string;
  createdAt?: string;
  updatedAt?: string;
}

/**
 * Where a server is reached in an environment: the address, the health and the credential are the binding's. The
 * credential value is never returned: `hasCredential` says one is stored at `secretRef`.
 */
export interface ApiMcpBinding {
  id: string;
  serverId: string;
  /** dev, stg, prod, or "all" for the default binding of the server. */
  environment: string;
  url: string;
  secretRef?: string;
  hasCredential?: boolean;
  status?: string;
  healthPercentage?: number;
  /** The lock of the binding: the number of its current version. */
  version: number;
  versionId?: string;
}

/** The first binding of a new server. */
export interface ApiMcpBindingSpec {
  environment: string;
  url: string;
}

/** The binding the page shows and edits when a server has several: the default one if there is one, otherwise the first. */
export function primaryBinding(bindings: readonly ApiMcpBinding[]): ApiMcpBinding | undefined {
  return bindings.find((binding) => binding.environment === 'all') ?? bindings[0];
}

/**
 * The credential of each binding as a fleet secret: its id is the binding id (secret://mcp-bindings/{bindingId}), so
 * the page reads one secret per binding. A binding without a reference of that kind is left out.
 */
export function bindingSecrets(bindings: readonly ApiMcpBinding[]): { id: string; label: string }[] {
  return bindings.flatMap((binding) =>
    binding.secretRef === SECRET_REF_PREFIX + binding.id
      ? [{ id: binding.id, label: binding.environment === 'all' ? 'Binding: all environments' : `Binding: ${binding.environment}` }]
      : [],
  );
}

const SECRET_REF_PREFIX = 'secret://mcp-bindings/';

/** The environment a sync or a health check names for a binding: the default binding is reached through the default environment. */
export const environmentOf = (binding?: Pick<ApiMcpBinding, 'environment'>) =>
  !binding || binding.environment === 'all' ? '' : binding.environment;

export interface ApiMcpTool {
  id: string;
  serverId: string;
  name: string;
  title?: string;
  description?: string;
  inputSchema?: Struct;
  outputSchema?: Struct;
  annotations?: Struct;
  needsApproval?: boolean;
  needsAuth?: boolean;
  version: number;
  /** The id of the current version of the tool: what an agent pins. */
  versionId?: string;
}

/** One test call of a tool. UNKNOWN means the outcome is not known: the tool may have run. */
export interface ApiMcpToolCall {
  id: string;
  toolId: string;
  status: string;
  approved?: boolean;
  arguments?: Struct;
  result?: Struct;
  error?: string;
  createdAt?: string;
  finishedAt?: string;
}

/** The `spec` of CreateMcpServer and UpdateMcpServer: no address and no credential. */
export interface ApiMcpServerSpec {
  name: string;
  title: string;
  description: string;
  transport: string;
  authType: string;
  authConfig: Record<string, string>;
  forwardUserToken: boolean;
}

export type McpTransport = 'streamable_http' | 'sse';
export type McpAuthType = 'none' | 'api_key' | 'basic_auth';

const transportOf = (value?: string): McpTransport => (value === 'streamable_http' ? 'streamable_http' : 'sse');
const authTypeOf = (value?: string): McpAuthType => (value === 'api_key' || value === 'basic_auth' ? value : 'none');

/** What the create and edit forms hold. */
export interface McpServerFormData {
  name: string;
  title?: string;
  description?: string;
  url: string;
  transport_type: string;
  auth_type: string;
  api_key?: string;
  header_name?: string;
  username?: string;
  password?: string;
  forward_user_token?: boolean;
  /** The environment of the first binding of a new server (dev, stg, prod or all); the edit form has none. */
  environment_name?: string;
}

/** What the form saves as the `spec` of CreateMcpServer and UpdateMcpServer: the contract, without address or credential. */
export function toServerSpec(data: McpServerFormData): ApiMcpServerSpec {
  const authType = authTypeOf(data.auth_type);
  const authConfig: Record<string, string> = {};
  if (authType === 'api_key' && data.header_name?.trim()) authConfig.header = data.header_name.trim();
  if (authType === 'basic_auth' && data.username?.trim()) authConfig.username = data.username.trim();
  return {
    name: data.name,
    title: data.title ?? '',
    description: data.description ?? '',
    transport: transportOf(data.transport_type),
    authType,
    authConfig,
    forwardUserToken: data.forward_user_token ?? false,
  };
}

/** The address of the form as the first binding of a new server, in the environment the form names (the default binding, "all", without one). */
export function toBindingSpec(data: Pick<McpServerFormData, 'url' | 'environment_name'>): ApiMcpBindingSpec {
  return { environment: data.environment_name || 'all', url: data.url };
}

/**
 * The credential the form holds for the binding: the api key, or the password of basic authentication. It goes to the
 * credential intake, never into the spec. Undefined means none was typed: an update then keeps the stored one.
 */
export function toBindingCredential(data: McpServerFormData): string | undefined {
  const authType = authTypeOf(data.auth_type);
  const value = authType === 'api_key' ? data.api_key : authType === 'basic_auth' ? data.password : undefined;
  return value && value.trim() !== '' ? value : undefined;
}

export type McpServerStatus = 'unknown' | 'healthy' | 'degraded' | 'unhealthy';
const statusOf = (value?: string): McpServerStatus =>
  value === 'healthy' || value === 'degraded' || value === 'unhealthy' ? value : 'unknown';

export interface McpServerDetail {
  id: string;
  name: string;
  title: string;
  description: string;
  url: string;
  transport_type: McpTransport;
  auth_type: McpAuthType;
  header_name: string;
  username: string;
  has_secret: boolean;
  forward_user_token: boolean;
  status: McpServerStatus;
  /** The version of the server: what a save names as the one it was built on. */
  version: number;
  archived: boolean;
  /** The environment of the binding whose address, credential and health these are ("all", dev, stg or prod). */
  binding_environment: string;
}

/** The detail of a server, with the address, the credential state and the health of its binding. */
export function toServerDetail(server: ApiMcpServer, binding?: ApiMcpBinding): McpServerDetail {
  return {
    id: server.id,
    name: server.name,
    title: server.title ?? '',
    description: server.description ?? '',
    url: binding?.url ?? '',
    transport_type: transportOf(server.transport),
    auth_type: authTypeOf(server.authType),
    header_name: server.authConfig?.header ?? '',
    username: server.authConfig?.username ?? '',
    has_secret: binding?.hasCredential ?? false,
    forward_user_token: server.forwardUserToken ?? false,
    status: statusOf(binding?.status),
    version: server.version,
    archived: Boolean(server.archivedAt),
    binding_environment: binding?.environment ?? 'all',
  };
}

export interface McpServerRow {
  id: string;
  name: string;
  title: string;
  url: string;
  transport: McpTransport;
  authType: McpAuthType;
  status: McpServerStatus;
  healthPercentage: number | null;
  toolCount: number;
  archived: boolean;
  lastSyncedAt: string | null;
  /** The version of the server the row was read at: archive, reconnect and delete name it. */
  version: number;
  /** The environment a sync or a health check names for the row's binding ("" is the default one). */
  environment: string;
}

/** A row of the list. The address and the health are the binding's; without one the row shows no address and an unknown health. */
export function toServerRow(server: ApiMcpServer, binding?: ApiMcpBinding): McpServerRow {
  return {
    id: server.id,
    name: server.name,
    title: server.title ?? '',
    url: binding?.url ?? '',
    transport: transportOf(server.transport),
    authType: authTypeOf(server.authType),
    status: statusOf(binding?.status),
    healthPercentage: binding?.healthPercentage ?? null,
    toolCount: server.toolCount ?? 0,
    archived: Boolean(server.archivedAt),
    lastSyncedAt: server.lastSyncedAt || null,
    version: server.version,
    environment: environmentOf(binding),
  };
}

export interface Selection<T> {
  rows: T[];
  count: number;
  pageCount: number;
  page: number;
  pageSize: number;
}

function paginate<T>(items: T[], page = 1, pageSize = 10): Selection<T> {
  const size = Math.max(pageSize, 1);
  const pageCount = Math.max(Math.ceil(items.length / size), 1);
  const current = Math.min(Math.max(Number.isFinite(page) ? page : 1, 1), pageCount);
  return { rows: items.slice((current - 1) * size, current * size), count: items.length, pageCount, page: current, pageSize: size };
}

const matches = (query: string | undefined, ...fields: (string | undefined)[]) => {
  const needle = (query ?? '').trim().toLowerCase();
  return needle === '' || fields.some((field) => (field ?? '').toLowerCase().includes(needle));
};

/** Whether the list the filter asks for contains archived servers, which the API leaves out unless asked. */
export const serverListNeedsArchived = (status?: string) => status === 'disconnected';

/** Whether the filter narrows the servers by the health of their bindings, which the list then has to read first. */
export const serverListNeedsHealth = (status?: string) =>
  status === 'healthy' || status === 'degraded' || status === 'unhealthy' || status === 'unknown';

/**
 * The servers tab. "Connected" is every active server (the default), "Disconnected" the archived ones, and a
 * health status narrows the active ones. A status it does not know filters nothing. The address and the health
 * are the primary binding's: `bindings` holds them by server id; a server without an entry shows none.
 */
export function selectServers(
  servers: ApiMcpServer[],
  params: { query?: string; status?: string; page?: number; pageSize?: number },
  bindings: ReadonlyMap<string, ApiMcpBinding> = new Map(),
): Selection<McpServerRow> {
  const rows = servers
    .map((server) => toServerRow(server, bindings.get(server.id)))
    .filter((row) => (params.status === 'disconnected' ? row.archived : !row.archived))
    .filter((row) => (serverListNeedsHealth(params.status) ? row.status === params.status : true))
    .filter((row) => matches(params.query, row.name, row.title, row.url))
    .sort((a, b) => a.name.localeCompare(b.name));
  return paginate(rows, params.page, params.pageSize);
}

export interface McpToolRow {
  id: string;
  name: string;
  title: string;
  description: string;
  needsApproval: boolean;
  serverId: string;
  serverName: string;
  version: number;
}

export function toToolRow(tool: ApiMcpTool, servers: ApiMcpServer[]): McpToolRow {
  const server = servers.find((candidate) => candidate.id === tool.serverId);
  return {
    id: tool.id,
    name: tool.name,
    title: tool.title ?? '',
    description: tool.description ?? '',
    needsApproval: tool.needsApproval ?? true,
    serverId: tool.serverId,
    serverName: server?.name ?? '',
    version: tool.version,
  };
}

export function selectTools(
  tools: ApiMcpTool[],
  servers: ApiMcpServer[],
  params: { query?: string; serverId?: string; page?: number; pageSize?: number },
): Selection<McpToolRow> {
  const rows = tools
    .filter((tool) => !params.serverId || tool.serverId === params.serverId)
    .map((tool) => toToolRow(tool, servers))
    .filter((row) => matches(params.query, row.name, row.title, row.description));
  return paginate(rows, params.page, params.pageSize);
}

export interface McpToolDetail {
  id: string;
  server_id: string;
  name: string;
  title: string | null;
  description: string | null;
  input_schema: Struct | null;
  output_schema: Struct | null;
  needs_approval: boolean;
}

export function toToolDetail(tool: ApiMcpTool): McpToolDetail {
  return {
    id: tool.id,
    server_id: tool.serverId,
    name: tool.name,
    title: tool.title || null,
    description: tool.description || null,
    input_schema: tool.inputSchema ?? null,
    output_schema: tool.outputSchema ?? null,
    // The platform decides: a tool needs approval unless it reports readOnlyHint.
    needs_approval: tool.needsApproval ?? true,
  };
}

export interface McpToolOption {
  id: string;
  name: string;
  title: string | null;
  description: string | null;
  serverId: string;
  serverName: string;
  archived: boolean;
}

/**
 * The tools a skill may be given: those of the servers that are not archived. A tool the skill already allows
 * stays in the list although its server was archived since, so that saving the skill does not drop it silently.
 */
export function toToolOptions(servers: ApiMcpServer[], tools: ApiMcpTool[], alreadyAllowed: readonly string[] = []): McpToolOption[] {
  const options: McpToolOption[] = [];
  for (const tool of tools) {
    const server = servers.find((candidate) => candidate.id === tool.serverId);
    if (!server) continue;
    const archived = Boolean(server.archivedAt);
    if (archived && !alreadyAllowed.includes(tool.id)) continue;
    options.push({
      id: tool.id,
      name: tool.name,
      title: tool.title || null,
      description: tool.description || null,
      serverId: server.id,
      serverName: server.title || server.name,
      archived,
    });
  }
  return options;
}

export type McpCallOutcome = { kind: 'succeeded' | 'failed' | 'unknown'; result: unknown; error: string };

/**
 * What a test call came to. UNKNOWN (a timeout or a lost answer) means the tool may have run, so it is neither a
 * success nor a failure; a status this page does not know, and one that is still PENDING, are shown the same way.
 */
export function toCallOutcome(attempt: ApiMcpToolCall): McpCallOutcome {
  const error = attempt.error ?? '';
  if (attempt.status === 'SUCCEEDED') return { kind: 'succeeded', result: attempt.result ?? null, error };
  if (attempt.status === 'FAILED') return { kind: 'failed', result: null, error };
  return { kind: 'unknown', result: attempt.result ?? null, error };
}

export interface McpRefusal {
  code: string;
  message: string;
  fields?: Record<string, string>;
}

/**
 * A failed call the user can act on. The gateway renders FAILED_PRECONDITION and INVALID_ARGUMENT both as 400,
 * so the gRPC code of the body tells them apart; the precondition itself is told by the sentence the Go side
 * writes (it carries no ErrorInfo reason yet). A fault (500, 502 or anything unknown) is `null` and is rethrown.
 */
export function classifyRefusal(error: {
  status: number;
  grpcCode?: number;
  message: string;
  details: readonly Record<string, unknown>[];
}): McpRefusal | null {
  const { status, grpcCode, message } = error;
  switch (status) {
    case 400: {
      if (grpcCode === 9) return { code: preconditionCode(message), message };
      return { code: 'mcp_invalid', message, fields: fieldsFromDetails(error.details) };
    }
    case 403:
      return { code: 'forbidden', message: 'Your role may not manage MCP servers.' };
    case 404:
      return { code: 'not_found', message: 'The MCP server or tool no longer exists.' };
    case 409:
      return { code: 'name_taken', message, fields: { name: message } };
    case 503:
      return { code: 'unreachable', message };
    case 504:
      return { code: 'timeout', message };
    default:
      return null;
  }
}

function preconditionCode(message: string): string {
  const text = message.toLowerCase();
  if (text.includes('archive the server instead') || text.includes('is in use')) return 'in_use';
  if (text.includes('archived')) return 'archived';
  if (text.includes('explicit confirmation')) return 'approval_required';
  if (text.includes('not allowed')) return 'blocked_address';
  return 'server_refused';
}
