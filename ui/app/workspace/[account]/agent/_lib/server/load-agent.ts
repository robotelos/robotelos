// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { notFound } from "next/navigation";

import { ControlApiError } from "~/lib/control-api";

import { listApiModels } from "../../../models/_lib/server/model-api";
import { type Agent, toAgent } from "../agent-wire";
import { getApiAgent, getApiAgentDraft } from "./agent-api";
import { listAllApiAgentReleases } from "./load-agent-releases";

export type { Agent };

/**
 * The agent as its pages edit it: its record and its working draft, with the number of its latest release and the name
 * of the model the draft pins. One that is not there, or another member's personal one, is a missing page.
 */
export async function loadAgent(accountId: string, id: string): Promise<Agent> {
  try {
    const [agent, draft, releases, models] = await Promise.all([
      getApiAgent(accountId, id),
      getApiAgentDraft(accountId, id),
      listAllApiAgentReleases(accountId, id),
      // The name of the model is a label: without the list the page still works.
      listApiModels(accountId, true).catch(() => []),
    ]);
    const model = models.find((candidate) => candidate.versionId && candidate.versionId === draft.spec?.modelVersionId);
    return toAgent(agent, draft, accountId, {
      latestReleaseNumber: releases[0]?.number ?? 0,
      model: model ? { name: model.name, provider: model.provider, identifier: model.providerModelId } : null,
    });
  } catch (error) {
    if (error instanceof ControlApiError && (error.status === 404 || error.status === 403)) notFound();
    throw error;
  }
}
