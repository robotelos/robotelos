import { toast } from 'sonner';

import {
  type ActionFeedback,
  UserFacingError,
  rethrowNextControlFlow,
} from './action-feedback';

/** The slice of i18next's `t` this needs -- so a test can pass a stub. */
type Translate = (key: string, options?: Record<string, unknown>) => string;

/**
 * `ActionFeedbackAlert`'s counterpart for surfaces that report in a toast
 * (#1087): the same two kinds, the same rule -- a refusal shows its own
 * message, a failure shows a neutral text and the reference, never the
 * server's words.
 */
export function toastActionFeedback(feedback: ActionFeedback, t: Translate) {
  if (feedback.kind === 'refused') {
    toast.error(
      feedback.message,
      feedback.fields.length > 0
        ? {
            description: feedback.fields
              .map((entry) => `${entry.field}: ${entry.message}`)
              .join(' · '),
          }
        : undefined,
    );
    return;
  }

  toast.error(t('common:actionFeedback.failedTitle'), {
    description: [
      t('common:actionFeedback.failedMessage'),
      feedback.reference
        ? t('common:actionFeedback.reference', {
            reference: feedback.reference,
          })
        : null,
    ]
      .filter(Boolean)
      .join(' '),
  });
}

/**
 * What to tell a person about an error a component caught.
 *
 * Thrown by the SERVER in production, it carries a `digest` and a masked
 * message: a failure, shown as one, with the digest as its reference.
 *
 * Only a `UserFacingError` is shown with its own words -- client code that
 * wrote a message FOR the person ("Please select an agent first"). Anything
 * else without a digest -- a server action failing in development, a library
 * throwing -- gets the caller's neutral text: its message can be a database
 * error, and nothing marks it as meant for anyone (StabilityBot on !1092).
 *
 * A redirect or `notFound()` also carries a digest; it is RETHROWN, not shown,
 * so Next.js can finish it.
 */
export function toastCaughtError(
  error: unknown,
  t: Translate,
  fallback: string,
) {
  rethrowNextControlFlow(error);

  const fromServer =
    typeof error === 'object' &&
    error !== null &&
    typeof (error as { digest?: unknown }).digest === 'string';

  if (fromServer) {
    toastActionFeedback(
      {
        kind: 'failed',
        reference: (error as { digest: string }).digest,
      },
      t,
    );
    return;
  }

  toast.error(
    error instanceof UserFacingError && error.message
      ? error.message
      : fallback,
  );
}
