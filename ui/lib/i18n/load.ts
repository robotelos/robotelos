// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type i18n, createInstance } from 'i18next';

import type { I18nResolver, I18nSettings } from './index';

/**
 * A new i18next instance with the files of the language, and of the fallback language, already read.
 * A file that cannot be read is reported and left out: its keys then render as the key itself.
 */
export async function createLoadedInstance(settings: I18nSettings, resolver: I18nResolver): Promise<i18n> {
  const languages = [...new Set([settings.lng, settings.fallbackLng])];
  const resources: Record<string, Record<string, Record<string, string>>> = {};

  await Promise.all(
    languages.flatMap((language) =>
      settings.ns.map(async (namespace) => {
        try {
          const file = await resolver(language, namespace);
          (resources[language] ??= {})[namespace] = file;
        } catch (error) {
          console.warn(`Could not load the translations ${language}/${namespace}`, error);
        }
      }),
    ),
  );

  const instance = createInstance();
  await instance.init({ ...settings, resources });
  return instance;
}
