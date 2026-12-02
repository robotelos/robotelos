// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { ComponentType } from 'react';

// The request-scoped loader lives in the server module.
import { createI18nServerInstance as prepareTranslations } from './i18n.server';

/**
 * Wraps a page or layout so the translations of the current request are
 * loaded before the wrapped component renders. The request cache makes the
 * second and later calls free.
 */
export function withI18n<Props extends object>(Page: ComponentType<Props>) {
  async function WithTranslations(props: Props) {
    await prepareTranslations();

    return <Page {...props} />;
  }

  WithTranslations.displayName = 'WithTranslations';

  return WithTranslations;
}
