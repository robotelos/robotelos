// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { type PromptListItem, toPromptListItem } from "../prompt-wire";
import { listApiPrompts } from "./prompt-api";

export type { PromptListItem };

// Alias for PromptListItem to match existing consumer types
export type PromptWithVersion = PromptListItem;

interface LoadPromptsParams {
  page: number;
  pageSize: number;
  query?: string;
}

export async function loadPrompts(accountId: string, params: LoadPromptsParams) {
  const result = await listApiPrompts(accountId, params);
  return {
    data: (result.prompts ?? []).map((prompt) => toPromptListItem(prompt, accountId)),
    page: result.page ?? params.page,
    pageCount: Math.max(result.pageCount ?? 1, 1),
  };
}
