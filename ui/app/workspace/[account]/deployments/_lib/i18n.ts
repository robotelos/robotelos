// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { de } from "./de";

// Texts are written in English where they are used, and the English text is the key: t("Refresh now"). A language other than
// English is a dictionary from that text to its translation, so a text with no entry shows in English and never as a blank
// or a key. A test finds the texts that have no entry and the entries whose {placeholders} differ from the text's.

export type Locale = "en" | "de";

const dictionaries: Record<Locale, Record<string, string>> = { en: {}, de };

// The language is the application's own (the `lang` cookie, read by i18next); a screen tells this module which one it shows,
// so that the sentences that the logic builds follow it. English until a screen has said otherwise.
let current: Locale = "en";

export function getLocale(): Locale {
  return current;
}

/** setLocale sets the language of every text from now on. A screen calls it while rendering, with the application's language. */
export function setLocale(locale: Locale): void {
  current = locale;
}

/** t says a text in the current language, filling in {placeholders}. */
export function t(text: string, params?: Record<string, string | number>): string {
  const phrase = dictionaries[current][text] ?? text;
  return params ? phrase.replace(/\{(\w+)\}/g, (whole, name: string) => (name in params ? String(params[name]) : whole)) : phrase;
}

/** dictionary is the entries of one language, for the test that keeps them complete. */
export function dictionary(locale: Locale): Record<string, string> {
  return dictionaries[locale];
}
