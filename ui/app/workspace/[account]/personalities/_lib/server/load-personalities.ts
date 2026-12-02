// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { listApiPrompts } from "../../../prompts/_lib/server/prompt-api";
import { type PersonalityListItem, PERSONALITY_PROMPT_TYPE, toPersonalityListItem } from "../personality-wire";

export type { PersonalityListItem };

const DEFAULT_PAGE_SIZE = 10;

interface LoadPersonalitiesParams {
  page: number;
  pageSize?: number;
  query?: string;
}

export async function loadPersonalitiesList(accountId: string, params: LoadPersonalitiesParams) {
  const { page = 1, pageSize = DEFAULT_PAGE_SIZE, query } = params;
  const result = await listApiPrompts(accountId, { page, pageSize, query, promptType: PERSONALITY_PROMPT_TYPE });
  return {
    data: (result.prompts ?? []).map(toPersonalityListItem),
    page: result.page ?? page,
    pageSize: result.pageSize ?? pageSize,
    pageCount: Math.max(result.pageCount ?? 1, 1),
  };
}
