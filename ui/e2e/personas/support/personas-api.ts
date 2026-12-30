// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type APIRequestContext, expect } from "@playwright/test";

export interface ApiPersona {
  id: string;
  name: string;
  description?: string;
  scope?: string;
  language?: string;
  tone?: string;
  knowledgeLevel?: string;
  emotionalState?: string;
  behaviorModifiers?: string[];
  ttsVoice?: string;
  spokenLanguage?: string;
  traits?: string[];
  speech?: { style?: string; fillers?: string[]; selfCorrections?: string[]; pauseMs?: number; rate?: number } | null;
  version: number;
  updatedAt?: string;
}

/** A spec with every field set. */
export const fullSpec = (name: string) => ({
  name,
  description: "Seeded with every field",
  scope: "team",
  language: "English",
  tone: "Direct",
  knowledgeLevel: "Expert",
  emotionalState: "Confused",
  behaviorModifiers: ["typos", "talks in circles"],
  ttsVoice: "voice-a",
  spokenLanguage: "en-GB",
  traits: ["curious", "terse"],
  speech: { style: "rambling", fillers: ["um", "you know"], selfCorrections: ["I mean"], pauseMs: 250, rate: 0.5 },
});

/** The personas of an account, read and written through the Control API as the pages do. */
export function personasApi(request: APIRequestContext, baseURL: string) {
  // The Next.js proxy refuses a write whose Origin is not the web origin, as the browser would send it.
  const write = { headers: { origin: baseURL, "content-type": "application/json" } };
  const ok = async (response: Awaited<ReturnType<APIRequestContext["get"]>>) => {
    expect(response.ok(), `${response.url()} -> ${response.status()} ${await response.text()}`).toBe(true);
    return response;
  };
  const get = async (accountId: string, id: string) =>
    (await (await ok(await request.get(`/api/v1/accounts/${accountId}/personas/${id}`))).json()) as ApiPersona;
  return {
    get,
    async create(accountId: string, spec: Record<string, unknown>): Promise<ApiPersona> {
      return (await (await ok(await request.post(`/api/v1/accounts/${accountId}/personas`, { ...write, data: { spec } }))).json()) as ApiPersona;
    },
    /** A change by somebody else. */
    async update(accountId: string, id: string, spec: Record<string, unknown>, expectedVersion: number) {
      await ok(await request.put(`/api/v1/accounts/${accountId}/personas/${id}`, { ...write, data: { spec, expectedVersion } }));
    },
    async status(accountId: string, id: string) {
      return (await request.get(`/api/v1/accounts/${accountId}/personas/${id}`)).status();
    },
    /** How many personas of the account have exactly this name. */
    async countNamed(accountId: string, name: string): Promise<number> {
      const response = await ok(await request.get(`/api/v1/accounts/${accountId}/personas?pageSize=100&query=${encodeURIComponent(name)}`));
      return (((await response.json()) as { personas?: ApiPersona[] }).personas ?? []).filter((persona) => persona.name === name).length;
    },
    async byName(accountId: string, name: string): Promise<ApiPersona> {
      const response = await ok(await request.get(`/api/v1/accounts/${accountId}/personas?pageSize=100&query=${encodeURIComponent(name)}`));
      const found = ((await response.json()) as { personas?: ApiPersona[] }).personas?.find((persona) => persona.name === name);
      expect(found, `persona ${name}`).toBeTruthy();
      return get(accountId, found!.id);
    },
  };
}
