// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from 'node:fs';

import { createInstance } from 'i18next';
import { describe, expect, it } from 'vitest';

import { CreateTeamSchema } from '~/lib/accounts/create-team.schema';
import { translateFormError } from '~/lib/form-error';

const teams = JSON.parse(readFileSync(new URL('../public/locales/en/teams.json', import.meta.url), 'utf8')) as Record<string, string>;

async function english() {
  const i18n = createInstance();
  await i18n.init({ lng: 'en', fallbackLng: 'en', ns: ['teams'], defaultNS: 'teams', resources: { en: { teams } } });
  return i18n.t.bind(i18n);
}

describe('translateFormError', () => {
  it('shows the English text of a zod message that is an i18n key, not the key', async () => {
    const t = await english();
    const result = CreateTeamSchema.safeParse({ name: 'settings' });
    expect(result.success).toBe(false);
    const message = result.error!.issues[0]!.message;
    expect(message).toBe('teams:reservedNameError');

    const shown = translateFormError(message, t);
    expect(shown).toBe(teams.reservedNameError);
    expect(shown).not.toContain('teams:');
  });

  it('translates the special-characters error', async () => {
    const t = await english();
    const result = CreateTeamSchema.safeParse({ name: 'a/b' });
    expect(translateFormError(result.error!.issues[0]!.message, t)).toBe(teams.specialCharactersError);
  });

  it('leaves a plain message that is not a key as it is', async () => {
    const t = await english();
    expect(translateFormError('Required', t)).toBe('Required');
  });
});
