// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { type ModelChoice, type PromptChoice, type SkillChoice, toModelChoices, toPromptChoices, toSkillChoices } from "../../../agent/_lib/agent-wire";
import { listApiModels } from "../../../models/_lib/server/model-api";
import { listApiPrompts } from "../../../prompts/_lib/server/prompt-api";
import { listApiSkills } from "../../../skills/_lib/server/skill-api";

export type { ModelChoice, PromptChoice, SkillChoice };
/** The names the wizard and the form use for what they pick from. */
export type SkillWithVersions = SkillChoice;

const PAGE_SIZE = 100; // the largest page the API serves

/** Every page of a listing: the pickers offer the whole account, not a page of it. */
async function everything<T>(page: (n: number) => Promise<{ items?: T[]; pageCount?: number }>): Promise<T[]> {
  const out: T[] = [];
  for (let n = 1; ; n++) {
    const result = await page(n);
    out.push(...(result.items ?? []));
    if (n >= (result.pageCount ?? 1)) return out;
  }
}

/** The prompts of the account, each by its current version: that is the version an agent pins. Personalities are no system prompts. */
export async function loadPromptsWithVersions(accountId: string): Promise<PromptChoice[]> {
  const prompts = await everything(async (page) => {
    const result = await listApiPrompts(accountId, { page, pageSize: PAGE_SIZE });
    return { items: (result.prompts ?? []).filter((prompt) => prompt.promptType !== "personality"), pageCount: result.pageCount };
  });
  return toPromptChoices(prompts);
}

/** The personalities of the account (prompts of the type personality), each by its current version. */
export async function loadPersonalitiesWithVersions(accountId: string): Promise<PromptChoice[]> {
  const prompts = await everything(async (page) => {
    const result = await listApiPrompts(accountId, { page, pageSize: PAGE_SIZE, promptType: "personality" });
    return { items: result.prompts, pageCount: result.pageCount };
  });
  return toPromptChoices(prompts);
}

/** The skills of the account, each by its current version. */
export async function loadSkillsWithVersions(accountId: string): Promise<SkillChoice[]> {
  const skills = await everything(async (page) => {
    const result = await listApiSkills(accountId, { page, pageSize: PAGE_SIZE });
    return { items: result.skills, pageCount: result.pageCount };
  });
  return toSkillChoices(skills);
}

/** The active models of the account, each by the id of its current version. */
export async function loadActiveModelChoices(accountId: string): Promise<ModelChoice[]> {
  return toModelChoices(await listApiModels(accountId, false));
}
