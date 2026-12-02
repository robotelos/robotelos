// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { cache } from "react";

import { notFound } from "next/navigation";

import { ControlApiError } from "~/lib/control-api";

import { type AgentRelease, type ApiAgentRelease, toAgentReleaseRows } from "../agent-wire";
import { listApiAgentReleases } from "./agent-api";

export type { AgentRelease };

const PAGE_SIZE = 100; // the largest page the API serves

/** Every release of the agent, newest first, read once per request however many loaders of the page ask. */
export const listAllApiAgentReleases = cache(async (accountId: string, id: string): Promise<ApiAgentRelease[]> => {
  const releases: ApiAgentRelease[] = [];
  let pageToken = "";
  do {
    const page = await listApiAgentReleases(accountId, id, { pageSize: PAGE_SIZE, orderBy: "number desc", ...(pageToken ? { pageToken } : {}) });
    releases.push(...page.releases);
    pageToken = page.nextPageToken;
  } while (pageToken);
  return releases;
});

/** The releases of the agent, newest first. The working draft is no release: it is the card above them. */
export async function loadAgentReleases(accountId: string, id: string): Promise<AgentRelease[]> {
  try {
    return toAgentReleaseRows(await listAllApiAgentReleases(accountId, id));
  } catch (error) {
    if (error instanceof ControlApiError && (error.status === 404 || error.status === 403)) notFound();
    throw error;
  }
}
