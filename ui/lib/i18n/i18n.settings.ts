// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { createI18nSettings } from './index';

const configuredDefault = process.env.NEXT_PUBLIC_DEFAULT_LOCALE;
const fallbackLanguage = configuredDefault || 'en';

/** Every language the app ships; the configured default comes first. */
export const languages: string[] = [...new Set([fallbackLanguage, 'en', 'de'])];

/** Cookie that remembers the chosen language. */
export const I18N_COOKIE_NAME: string = "lang";

/** Namespaces loaded when a caller names none. */
export const defaultI18nNamespaces = [
  'common', 'generativeUi', 'auth', 'account', 'teams', 'channels', 'admin', 'agent',
  'automation', 'workflow-definitions', 'data_sets', 'deployments', 'environments',
  'feature-flags', 'feedback', 'guardrails', 'home', 'knowledge', 'mcp', 'mock_users',
  'models', 'notifications', 'personalities', 'personas', 'prompts', 'resources',
  'settings', 'skills', 'parties', 'tests', 'workflows', 'extensions', 'assistant',
];

/**
 * Builds the i18next settings for one language. A language the app does not
 * ship is replaced by the default one, with a warning.
 */
export function getI18nSettings(
  language: string | undefined,
  namespaces: string | string[] = defaultI18nNamespaces,
) {
  let chosen = language ?? fallbackLanguage;

  if (!languages.includes(chosen)) {
    console.warn(`Unsupported language "${chosen}", using "${fallbackLanguage}"`);
    chosen = fallbackLanguage;
  }

  return createI18nSettings({ language: chosen, namespaces, languages });
}
