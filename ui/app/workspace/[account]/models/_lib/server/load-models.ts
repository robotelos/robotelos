// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { type ModelRow, type ModelsQueryState, PAGE_SIZE, filterAndPage, toModelRow } from "../model-wire";
import { listApiModels } from "./model-api";

// The loader of the model list; the data comes from the Control API.

export interface ModelsSearchParams {
  page?: string;
  query?: string;
  provider?: string;
  status?: string;
  archived?: string;
}

export type { ModelsQueryState };

export interface LoadModelsResult {
  data: ModelRow[];
  page: number;
  pageSize: number;
  pageCount: number;
  total: number;
  query: ModelsQueryState;
  error?: string;
}

const trimmed = (value?: string) => (value?.trim() ? value.trim() : undefined);

export async function loadModels(accountId: string, params: ModelsSearchParams): Promise<LoadModelsResult> {
  const requestedPage = Number.parseInt(params.page ?? "1", 10);
  const includeArchived = params.archived === "1";
  const query: ModelsQueryState = {
    query: trimmed(params.query),
    provider: trimmed(params.provider),
    status: params.status === "active" || params.status === "inactive" ? params.status : undefined,
    includeArchived,
  };
  try {
    const models = await listApiModels(accountId, includeArchived);
    const rows = models.map((model) => toModelRow(model, accountId));
    return { ...filterAndPage(rows, query, Number.isFinite(requestedPage) ? requestedPage : 1), query };
  } catch (error) {
    return {
      data: [],
      page: 1,
      pageSize: PAGE_SIZE,
      pageCount: 1,
      total: 0,
      query,
      error: error instanceof Error ? error.message : "Failed to load models",
    };
  }
}
