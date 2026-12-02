// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import {
  isPersonality,
  toPersonalityDetail,
  toPersonalityListItem,
  toPersonalitySpec,
} from './personality-wire';

// A personality is a prompt of the type personality: the pages use their own names, the API is the
// Prompts service.

const prompt = {
  id: 'p-1',
  name: 'friendly',
  description: 'Warm',
  promptType: 'personality',
  scope: 'personal',
  ownerUserId: 'user-1',
  version: 3,
  versionId: 'pv-3',
  versionCount: 3,
  content: 'Be warm.',
  updatedAt: '2026-11-18T10:00:00Z',
};

describe('personalities over the prompts API', () => {
  it('recognizes a personality by the type of the prompt', () => {
    expect(isPersonality(prompt)).toBe(true);
    expect(isPersonality({ ...prompt, promptType: 'completion' })).toBe(false);
    expect(isPersonality({ ...prompt, promptType: undefined })).toBe(false);
  });

  it('lists a personality with its current version number', () => {
    expect(toPersonalityListItem(prompt)).toEqual({
      id: 'p-1',
      name: 'friendly',
      description: 'Warm',
      scope: 'personal',
      owner_user_id: 'user-1',
      version: 3,
      updated_at: '2026-11-18T10:00:00Z',
    });
  });

  it('opens a personality with its content and the version the editor builds on', () => {
    expect(toPersonalityDetail(prompt)).toMatchObject({
      id: 'p-1',
      name: 'friendly',
      content: 'Be warm.',
      scope: 'personal',
      version: 3,
      owner_user_id: 'user-1',
    });
  });

  it('saves as a prompt of the type personality with the text and no arguments', () => {
    expect(toPersonalitySpec({ name: 'friendly', description: null, content: 'Be warm.', scope: 'team' })).toMatchObject({
      name: 'friendly',
      description: '',
      promptType: 'personality',
      scope: 'team',
      content: 'Be warm.',
      args: [],
      outputMode: 'text',
    });
  });
});
