// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type APIRequestContext, expect } from "@playwright/test";

export interface ApiPrompt {
  id: string;
  name: string;
  scope?: string;
  version: number;
  versionId: string;
  versionCount?: number;
  content: string;
  outputMode?: string;
  outputSchema?: Record<string, unknown>;
  updatedAt?: string;
}

/** The prompts of an account, read and written through the Control API as the pages do. */
export function promptsApi(request: APIRequestContext, baseURL: string) {
  // The Next.js proxy refuses a write whose Origin is not the web origin, as the browser would send it.
  const write = { headers: { origin: baseURL, "content-type": "application/json" } };
  const ok = async (response: Awaited<ReturnType<APIRequestContext["get"]>>) => {
    expect(response.ok(), `${response.url()} -> ${response.status()} ${await response.text()}`).toBe(true);
    return response;
  };
  const spec = (name: string, overrides: Record<string, unknown> = {}) => ({
    name, description: "", promptType: "chat", scope: "team", content: `Hello from ${name}`, args: [], features: {}, ...overrides,
  });
  return {
    async list(accountId: string, query = ""): Promise<ApiPrompt[]> {
      const response = await ok(await request.get(`/api/v1/accounts/${accountId}/prompts?pageSize=100${query}`));
      return ((await response.json()) as { prompts?: ApiPrompt[] }).prompts ?? [];
    },
    async get(accountId: string, id: string): Promise<ApiPrompt> {
      return (await (await ok(await request.get(`/api/v1/accounts/${accountId}/prompts/${id}`))).json()) as ApiPrompt;
    },
    async versions(accountId: string, id: string): Promise<{ id: string; version: number }[]> {
      const response = await ok(await request.get(`/api/v1/accounts/${accountId}/prompts/${id}/versions`));
      return ((await response.json()) as { versions?: { id: string; version: number }[] }).versions ?? [];
    },
    async create(accountId: string, name: string, overrides: Record<string, unknown> = {}): Promise<ApiPrompt> {
      const response = await ok(await request.post(`/api/v1/accounts/${accountId}/prompts`, { ...write, data: { spec: spec(name, overrides) } }));
      return ((await response.json()) as { prompt: ApiPrompt }).prompt;
    },
    async update(accountId: string, id: string, expectedVersion: number, name: string, overrides: Record<string, unknown> = {}): Promise<ApiPrompt> {
      const response = await ok(
        await request.put(`/api/v1/accounts/${accountId}/prompts/${id}`, { ...write, data: { spec: spec(name, overrides), expectedVersion } }),
      );
      return ((await response.json()) as { prompt: ApiPrompt }).prompt;
    },
  };
}
