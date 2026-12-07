// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { ControlApiError, createClient, revokeAgentRollout } from "@robotelos/control-api";
import type { Action, Permissions } from "./actions";
import { buildBoard, type Board, type BoardInput } from "./board";
import type { ApiAgent, ApiDeployment, ApiEnvironment, ApiFleet, ApiFleetEvent, ApiPromotion, ApiRollout, ApiAgentRelease } from "./types";

// The Platform API through the Next.js proxy, which carries the session cookie. Reads are free; a write is one action of
// actions.ts, sent as that module built it.

export class ApiError extends Error {
  constructor(readonly status: number, message: string) {
    super(message);
  }
}

async function get<T>(path: string, signal?: AbortSignal): Promise<T> {
  const response = await fetch(path, { credentials: "same-origin", headers: { Accept: "application/json" }, signal });
  if (!response.ok) {
    let detail = "";
    try {
      detail = ((await response.json()) as { message?: string }).message ?? "";
    } catch {
      /* the body is not JSON: the status is the message */
    }
    throw new ApiError(response.status, detail || `The request failed (${response.status})`);
  }
  return (await response.json()) as T;
}

/** perform sends one action's request and returns the answer. A refusal is an ApiError with the server's own message. */
export async function perform(request: { method: string; path: string; body: unknown }): Promise<unknown> {
  const response = await fetch(request.path, {
    method: request.method, credentials: "same-origin",
    headers: { Accept: "application/json", "Content-Type": "application/json" }, body: JSON.stringify(request.body),
  });
  let payload: unknown = null;
  try {
    payload = await response.json();
  } catch {
    /* an empty or non-JSON body: the status says enough */
  }
  if (!response.ok) throw new ApiError(response.status, (payload as { message?: string } | null)?.message ?? "");
  return payload;
}

let sdk: ReturnType<typeof createClient> | undefined;

/** The Control API client of the browser: the same origin, so the Next.js proxy carries the session cookie. */
function client() {
  sdk ??= createClient({ baseUrl: window.location.origin, fetch: (request) => fetch(new Request(request, { credentials: "same-origin" })) });
  return sdk;
}

/**
 * act sends one action. Stopping goes through the SDK client, as no page builds its own request; the other actions are
 * still sent as actions.ts built them. A refusal is an ApiError either way.
 */
export async function act(action: Action): Promise<unknown> {
  if (action.id !== "stop") return perform(action.request);
  const m = /\/accounts\/([^/]+)\/agents\/([^/]+)\/environments\/([^/]+)\/rollout:revoke$/.exec(action.request.path);
  if (!m) throw new ApiError(0, "the stop request is malformed");
  const expectedGeneration = (action.request.body as { expectedGeneration?: string }).expectedGeneration;
  try {
    return await revokeAgentRollout(client(), {
      accountId: decodeURIComponent(m[1]), agentId: decodeURIComponent(m[2]), environment: decodeURIComponent(m[3]),
      ...(expectedGeneration ? { expectedGeneration } : {}),
    });
  } catch (e) {
    if (e instanceof ControlApiError) throw new ApiError(e.status, e.message);
    throw e;
  }
}

const base = (accountId: string) => `/api/v1/accounts/${encodeURIComponent(accountId)}`;
const key = (s: string) => encodeURIComponent(s);

export async function listEnvironments(accountId: string, signal?: AbortSignal): Promise<ApiEnvironment[]> {
  return (await get<{ environments?: ApiEnvironment[] }>(`${base(accountId)}/environments`, signal)).environments ?? [];
}

export async function listAgents(accountId: string, signal?: AbortSignal): Promise<ApiAgent[]> {
  const out: ApiAgent[] = [];
  let token = "";
  do {
    const query = new URLSearchParams({ pageSize: "100" });
    if (token) query.set("pageToken", token);
    const page = await get<{ agents?: ApiAgent[]; nextPageToken?: string }>(`${base(accountId)}/agents?${query}`, signal);
    out.push(...(page.agents ?? []));
    token = page.nextPageToken ?? "";
  } while (token);
  return out;
}

export async function getAgent(accountId: string, agentId: string, signal?: AbortSignal): Promise<ApiAgent> {
  return get<ApiAgent>(`${base(accountId)}/agents/${key(agentId)}`, signal);
}

export async function listReleases(accountId: string, agentId: string, signal?: AbortSignal): Promise<ApiAgentRelease[]> {
  return (await get<{ releases?: ApiAgentRelease[] }>(`${base(accountId)}/agents/${key(agentId)}/releases`, signal)).releases ?? [];
}

/** getRollout is the desired state and status of one agent in one environment; null when nothing is deployed there. */
export async function getRollout(accountId: string, agentId: string, environment: string, signal?: AbortSignal): Promise<ApiRollout | null> {
  try {
    return await get<ApiRollout>(`${base(accountId)}/agents/${key(agentId)}/environments/${key(environment)}/rollout`, signal);
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) return null;
    throw e;
  }
}

export async function listRevisions(accountId: string, agentId: string, environment: string, signal?: AbortSignal): Promise<ApiDeployment[]> {
  const path = `${base(accountId)}/agents/${key(agentId)}/environments/${key(environment)}/rollout/revisions?pageSize=20`;
  return (await get<{ revisions?: ApiDeployment[] }>(path, signal)).revisions ?? [];
}

export async function listFleetEvents(accountId: string, agentId: string, environment: string, signal?: AbortSignal): Promise<ApiFleetEvent[]> {
  const query = new URLSearchParams({ agentId, environment, pageSize: "30" });
  return (await get<{ events?: ApiFleetEvent[] }>(`${base(accountId)}/fleet-events?${query}`, signal)).events ?? [];
}

/** listAccountFleets is the fleets granted to the account and what each reports (needs deployments.read), by name. */
export async function listAccountFleets(accountId: string, signal?: AbortSignal): Promise<ApiFleet[]> {
  return (await get<{ fleets?: ApiFleet[] }>(`${base(accountId)}/fleets`, signal)).fleets ?? [];
}

export async function listPromotions(accountId: string, agentId: string, signal?: AbortSignal): Promise<ApiPromotion[]> {
  return (await get<{ promotions?: ApiPromotion[] }>(`${base(accountId)}/agents/${key(agentId)}/promotions?pageSize=20`, signal)).promotions ?? [];
}

/** inParallel runs the jobs with at most n in flight and keeps their order. */
export async function inParallel<T, R>(items: T[], n: number, job: (item: T) => Promise<R>): Promise<R[]> {
  const out: R[] = new Array(items.length);
  let next = 0;
  async function worker() {
    for (let i = next++; i < items.length; i = next++) out[i] = await job(items[i]);
  }
  await Promise.all(Array.from({ length: Math.min(n, items.length) }, worker));
  return out;
}

/**
 * loadBoard reads the account's environments and agents, then the latest release and the rollout of every agent in every
 * environment. That is one call per agent and environment, bounded; a list of rollouts in one call is a request to the API.
 */
export async function loadBoardInput(accountId: string, signal?: AbortSignal): Promise<BoardInput> {
  // The names of the fleets are a nicety, as the history of a rollout is: a failure to read them must not hide the board.
  const [environments, agents, fleets] = await Promise.all([
    listEnvironments(accountId, signal), listAgents(accountId, signal), listAccountFleets(accountId, signal).catch(() => null),
  ]);
  const versions = await inParallel(agents, 6, async (a) => {
    const list = await listReleases(accountId, a.id, signal);
    return list.reduce((latest, v) => Math.max(latest, v.number), 0);
  });
  const latestVersion: Record<string, number> = {};
  agents.forEach((a, i) => { latestVersion[a.id] = versions[i]; });

  const cells = agents.flatMap((a) => environments.map((e) => ({ agent: a.id, env: e.name })));
  const rollouts: Record<string, ApiRollout | null> = {};
  const found = await inParallel(cells, 8, (c) => getRollout(accountId, c.agent, c.env, signal));
  cells.forEach((c, i) => { rollouts[`${c.agent}/${c.env}`] = found[i]; });
  return { environments, agents: agents.map((a) => ({ id: a.id, name: a.name })), latestVersion, rollouts, fleets };
}

/** loadBoard is the board as it reads now. A screen keeps the input and builds the board at render, so that its words follow the language. */
export async function loadBoard(accountId: string, signal?: AbortSignal): Promise<Board> {
  return buildBoard(await loadBoardInput(accountId, signal));
}

/** getPermissions is what the signed-in person's role may do; null when it cannot be read, and then the server decides. */
export async function getPermissions(accountId: string, signal?: AbortSignal): Promise<Permissions> {
  try {
    const p = await get<{ role?: string; permissions?: string[] }>(`${base(accountId)}/permissions`, signal);
    return { role: p.role ?? "", permissions: p.permissions ?? [] };
  } catch {
    return null;
  }
}

export type RolloutScreen = {
  permissions: Permissions;
  rollout: ApiRollout | null;
  agent: ApiAgent;
  environment: ApiEnvironment | undefined;
  revisions: ApiDeployment[];
  events: ApiFleetEvent[];
  promotions: ApiPromotion[];
  /** The fleets of the project, to name the ones a rollout waits for; null when they could not be read. */
  fleets: ApiFleet[] | null;
};

/** loadRolloutScreen reads everything one rollout screen shows, in one round of parallel calls. */
export async function loadRolloutScreen(accountId: string, agentId: string, environment: string, signal?: AbortSignal): Promise<RolloutScreen> {
  const [rollout, agent, environments, revisions, events, promotions, permissions, fleets] = await Promise.all([
    getRollout(accountId, agentId, environment, signal),
    getAgent(accountId, agentId, signal),
    listEnvironments(accountId, signal),
    // History is a nicety: a failure to read it must not hide the rollout.
    listRevisions(accountId, agentId, environment, signal).catch(() => [] as ApiDeployment[]),
    listFleetEvents(accountId, agentId, environment, signal).catch(() => [] as ApiFleetEvent[]),
    listPromotions(accountId, agentId, signal).catch(() => [] as ApiPromotion[]),
    getPermissions(accountId, signal),
    listAccountFleets(accountId, signal).catch(() => null),
  ]);
  return { permissions, rollout, agent, environment: environments.find((e) => e.name === environment), revisions, events, promotions, fleets };
}
