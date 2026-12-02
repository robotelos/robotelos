// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { toVersionWithDetails } from "../prompt-wire";
import type { PromptVersionAgentUsage } from "../prompt-version-agent-usage";
import { currentUserId } from "./current-user";
import { listApiPromptVersions } from "./prompt-api";

export type PromptVersionWithDetails = Omit<ReturnType<typeof toVersionWithDetails>, "used_by_agents"> & {
  used_by_agents: PromptVersionAgentUsage[];
};

export async function loadPromptVersions(accountId: string, promptId: string): Promise<PromptVersionWithDetails[]> {
  const [versions, userId] = await Promise.all([listApiPromptVersions(accountId, promptId), currentUserId()]);
  return versions.map((version) => toVersionWithDetails(version, userId));
}
