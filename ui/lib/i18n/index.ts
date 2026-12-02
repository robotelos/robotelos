// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { InitOptions } from 'i18next';

/** Reads the translation file of one language and namespace. */
export type I18nResolver = (language: string, namespace: string) => Promise<Record<string, string>>;

export interface I18nSettingsInput {
  /** The language to render in. */
  language: string;
  /** Every language the application has; the first one is the fallback. */
  languages: readonly string[];
  /** One namespace or several. */
  namespaces: string | readonly string[];
}

/** The options for i18next, plus the list of files to load. */
export interface I18nSettings extends InitOptions {
  lng: string;
  fallbackLng: string;
  supportedLngs: string[];
  ns: string[];
}

export function createI18nSettings(input: I18nSettingsInput): I18nSettings {
  const ns = typeof input.namespaces === 'string' ? [input.namespaces] : [...input.namespaces];

  return {
    lng: input.language,
    fallbackLng: input.languages[0] ?? input.language,
    supportedLngs: [...input.languages],
    ns,
    // A key written without a namespace is looked up in all of them.
    defaultNS: ns[0],
    fallbackNS: ns,
    // React escapes text where it renders it; escaping here as well would do it twice.
    interpolation: { escapeValue: false },
    react: { useSuspense: false },
  };
}
