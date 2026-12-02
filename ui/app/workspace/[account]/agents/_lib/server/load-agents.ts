// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { type AgentListItem, toAgentListItem } from "../../../agent/_lib/agent-wire";
import { type ApiAgentPage, listApiAgentReleases, listApiAgents } from "../../../agent/_lib/server/agent-api";

export type AgentWithVersion = AgentListItem;

interface LoadAgentsParams {
  page: number;
  pageSize: number;
  query?: string;
  scope?: string;
  category?: string;
}

/**
 * The page of the list the URL names. The API pages by a token that leads forward only, so page N is reached through
 * the pages before it; a page past the last one is empty. Each row names the latest version of its agent and how many
 * it has, which the record of an agent does not say: one small request per row.
 */
export async function loadAgents(accountId: string, params: LoadAgentsParams) {
  const wanted = Number.isFinite(params.page) && params.page > 1 ? Math.floor(params.page) : 1;
  let result: ApiAgentPage = { agents: [], nextPageToken: "", totalSize: 0 };
  let pageToken = "";
  for (let page = 1; page <= wanted; page++) {
    result = await listApiAgents(accountId, { pageSize: params.pageSize, query: params.query, scope: params.scope, category: params.category, ...(pageToken ? { pageToken } : {}) });
    pageToken = result.nextPageToken;
    if (!pageToken && page < wanted) {
      result = { ...result, agents: [] };
      break;
    }
  }
  const data = await Promise.all(
    result.agents.map(async (agent) => {
      const releases = await listApiAgentReleases(accountId, agent.id, { pageSize: 1, orderBy: "number desc" }).catch(() => null);
      return toAgentListItem(agent, { latestNumber: releases?.releases[0]?.number, count: releases?.totalSize });
    }),
  );
  return { data, count: result.totalSize, pageCount: Math.max(Math.ceil(result.totalSize / params.pageSize), 1) };
}

/** The agents the switcher of the header offers, by name: the first page of them, without their versions. */
export async function loadAgentNames(accountId: string, limit: number): Promise<Array<{ id: string; name: string }>> {
  const result = await listApiAgents(accountId, { pageSize: limit });
  return result.agents.map((agent) => ({ id: agent.id, name: agent.name }));
}
