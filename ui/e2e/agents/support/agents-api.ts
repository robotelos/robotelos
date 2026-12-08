// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type APIRequestContext, expect } from "@playwright/test";

import { mcpApi } from "../../mcp/support/mcp-api";
import { promptsApi } from "../../prompts/support/prompts-api";
import { skillsApi } from "../../skills/support/skills-api";
import { controlApi } from "../../support/stack";

// The agents of an account as the tests look at them, read and written through the Platform API (the Agents service of
// api/proto/robotelos/controlplane/v1/platform.proto), as the pages do. That API holds an agent as three things: its record
// (GET agents/{id}), its working draft (agents/{id}/draft) and its releases (agents/{id}/releases,
// .../releases/{n}). The tests were written against one object per agent (`releaseNumber`, `releaseCount`,
// `hasUnreleasedChanges` and the version `shown`); this helper puts that object together from the three, so what the
// tests assert stays as it was written.

export interface ApiAgentPin {
  versionId: string;
  name: string;
  version: number;
  group?: string;
}

export interface ApiAgentRelease {
  id: string;
  releaseNumber: number;
  isDraft?: boolean;
  model?: ApiAgentPin;
  prompt?: ApiAgentPin;
  personality?: ApiAgentPin;
  skills?: ApiAgentPin[];
  tools?: ApiAgentPin[];
  temperature?: number;
  maxSteps?: number;
  runtimeBehavior?: unknown;
  interruptOn?: unknown;
}

export interface ApiAgent {
  id: string;
  name: string;
  description?: string;
  category?: string;
  scope?: string;
  /** `internal` or `public` (Agent.visibility). */
  visibility?: string;
  /** The lock of the record (Agent.version). */
  version: number;
  /** The number of the latest version, 0 while there is none. */
  releaseNumber?: number;
  /** How many versions the agent has. */
  releaseCount?: number;
  /** An agent always has a working draft. */
  hasDraft?: boolean;
  /** The draft holds something no version has taken (AgentDraft.changedSinceVersion). */
  hasUnreleasedChanges?: boolean;
  /** The working draft, or the version asked for. */
  shown: ApiAgentRelease;
}

/** What an agent pins: the ids of the CURRENT versions of a model, a prompt and the rest. */
export interface Pins {
  modelVersionId: string;
  promptVersionId: string;
  personalityPromptVersionId?: string;
  skillVersionIds?: string[];
  /**
   * The current versions of the tools to pin. The API pins a version of the MCP server and names the tools used from
   * its catalog; the helper finds the server of each tool and pins the tool by its name.
   */
  toolVersionIds?: string[];
}

interface WireServerPin {
  serverId: string;
  serverVersionId?: string;
  tools?: string[];
  serverName?: string;
  serverVersion?: number;
}

interface WireSpec {
  modelVersionId?: string;
  promptVersionId?: string;
  personalityVersionId?: string;
  temperature?: number;
  maxSteps?: number;
  interruptOn?: unknown;
  runtimeBehavior?: unknown;
  skillVersionIds?: string[];
  mcpServers?: WireServerPin[];
}

interface WireAgent {
  id: string;
  name: string;
  description?: string;
  category?: string;
  scope?: string;
  visibility?: string;
  version: number;
  currentReleaseId?: string;
}

interface WireDraft {
  revision?: string | number;
  changedSinceVersion?: boolean;
  spec?: WireSpec;
}

interface WireRelease {
  id: string;
  number: number;
  status?: string;
}

/** The fields of the record of an agent; everything else a test overrides is content of the draft. */
const RECORD_FIELDS = ["description", "category", "scope"] as const;

const pin = (versionId?: string): ApiAgentPin | undefined => (versionId ? { versionId, name: "", version: 0 } : undefined);

/** The agents of an account, read and written through the Control API as the pages do. */
export function agentsApi(request: APIRequestContext, baseURL: string) {
  // The Next.js proxy refuses a write whose Origin is not the web origin, as the browser would send it.
  const write = { headers: { origin: baseURL, "content-type": "application/json" } };
  const mcp = mcpApi(request, baseURL);
  const ok = async (response: Awaited<ReturnType<APIRequestContext["get"]>>) => {
    expect(response.ok(), `${response.url()} -> ${response.status()} ${await response.text()}`).toBe(true);
    return response;
  };
  const base = (accountId: string) => `/api/v1/accounts/${accountId}/agents`;
  const json = async <T>(path: string): Promise<T> => (await (await ok(await request.get(path))).json()) as T;

  /** The server pins of tools given by their current version ids. */
  const serverPins = async (accountId: string, toolVersionIds: readonly string[]): Promise<WireServerPin[]> => {
    if (toolVersionIds.length === 0) return [];
    const pins = new Map<string, string[]>();
    for (const server of await mcp.list(accountId)) {
      for (const tool of (await mcp.tools(accountId, server.id)) as Array<{ name: string; versionId?: string }>) {
        if (tool.versionId && toolVersionIds.includes(tool.versionId)) pins.set(server.id, [...(pins.get(server.id) ?? []), tool.name]);
      }
    }
    expect([...pins.values()].flat(), "every tool to pin is a tool of a server of the account").toHaveLength(toolVersionIds.length);
    return [...pins].map(([serverId, tools]) => ({ serverId, tools }));
  };

  /** What a test states about an agent, as the record and the spec of the API. */
  const bodies = async (accountId: string, name: string, pins: Pins, overrides: Record<string, unknown>) => {
    const record: Record<string, unknown> = { name, description: `Description of ${name}`, category: "testing", scope: "team" };
    const spec: Record<string, unknown> = {
      modelVersionId: pins.modelVersionId,
      promptVersionId: pins.promptVersionId,
      personalityVersionId: pins.personalityPromptVersionId ?? "",
      skillVersionIds: pins.skillVersionIds ?? [],
      mcpServers: await serverPins(accountId, pins.toolVersionIds ?? []),
    };
    for (const [key, value] of Object.entries(overrides)) {
      if ((RECORD_FIELDS as readonly string[]).includes(key)) record[key] = value;
      else spec[key] = value;
    }
    return { record, spec };
  };

  /**
   * The pinned tools, one entry per tool. A tool is pinned by a version of its server: when that is the current version
   * of the server, the tool is the current version of the tool, and that id is what the entry names.
   */
  const toolPins = async (accountId: string, servers: readonly WireServerPin[]): Promise<ApiAgentPin[]> => {
    const pins: ApiAgentPin[] = [];
    for (const server of servers) {
      if (!server.tools?.length) continue;
      const current = (await mcp.get(accountId, server.serverId)) as { versionId?: string };
      const catalog = (await mcp.tools(accountId, server.serverId)) as Array<{ name: string; versionId?: string }>;
      for (const name of server.tools) {
        const tool = catalog.find((candidate) => candidate.name === name);
        const versionId = current.versionId === server.serverVersionId && tool?.versionId ? tool.versionId : `${server.serverVersionId}:${name}`;
        pins.push({ versionId, name, version: server.serverVersion ?? 0, group: server.serverName });
      }
    }
    return pins;
  };

  const draftOf = (accountId: string, id: string) => json<WireDraft>(`${base(accountId)}/${id}/draft`);
  const releasesOf = async (accountId: string, id: string) =>
    json<{ releases?: WireRelease[]; totalSize?: number }>(`${base(accountId)}/${id}/releases?pageSize=100&orderBy=${encodeURIComponent("number desc")}`);

  /** A version as its release froze it: the artifact is the canonical JSON of the release. */
  const released = async (accountId: string, id: string, number: number): Promise<ApiAgentRelease> => {
    const release = await json<WireRelease & { artifact: string }>(`${base(accountId)}/${id}/releases/${number}`);
    const artifact = JSON.parse(release.artifact) as {
      model?: { versionId?: string };
      instructions?: { prompt?: { versionId?: string } | null; personality?: { versionId?: string } | null };
      skills?: Array<{ versionId?: string }>;
      settings?: { temperature?: number; maxSteps?: number; runtimeBehavior?: unknown; interruptOn?: unknown };
    };
    return {
      id: release.id,
      releaseNumber: release.number,
      isDraft: false,
      model: pin(artifact.model?.versionId),
      prompt: pin(artifact.instructions?.prompt?.versionId),
      personality: pin(artifact.instructions?.personality?.versionId),
      skills: (artifact.skills ?? []).map((skill) => pin(skill.versionId)!).filter(Boolean),
      // Unset is 0.7 and 20 (AgentSpec).
      temperature: artifact.settings?.temperature ?? 0.7,
      maxSteps: artifact.settings?.maxSteps ?? 20,
      runtimeBehavior: artifact.settings?.runtimeBehavior,
      interruptOn: artifact.settings?.interruptOn,
    };
  };

  const assemble = async (accountId: string, agent: WireAgent, release?: number): Promise<ApiAgent> => {
    const [draft, releases] = await Promise.all([draftOf(accountId, agent.id), releasesOf(accountId, agent.id)]);
    const spec = draft.spec ?? {};
    const shown: ApiAgentRelease =
      release === undefined
        ? {
            id: `${agent.id}:draft`,
            releaseNumber: 0,
            isDraft: true,
            model: pin(spec.modelVersionId),
            prompt: pin(spec.promptVersionId),
            personality: pin(spec.personalityVersionId),
            skills: (spec.skillVersionIds ?? []).map((id) => pin(id)!),
            tools: await toolPins(accountId, spec.mcpServers ?? []),
            // Unset is 0.7 and 20 (AgentSpec).
            temperature: spec.temperature ?? 0.7,
            maxSteps: spec.maxSteps ?? 20,
            runtimeBehavior: spec.runtimeBehavior,
            interruptOn: spec.interruptOn,
          }
        : await released(accountId, agent.id, release);
    return {
      id: agent.id,
      name: agent.name,
      description: agent.description,
      category: agent.category,
      scope: agent.scope,
      visibility: agent.visibility,
      version: agent.version,
      releaseNumber: releases.releases?.[0]?.number ?? 0,
      releaseCount: releases.totalSize ?? 0,
      hasDraft: true,
      hasUnreleasedChanges: draft.changedSinceVersion ?? false,
      shown,
    };
  };

  const api = {
    async list(accountId: string, query = ""): Promise<ApiAgent[]> {
      const page = await json<{ agents?: WireAgent[] }>(`${base(accountId)}?pageSize=100${query}`);
      return Promise.all((page.agents ?? []).map((agent) => assemble(accountId, agent)));
    },
    /** The agent with its working draft, or with the version of the number `release`. */
    async get(accountId: string, id: string, release?: number): Promise<ApiAgent> {
      return assemble(accountId, await json<WireAgent>(`${base(accountId)}/${id}`), release);
    },
    /** The versions, newest first. */
    async releases(accountId: string, id: string): Promise<ApiAgentRelease[]> {
      return ((await releasesOf(accountId, id)).releases ?? []).map((release) => ({ id: release.id, releaseNumber: release.number }));
    },
    /**
     * An agent with its first version, which is what the tests start from: CreateAgent makes the agent with its draft,
     * CreateAgentRelease release 1 from it.
     */
    async create(accountId: string, name: string, pins: Pins, overrides: Record<string, unknown> = {}): Promise<ApiAgent> {
      const { record, spec } = await bodies(accountId, name, pins, overrides);
      const created = (await (await ok(await request.post(base(accountId), { ...write, data: { ...record, spec } }))).json()) as { agent: WireAgent; draft: WireDraft };
      await ok(await request.post(`${base(accountId)}/${created.agent.id}/releases`, { ...write, data: { expectedRevision: Number(created.draft.revision ?? 0) } }));
      return api.get(accountId, created.agent.id);
    },
    /**
     * Saves the record and the whole spec, as another member's save would: the record (name, description, category) on
     * the version of the agent the caller names, the draft on the revision it is at.
     */
    async update(accountId: string, id: string, expectedVersion: number, name: string, pins: Pins, overrides: Record<string, unknown> = {}): Promise<ApiAgent> {
      const { record, spec } = await bodies(accountId, name, pins, overrides);
      const { scope: _scope, ...changeable } = record; // the scope of an agent never changes
      await ok(await request.put(`${base(accountId)}/${id}`, { ...write, data: { ...changeable, expectedVersion } }));
      const draft = await draftOf(accountId, id);
      await ok(await request.put(`${base(accountId)}/${id}/draft`, { ...write, data: { spec, expectedRevision: Number(draft.revision ?? 0) } }));
      return api.get(accountId, id);
    },
    async createRelease(accountId: string, id: string): Promise<ApiAgent> {
      const draft = await draftOf(accountId, id);
      await ok(await request.post(`${base(accountId)}/${id}/releases`, { ...write, data: { expectedRevision: Number(draft.revision ?? 0) } }));
      return api.get(accountId, id);
    },
    /** The raw answer, to look at a refusal. The delete is forced: it names no version of the agent. */
    async tryDelete(accountId: string, id: string) {
      const response = await request.delete(`${base(accountId)}/${id}?force=true`, write);
      return { status: response.status(), body: (await response.text()) };
    },
  };
  return api;
}

/** A model, a prompt, a personality, a skill and a tool in the account, and the version ids an agent pins. */
export async function seedPins(request: APIRequestContext, baseURL: string, accountId: string, tag: string) {
  const models = controlApi(request, baseURL);
  const prompts = promptsApi(request, baseURL);
  const skills = skillsApi(request, baseURL);
  const mcp = mcpApi(request, baseURL);
  const model = await models.seedModel(accountId, `model-${tag}`);
  expect(model.versionId, "the model has a current version").toBeTruthy();
  const prompt = await prompts.create(accountId, `prompt-${tag}`, { promptType: "completion", content: "You are a helpful assistant." });
  const personality = await prompts.create(accountId, `personality-${tag}`, { promptType: "personality", content: "Be brief." });
  const skill = await skills.create(accountId, `skill-${tag}`);
  const { server, tool } = await mcp.seedServer(accountId, `server-${tag}`);
  const toolVersionId = (await mcp.tools(accountId, server.id)).find((candidate) => candidate.id === tool.id) as { versionId?: string } | undefined;
  return {
    model, prompt, personality, skill, server, tool,
    toolVersionId: toolVersionId?.versionId ?? "",
    pins: { modelVersionId: model.versionId!, promptVersionId: prompt.versionId } satisfies Pins,
  };
}

/**
 * A team agent with one version in the account the tests work in (the personal account of the signed-in
 * user). Each test creates its own agent here. It pins the model and the prompt that support/global-setup.ts seeds into that account, and nothing else.
 */
export async function createWorkspaceAgent(request: APIRequestContext, baseURL: string, accountId: string, prefix: string): Promise<ApiAgent> {
  const model = (await controlApi(request, baseURL).models(accountId)).find((candidate) => candidate.isActive && candidate.versionId);
  expect(model, "the account has an active model (support/global-setup.ts seeds one)").toBeTruthy();
  const prompts = (await promptsApi(request, baseURL).list(accountId, "&promptType=completion")) as Array<{ versionId: string; scope?: string }>;
  const prompt = prompts.find((candidate) => candidate.scope !== "personal"); // a team agent pins a team prompt
  expect(prompt, "the account has a prompt (support/global-setup.ts seeds one)").toBeTruthy();
  const name = `${prefix}-${Date.now().toString(36)}${Math.floor(Math.random() * 1000)}`;
  return agentsApi(request, baseURL).create(accountId, name, { modelVersionId: model!.versionId!, promptVersionId: prompt!.versionId });
}
