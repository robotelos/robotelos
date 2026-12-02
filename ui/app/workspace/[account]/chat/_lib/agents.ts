// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { getRollout, listAgents, listEnvironments, inParallel } from "../../deployments/_lib/api";

// The agents a person can talk to in the playground: those that are deployed. An agent with no running deployment has no
// runtime to answer, so it is not offered; a draft is tested where it is authored. The list is read from the Control API's
// agents and rollouts, the same reading as the Deployments board.

export type PlayableAgent = { id: string; name: string; environments: string[] };

/**
 * configuredAgents reads an explicit list from NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS, a JSON array of {id, name}. It is for a
 * development stack whose Control API does not serve agents and rollouts yet, with the mock agent of the protocol server. When it
 * is set, the page says so; it is never used as a silent fallback.
 */
export function configuredAgents(raw: string | undefined): PlayableAgent[] | null {
  if (!raw) return null;
  try {
    const list: unknown = JSON.parse(raw);
    if (!Array.isArray(list)) return null;
    const agents = list.flatMap((a) => (a && typeof a.id === "string" && a.id !== "" ? [{ id: a.id as string, name: typeof a.name === "string" && a.name !== "" ? (a.name as string) : (a.id as string), environments: [] as string[] }] : []));
    return agents.length > 0 ? agents : null;
  } catch {
    return null;
  }
}

/** playableAgents are the agents with a deployment in at least one environment, by name. */
export async function playableAgents(accountId: string, signal?: AbortSignal): Promise<PlayableAgent[]> {
  const [environments, agents] = await Promise.all([listEnvironments(accountId, signal), listAgents(accountId, signal)]);
  const cells = agents.flatMap((a) => environments.map((e) => ({ agent: a, env: e.name })));
  const rollouts = await inParallel(cells, 8, (c) => getRollout(accountId, c.agent.id, c.env, signal));
  const where = new Map<string, string[]>();
  cells.forEach((c, i) => {
    if (rollouts[i]) where.set(c.agent.id, [...(where.get(c.agent.id) ?? []), c.env]);
  });
  return agents.filter((a) => where.has(a.id)).map((a) => ({ id: a.id, name: a.name, environments: where.get(a.id)! })).sort((a, b) => a.name.localeCompare(b.name));
}
