// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

/** The part of i18next's `t` that this module needs. */
export type Translate = (key: string, options?: { defaultValue?: string }) => string;

/**
 * The text to show for a form error. Schemas put i18n keys (`teams:reservedNameError`) in their zod messages; a message
 * that is not a key is shown as it is.
 */
export function translateFormError(message: string, t: Translate): string {
  return t(message, { defaultValue: message });
}
