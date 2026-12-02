// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// This module reads request data, so it must never reach the browser bundle.
import 'server-only';

import { cache as perRequest } from 'react';

import { headers, cookies } from 'next/headers';

import featureFlags from '~/config/feature-flags.config';
import { I18N_COOKIE_NAME, getI18nSettings, languages } from '~/lib/i18n/i18n.settings';
import { initializeServerI18n, parseAcceptLanguageHeader } from '~/lib/i18n/server';

import { i18nResolver } from './i18n.resolver';

/** The value when the app ships that language, else the first (default) language. */
function knownLanguageOrDefault(value: string | undefined): string {
  if (value !== undefined && languages.includes(value)) {
    return value;
  }

  console.warn(`Invalid language, using "${languages[0]}"`);

  return languages[0] as string;
}

/** The first language of the Accept-Language header that the app ships. */
async function browserLanguage(): Promise<string | undefined> {
  const requestHeaders = await headers();
  const header = requestHeaders.get('accept-language');

  return header ? parseAcceptLanguageHeader(header, languages)[0] : undefined;
}

/**
 * Chooses the language (the cookie wins, then the browser when the feature
 * flags ask for it) and loads its translations for this request.
 */
async function loadForRequest() {
  const jar = await cookies();
  const stored = jar.get(I18N_COOKIE_NAME)?.value;

  let language: string | undefined;

  if (stored) {
    language = knownLanguageOrDefault(stored);
  } else if (featureFlags.languagePriority === 'user') {
    language = knownLanguageOrDefault(await browserLanguage());
  }

  return initializeServerI18n(getI18nSettings(language), i18nResolver);
}

/** One instance per server request, however often a component asks. */
export const createI18nServerInstance = perRequest(loadForRequest);
