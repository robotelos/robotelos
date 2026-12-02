// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { i18n } from 'i18next';

import type { I18nResolver, I18nSettings } from './index';
import { createLoadedInstance } from './load';

/** A fresh instance for one request, so two requests in different languages never share state. */
export function initializeServerI18n(settings: I18nSettings, resolver: I18nResolver): Promise<i18n> {
  return createLoadedInstance(settings, resolver);
}

/**
 * The languages of the application that an Accept-Language header asks for, the most wanted first.
 * A regional variant counts for its language; a weight that cannot be read counts as the lowest wish.
 */
export function parseAcceptLanguageHeader(header: string | null | undefined, accepted: readonly string[]): string[] {
  if (!header) return [];

  const wishes = header.split(',').flatMap((part, position) => {
    const [tag = '', ...params] = part.split(';').map((piece) => piece.trim());
    const weightParam = params.map((p) => /^q\s*=\s*(.*)$/i.exec(p)?.[1]).find((w) => w !== undefined);

    let weight = 1;
    if (weightParam !== undefined) {
      const parsed = Number(weightParam.trim());
      weight = weightParam.trim() === '' || Number.isNaN(parsed) ? Number.MIN_VALUE : parsed;
    }
    if (weight <= 0) return [];

    const language = tag.split('-')[0]?.toLowerCase() ?? '';
    const match = accepted.find((candidate) => candidate.toLowerCase() === language);
    return match ? [{ match, weight, position }] : [];
  });

  wishes.sort((a, b) => b.weight - a.weight || a.position - b.position);
  return [...new Set(wishes.map((wish) => wish.match))];
}
