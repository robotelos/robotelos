/**
 * Classification of `ai_models.validation_warning`.
 *
 * The list used to render one hardcoded badge — "Not priced" — for *any* warning,
 * which was true only while pricing was the only kind. Image models added a
 * second ("not probed"), and the badge then claimed a correctly priced model had
 * no price.
 *
 * Deliberately NOT a new column: the warning is free text shown verbatim under
 * the badge, and a status enum would have to be kept in step with wording that is
 * meant to be readable. Matching a prefix that is defined here and used by every
 * producer keeps the coupling in one file instead of spread across a component.
 *
 * This module is intentionally plain (no `use server`) so the client list and the
 * server actions can share it.
 */

/** Prefix of the pricing-gap warning. Producers must build their text with it. */
export const MISSING_PRICE_WARNING_PREFIX = 'No price is configured for';

/** Prefix of the "validation deliberately skipped" warning. */
export const NOT_PROBED_WARNING_PREFIX = 'Not probed:';

export type ModelValidationWarningKind =
  | 'missing-price'
  | 'not-probed'
  | 'other';

export function classifyModelValidationWarning(
  warning: string | null | undefined,
): ModelValidationWarningKind | null {
  if (!warning) {
    return null;
  }
  if (warning.startsWith(MISSING_PRICE_WARNING_PREFIX)) {
    return 'missing-price';
  }
  if (warning.startsWith(NOT_PROBED_WARNING_PREFIX)) {
    return 'not-probed';
  }
  return 'other';
}

/**
 * Short badge label for a warning. `other` falls back to a neutral word rather
 * than guessing — a wrong specific label is worse than a vague correct one, which
 * is exactly the bug this replaces.
 */
export function modelValidationWarningLabel(
  kind: ModelValidationWarningKind,
): string {
  switch (kind) {
    case 'missing-price':
      return 'Not priced';
    case 'not-probed':
      return 'Not probed';
    default:
      return 'Warning';
  }
}
