// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type APIRequestContext, expect } from "@playwright/test";

export interface ApiMcpServer {
  id: string;
  name: string;
  title?: string;
  transport?: string;
  authType?: string;
  version: number;
  toolCount?: number;
  archivedAt?: string;
  /** The environments the server has a binding in (`all` for one binding that serves every environment). */
  environments?: string[];
}

/** Where a server is reached in an environment. The address, the credential and the health belong to it, not to the server. */
export interface ApiMcpBinding {
  id: string;
  serverId: string;
  environment: string;
  url: string;
  secretRef?: string;
  hasCredential?: boolean;
  status?: string;
  version: number;
}

export interface ApiMcpTool {
  id: string;
  serverId: string;
  name: string;
  needsApproval?: boolean;
}

/** The address of the mock MCP server that scripts/ui-e2e.ps1 starts (runtime/cmd/mcpmock). */
export const MCP_MOCK_URL = `http://localhost:${process.env.E2E_MCP_SERVER_PORT ?? "3030"}/mcp`;

/** The MCP servers of an account, read and written through the Control API as the pages do. */
export function mcpApi(request: APIRequestContext, baseURL: string) {
  // The Next.js proxy refuses a write whose Origin is not the web origin, as the browser would send it.
  const write = { headers: { origin: baseURL, "content-type": "application/json" } };
  const ok = async (response: Awaited<ReturnType<APIRequestContext["get"]>>) => {
    expect(response.ok(), `${response.url()} -> ${response.status()} ${await response.text()}`).toBe(true);
    return response;
  };
  // A server has no address of its own: the address belongs to a binding per environment (or `all`). A `url` among the
  // overrides is the address of the first binding, not a field of the spec, and a `secret` is not part of either (setSecret).
  const spec = (name: string, overrides: Record<string, unknown> = {}) => {
    const { url: _url, secret: _secret, ...rest } = overrides;
    return { name, transport: "streamable_http", authType: "none", ...rest };
  };
  const binding = (overrides: Record<string, unknown> = {}) => ({ environment: "all", url: typeof overrides.url === "string" ? overrides.url : MCP_MOCK_URL });
  return {
    async list(accountId: string, includeArchived = false): Promise<ApiMcpServer[]> {
      const response = await ok(await request.get(`/api/v1/accounts/${accountId}/mcp-servers${includeArchived ? "?includeArchived=true" : ""}`));
      return ((await response.json()) as { servers?: ApiMcpServer[] }).servers ?? [];
    },
    async get(accountId: string, id: string): Promise<ApiMcpServer> {
      return (await (await ok(await request.get(`/api/v1/accounts/${accountId}/mcp-servers/${id}`))).json()) as ApiMcpServer;
    },
    async create(accountId: string, name: string, overrides: Record<string, unknown> = {}): Promise<ApiMcpServer> {
      return (await (await ok(await request.post(`/api/v1/accounts/${accountId}/mcp-servers`, { ...write, data: { spec: spec(name, overrides), initialBinding: binding(overrides) } }))).json()) as ApiMcpServer;
    },
    async update(accountId: string, id: string, expectedVersion: number, name: string, overrides: Record<string, unknown> = {}): Promise<ApiMcpServer> {
      const response = await ok(await request.put(`/api/v1/accounts/${accountId}/mcp-servers/${id}`, { ...write, data: { spec: spec(name, overrides), expectedVersion } }));
      return (await response.json()) as ApiMcpServer;
    },
    async archive(accountId: string, id: string) {
      await ok(await request.post(`/api/v1/accounts/${accountId}/mcp-servers/${id}:archive?force=true`, write));
    },
    /** The binding of the server in an environment; the helpers here create one binding, for `all`. */
    async binding(accountId: string, id: string, environment = "all"): Promise<ApiMcpBinding> {
      return (await (await ok(await request.get(`/api/v1/accounts/${accountId}/mcp-servers/${id}/bindings/${environment}`))).json()) as ApiMcpBinding;
    },
    /** Writes the credential of a binding through the credential intake, as a member would; the Control API never carries the value. */
    async setSecret(accountId: string, id: string, value: string, environment = "all"): Promise<ApiMcpBinding> {
      const reference = ((await this.binding(accountId, id, environment)).secretRef ?? "").replace(/^secret:\/\//, "");
      expect(reference, "the binding names its credential").not.toBe("");
      await ok(await request.put(`/api/v1/accounts/${accountId}/credentials/${reference}`, { headers: { origin: baseURL, "content-type": "text/plain" }, data: value }));
      return this.binding(accountId, id, environment);
    },
    async sync(accountId: string, id: string): Promise<ApiMcpTool[]> {
      const response = await ok(await request.post(`/api/v1/accounts/${accountId}/mcp-servers/${id}:syncTools`, write));
      return ((await response.json()) as { tools?: ApiMcpTool[] }).tools ?? [];
    },
    async tools(accountId: string, id: string): Promise<ApiMcpTool[]> {
      const response = await ok(await request.get(`/api/v1/accounts/${accountId}/mcp-servers/${id}/tools`));
      return ((await response.json()) as { tools?: ApiMcpTool[] }).tools ?? [];
    },
    /** A server with the tools of the mock server synced, and the tool called `toolName`. */
    async seedServer(accountId: string, name: string, toolName = "echo"): Promise<{ server: ApiMcpServer; tool: ApiMcpTool }> {
      const server = await this.create(accountId, name);
      const tools = await this.sync(accountId, server.id);
      const tool = tools.find((candidate) => candidate.name === toolName);
      expect(tool, `the mock server offers ${toolName}`).toBeTruthy();
      return { server: await this.get(accountId, server.id), tool: tool! };
    },
  };
}
