// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type APIRequestContext, expect } from "@playwright/test";

export interface ApiSkill {
  id: string;
  name: string;
  description?: string;
  scope?: string;
  version: number;
  versionId: string;
  versionCount?: number;
  instructions: string;
  modality?: string;
  channels?: string[];
  examples?: string[];
  toolIds?: string[];
}

/** The skills of an account, read and written through the Control API as the pages do. */
export function skillsApi(request: APIRequestContext, baseURL: string) {
  // The Next.js proxy refuses a write whose Origin is not the web origin, as the browser would send it.
  const write = { headers: { origin: baseURL, "content-type": "application/json" } };
  const ok = async (response: Awaited<ReturnType<APIRequestContext["get"]>>) => {
    expect(response.ok(), `${response.url()} -> ${response.status()} ${await response.text()}`).toBe(true);
    return response;
  };
  // The edit form needs a description and five examples.
  const spec = (name: string, overrides: Record<string, unknown> = {}) => ({
    name,
    description: `Description of the skill that is called ${name.length} characters long`,
    scope: "team",
    instructions: `Help with ${name}`,
    modality: "text",
    channels: ["web"],
    examples: ["one", "two", "three", "four", "five"],
    features: {},
    ...overrides,
  });
  return {
    async list(accountId: string, query = ""): Promise<ApiSkill[]> {
      const response = await ok(await request.get(`/api/v1/accounts/${accountId}/skills?pageSize=100${query}`));
      return ((await response.json()) as { skills?: ApiSkill[] }).skills ?? [];
    },
    async get(accountId: string, id: string): Promise<ApiSkill> {
      return (await (await ok(await request.get(`/api/v1/accounts/${accountId}/skills/${id}`))).json()) as ApiSkill;
    },
    async versions(accountId: string, id: string): Promise<{ id: string; version: number }[]> {
      const response = await ok(await request.get(`/api/v1/accounts/${accountId}/skills/${id}/versions`));
      return ((await response.json()) as { versions?: { id: string; version: number }[] }).versions ?? [];
    },
    async create(accountId: string, name: string, overrides: Record<string, unknown> = {}): Promise<ApiSkill> {
      return (await (await ok(await request.post(`/api/v1/accounts/${accountId}/skills`, { ...write, data: { spec: spec(name, overrides) } }))).json()) as ApiSkill;
    },
    async update(accountId: string, id: string, expectedVersion: number, name: string, overrides: Record<string, unknown> = {}): Promise<ApiSkill> {
      const response = await ok(await request.put(`/api/v1/accounts/${accountId}/skills/${id}`, { ...write, data: { spec: spec(name, overrides), expectedVersion } }));
      return (await response.json()) as ApiSkill;
    },
  };
}
