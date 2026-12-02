// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import { notFound } from "next/navigation";

import { compareAgentReleases } from "@robotelos/application/agent-release-comparison";

import { ControlApiError } from "~/lib/control-api";

import { toComparisonRelease } from "../../agent-wire";
import { getApiAgent, getApiAgentRelease } from "../agent-api";
import { listAllApiAgentReleases } from "../load-agent-releases";

/**
 * Two releases of the agent, side by side: each is what the draft held when it was frozen. A release the
 * agent does not have is a missing page.
 */
export async function compareAgentReleasesAction(account: string, input: { agentId: string; firstId: string; secondId: string }) {
  try {
    await getApiAgent(account, input.agentId); // a missing or foreign agent is a 404 before anything is compared
    const releases = await listAllApiAgentReleases(account, input.agentId);
    const first = releases.find((release) => release.id === input.firstId);
    const second = releases.find((release) => release.id === input.secondId);
    if (!first || !second) notFound();
    const [older, newer] = await Promise.all([
      getApiAgentRelease(account, input.agentId, first.number),
      getApiAgentRelease(account, input.agentId, second.number),
    ]);
    return compareAgentReleases(toComparisonRelease(input.agentId, older), toComparisonRelease(input.agentId, newer));
  } catch (error) {
    if (error instanceof ControlApiError && (error.status === 404 || error.status === 403)) notFound();
    throw error;
  }
}
