// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { type Lock, MAX_PAGE_SIZE, collectPages, lockFields, lockQuery, readPageByNumber } from "~/lib/api-lock";
import { controlApi } from "~/lib/control-api";

import type { ApiSkill, ApiSkillSpec, ApiSkillVersion } from "../skill-wire";

// The Skills service of the Control API (api/proto/robotelos/controlplane/v1/skills.proto). Every call names the
// account it works in: the account of the page URL, never the active account of the user.

const skillsPath = (accountId: string, suffix = "") => `/api/v1/accounts/${encodeURIComponent(accountId)}/skills${suffix}`;
const one = (accountId: string, id: string, suffix = "") => skillsPath(accountId, `/${encodeURIComponent(id)}${suffix}`);

export interface ApiSkillPage {
  skills?: ApiSkill[];
  total?: number;
  page?: number;
  pageSize?: number;
  pageCount?: number;
}

/** One numbered page of the skills; the page number of the address is turned into the tokens to follow. */
export async function listApiSkills(accountId: string, params: { page: number; pageSize: number; query?: string }): Promise<ApiSkillPage> {
  const filters = new URLSearchParams({ pageSize: String(params.pageSize) });
  if (params.query?.trim()) filters.set("query", params.query.trim());
  const result = await readPageByNumber(
    async (pageToken) => {
      const query = new URLSearchParams(filters);
      if (pageToken) query.set("pageToken", pageToken);
      const response = await controlApi<{ skills?: ApiSkill[]; nextPageToken?: string; totalSize?: number }>(`${skillsPath(accountId)}?${query}`);
      return { items: response.skills ?? [], nextPageToken: response.nextPageToken, totalSize: response.totalSize };
    },
    params.pageSize,
    params.page,
  );
  return { skills: result.items, total: result.total, page: result.page, pageSize: params.pageSize, pageCount: result.pageCount };
}

export async function getApiSkill(accountId: string, id: string): Promise<ApiSkill> {
  return controlApi<ApiSkill>(one(accountId, id));
}

/** Every version of the skill, the newest first (the API's default order), read page by page. */
export async function listApiSkillVersions(accountId: string, id: string): Promise<ApiSkillVersion[]> {
  return collectPages(async (pageToken) => {
    const query = new URLSearchParams({ pageSize: String(MAX_PAGE_SIZE) });
    if (pageToken) query.set("pageToken", pageToken);
    const response = await controlApi<{ versions?: ApiSkillVersion[]; nextPageToken?: string }>(`${one(accountId, id, "/versions")}?${query}`);
    return { items: response.versions ?? [], nextPageToken: response.nextPageToken };
  });
}

export async function createApiSkill(accountId: string, spec: ApiSkillSpec): Promise<ApiSkill> {
  return controlApi<ApiSkill>(skillsPath(accountId), { method: "POST", body: { spec } });
}

export async function updateApiSkill(accountId: string, id: string, spec: ApiSkillSpec, expectedVersion: number, force: boolean): Promise<ApiSkill> {
  return controlApi<ApiSkill>(one(accountId, id), { method: "PUT", body: { spec, ...lockFields(force ? { force: true } : { expectedVersion }) } });
}

export async function duplicateApiSkill(accountId: string, id: string): Promise<ApiSkill> {
  return controlApi<ApiSkill>(one(accountId, id, ":duplicate"), { method: "POST" });
}

export async function deleteApiSkill(accountId: string, id: string, lock: Lock): Promise<void> {
  await controlApi<void>(one(accountId, id, lockQuery(lock)), { method: "DELETE" });
}
