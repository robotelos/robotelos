// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// The mapping between the personality pages and the Control API. A personality is a prompt of the type
// personality (docs/architecture/agents-slice.md, 13): the pages use their own names, the API is the
// Prompts service. Pure functions, so they are unit tested.

import { WorkspaceScope } from '@robotelos/domain';

import type { ApiPrompt, ApiPromptSpec } from '../../prompts/_lib/prompt-wire';

const scopeOf = (value?: string) => (value === 'personal' ? WorkspaceScope.Personal : WorkspaceScope.Team);

export const PERSONALITY_PROMPT_TYPE = 'personality';

export const isPersonality = (prompt: Pick<ApiPrompt, 'promptType'>) => prompt.promptType === PERSONALITY_PROMPT_TYPE;

export interface PersonalityListItem {
  id: string;
  name: string;
  description: string | null;
  scope: WorkspaceScope;
  owner_user_id: string | null;
  version: number;
  updated_at: string;
}

export function toPersonalityListItem(prompt: ApiPrompt): PersonalityListItem {
  return {
    id: prompt.id,
    name: prompt.name,
    description: prompt.description || null,
    scope: scopeOf(prompt.scope),
    owner_user_id: prompt.ownerUserId || null,
    version: prompt.version,
    updated_at: prompt.updatedAt ?? '',
  };
}

export interface PersonalityDetail extends PersonalityListItem {
  content: string;
}

export function toPersonalityDetail(prompt: ApiPrompt): PersonalityDetail {
  return { ...toPersonalityListItem(prompt), content: prompt.content };
}

/** What the forms save, as the body of CreatePrompt and UpdatePrompt. A personality is plain text. */
export function toPersonalitySpec(data: { name: string; description?: string | null; content: string; scope?: string }): ApiPromptSpec {
  return {
    name: data.name,
    description: data.description ?? '',
    promptType: PERSONALITY_PROMPT_TYPE,
    scope: data.scope ?? 'team',
    content: data.content,
    args: [],
    features: {},
    outputMode: 'text',
    outputEnumValues: [],
    outputExamples: [],
    outputStrict: true,
  };
}
