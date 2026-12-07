// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { CreateTeamSchema, TeamNameSchema } from './create-team.schema';

const messages = (name: string) => {
  const result = TeamNameSchema.safeParse(name);
  return result.success ? [] : result.error.issues.map((issue) => issue.message);
};

describe('TeamNameSchema', () => {
  it('accepts plain and non-Latin names', () => {
    expect(TeamNameSchema.safeParse('Platform team').success).toBe(true);
    expect(TeamNameSchema.safeParse('チーム').success).toBe(true);
  });

  it('enforces the length bounds 2 to 50', () => {
    expect(TeamNameSchema.safeParse('a').success).toBe(false);
    expect(TeamNameSchema.safeParse('ab').success).toBe(true);
    expect(TeamNameSchema.safeParse('a'.repeat(50)).success).toBe(true);
    expect(TeamNameSchema.safeParse('a'.repeat(51)).success).toBe(false);
  });

  it('flags special characters with the translation key', () => {
    for (const bad of ['a/b', 'a.b', 'a@b', 'a<b>', 'a"b']) {
      expect(messages(bad)).toContain('teams:specialCharactersError');
    }
  });

  it('flags reserved names case-insensitively with the translation key', () => {
    expect(messages('Settings')).toEqual(['teams:reservedNameError']);
    expect(messages('billing')).toEqual(['teams:reservedNameError']);
  });
});

describe('CreateTeamSchema', () => {
  it('requires a valid name and nothing else', () => {
    expect(CreateTeamSchema.safeParse({ name: 'Team A' }).success).toBe(true);
    expect(CreateTeamSchema.safeParse({}).success).toBe(false);
  });

  it('takes the audience members or customers and defaults to members', () => {
    expect(CreateTeamSchema.parse({ name: 'Team A' }).audience).toBe('members');
    expect(CreateTeamSchema.parse({ name: 'Shop', audience: 'customers' }).audience).toBe('customers');
    expect(CreateTeamSchema.safeParse({ name: 'Shop', audience: 'everyone' }).success).toBe(false);
  });
});

describe('TeamNameSchema forbidden characters (table)', () => {
  const backslash = String.fromCharCode(92);
  const forbidden = [...'!@#$%^&*()+=[]{};\':"|,.<>/?', backslash];
  it.each(forbidden)('rejects %s', (ch) => {
    expect(messages(`ab${ch}cd`)).toContain('teams:specialCharactersError');
  });
  it('rejects a name that is only a backslash between letters', () => {
    expect(TeamNameSchema.safeParse(`a${backslash}b`).success).toBe(false);
  });
  const allowed = [...'-_ ~`'].concat(['é', 'ß', '名', '1']);
  it.each(allowed)('accepts %s', (ch) => {
    expect(TeamNameSchema.safeParse(`ab${ch}cd`).success).toBe(true);
  });
});
