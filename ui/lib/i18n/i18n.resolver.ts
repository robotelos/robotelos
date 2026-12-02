// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { getLogger as logger } from '~/lib/logger';

type Translations = Record<string, string>;

/**
 * Reads public/locales/<language>/<namespace>.json. A file that is missing
 * or broken is logged and yields an empty object.
 */
export async function i18nResolver(language: string, namespace: string): Promise<Translations> {
  const relativePath = `public/locales/${language}/${namespace}.json`;

  try {
    const file = await import(`../../public/locales/${language}/${namespace}.json`);

    return file as Translations;
  } catch (error) {
    const log = logger();
    log.error(error instanceof Error ? error.message : error);
    log.warn(`No readable translation file at ${relativePath}`);

    // Returning nothing instead of throwing keeps i18next from retrying.
    return {};
  }
}
