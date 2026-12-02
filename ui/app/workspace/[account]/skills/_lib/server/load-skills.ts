// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { type SkillWithVersion, toSkillListItem } from "../skill-wire";
import { listApiSkills } from "./skill-api";

export type { SkillWithVersion };

interface LoadSkillsParams {
  page: number;
  pageSize?: number;
  query?: string;
}

export async function loadSkills(accountId: string, params: LoadSkillsParams) {
  const { page, pageSize = 10, query } = params;
  const result = await listApiSkills(accountId, { page, pageSize, query });
  return {
    data: (result.skills ?? []).map(toSkillListItem),
    count: result.total ?? 0,
    page: result.page ?? page,
    pageCount: Math.max(result.pageCount ?? 1, 1),
  };
}
