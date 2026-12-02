// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { type Lock, MAX_PAGE_SIZE, collectPages, lockFields, lockQuery, readPageByNumber } from "~/lib/api-lock";
import { controlApi } from "~/lib/control-api";

import type { ApiContractProblem, ApiPrompt, ApiPromptSpec, ApiPromptVersion } from "../prompt-wire";

// The Prompts service of the Control API (api/proto/robotelos/controlplane/v1/prompts.proto). Every call names
// the account it works in: the account of the page's URL, never the user's "active" account.

const promptsPath = (accountId: string, suffix = "") => `/api/v1/accounts/${encodeURIComponent(accountId)}/prompts${suffix}`;
const one = (accountId: string, id: string, suffix = "") => promptsPath(accountId, `/${encodeURIComponent(id)}${suffix}`);

export interface ApiPromptPage {
  prompts?: ApiPrompt[];
  total?: number;
  page?: number;
  pageSize?: number;
  pageCount?: number;
}

export interface ApiSavedPrompt {
  prompt: ApiPrompt;
  warnings?: ApiContractProblem[];
}

/**
 * One numbered page of the prompts. The API pages by token; the page number of the address is turned into the tokens
 * to follow (see readPageByNumber), and a page past the end is the last one. The filters are part of every request.
 */
export async function listApiPrompts(accountId: string, params: { page: number; pageSize: number; query?: string; promptType?: string; scope?: string }): Promise<ApiPromptPage> {
  const filters = new URLSearchParams({ pageSize: String(params.pageSize) });
  if (params.query?.trim()) filters.set("query", params.query.trim());
  if (params.promptType) filters.set("promptType", params.promptType);
  if (params.scope) filters.set("scope", params.scope);
  const result = await readPageByNumber(
    async (pageToken) => {
      const query = new URLSearchParams(filters);
      if (pageToken) query.set("pageToken", pageToken);
      const response = await controlApi<{ prompts?: ApiPrompt[]; nextPageToken?: string; totalSize?: number }>(`${promptsPath(accountId)}?${query}`);
      return { items: response.prompts ?? [], nextPageToken: response.nextPageToken, totalSize: response.totalSize };
    },
    params.pageSize,
    params.page,
  );
  return { prompts: result.items, total: result.total, page: result.page, pageSize: params.pageSize, pageCount: result.pageCount };
}

export async function getApiPrompt(accountId: string, id: string): Promise<ApiPrompt> {
  return controlApi<ApiPrompt>(one(accountId, id));
}

/** Every version of the prompt, the newest first (the API's default order), read page by page. */
export async function listApiPromptVersions(accountId: string, id: string): Promise<ApiPromptVersion[]> {
  return collectPages(async (pageToken) => {
    const query = new URLSearchParams({ pageSize: String(MAX_PAGE_SIZE) });
    if (pageToken) query.set("pageToken", pageToken);
    const response = await controlApi<{ versions?: ApiPromptVersion[]; nextPageToken?: string }>(`${one(accountId, id, "/versions")}?${query}`);
    return { items: response.versions ?? [], nextPageToken: response.nextPageToken };
  });
}

export async function createApiPrompt(accountId: string, spec: ApiPromptSpec): Promise<ApiSavedPrompt> {
  return controlApi<ApiSavedPrompt>(promptsPath(accountId), { method: "POST", body: { spec } });
}

export async function updateApiPrompt(
  accountId: string,
  id: string,
  spec: ApiPromptSpec,
  expectedVersion: number,
  force: boolean,
): Promise<ApiSavedPrompt> {
  return controlApi<ApiSavedPrompt>(one(accountId, id), { method: "PUT", body: { spec, ...lockFields(force ? { force: true } : { expectedVersion }) } });
}

export async function duplicateApiPrompt(accountId: string, id: string): Promise<ApiPrompt> {
  return controlApi<ApiPrompt>(one(accountId, id, ":duplicate"), { method: "POST" });
}

export async function deleteApiPrompt(accountId: string, id: string, lock: Lock): Promise<void> {
  await controlApi<void>(one(accountId, id, lockQuery(lock)), { method: "DELETE" });
}
