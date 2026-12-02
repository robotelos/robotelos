// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use client';

import { useRouter } from 'next/navigation';

// Active language comes from i18next.
import { useTranslation } from 'react-i18next';

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '~/components/ui/select';

// Name of the cookie the server reads, and the languages on offer.
import { languages, I18N_COOKIE_NAME } from '~/lib/i18n/i18n.settings';

const COOKIE_MAX_AGE_SECONDS = 60 * 60 * 24 * 365;

/** A language written in itself ("Deutsch" for `de`), so people find theirs on a page in any language. */
function nameInOwnLanguage(code: string): string {
  const name = new Intl.DisplayNames([code], { type: 'language' }).of(code) ?? code;

  return `${name.charAt(0).toUpperCase()}${name.slice(1)}`;
}

/**
 * Language picker for the whole app. The server picks a page's language from
 * the language cookie, so a choice is stored there and the route is refreshed;
 * that way server-rendered text switches language too.
 */
export function LanguageSelector() {
  const router = useRouter();
  const { i18n } = useTranslation();
  const active = i18n.resolvedLanguage ?? i18n.language;

  const change = (code: string) => {
    if (code === active) return;

    const attributes = [
      `${I18N_COOKIE_NAME}=${encodeURIComponent(code)}`,
      'path=/',
      `max-age=${COOKIE_MAX_AGE_SECONDS}`,
      'samesite=lax',
    ];
    if (globalThis.location?.protocol === 'https:') attributes.push('secure');

    document.cookie = attributes.join('; ');
    router.refresh();
  };

  return (
    <Select value={active} onValueChange={change}>
      <SelectTrigger className="w-full max-w-xs" data-test="language-selector">
        <SelectValue />
      </SelectTrigger>

      <SelectContent>
        {languages.map((code) => (
          <SelectItem key={code} value={code} lang={code}>
            {nameInOwnLanguage(code)}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
