import { isHTTPAccessFallbackError } from 'next/dist/client/components/http-access-fallback/http-access-fallback';
import { isRedirectError } from 'next/dist/client/components/redirect-error';

import { isActionRefusal } from '~/lib/action-refusal';

import { reportDeploymentMismatch } from './deployment-mismatch';

/**
 * What a person is shown when a server action does not succeed (#1087).
 *
 * Two kinds, and the line between them is the whole point:
 *
 * - `refused`: the action RETURNED a refusal. Its message was written for the
 *   person by the rule that refused ("this model is not available in this
 *   workspace"), and it may name fields. Show it.
 * - `failed`: the action THREW. In production Next.js has replaced the message;
 *   in development it is whatever the server said -- a database error, a stack
 *   frame. Neither is for a person, so only the `digest` is kept: the
 *   reference that finds the logged error (#1023).
 *
 * Pure, so the rule is tested without rendering anything.
 */
export type ActionFeedback =
  | {
      readonly kind: 'refused';
      readonly message: string;
      readonly fields: readonly {
        readonly field: string;
        readonly message: string;
      }[];
    }
  | { readonly kind: 'failed'; readonly reference: string | null };

/** The feedback for a returned value, or `null` when it is not a refusal. */
export function feedbackFromResult(result: unknown): ActionFeedback | null {
  if (!isActionRefusal(result)) return null;

  return {
    kind: 'refused',
    message: result.message,
    fields: Object.entries(result.fields ?? {}).map(([field, message]) => ({
      field,
      message,
    })),
  };
}

/** The feedback for a thrown error: always `failed`, never its message. */
export function feedbackFromError(error: unknown): ActionFeedback {
  const digest =
    typeof error === 'object' &&
    error !== null &&
    'digest' in error &&
    typeof (error as { digest: unknown }).digest === 'string'
      ? (error as { digest: string }).digest
      : null;

  return { kind: 'failed', reference: digest };
}

/**
 * Run a server action from a component and say what to show.
 *
 * The three cases every caller otherwise repeats:
 *
 * - a redirect is RETHROWN: it is navigation (a session that expired), not a
 *   failure, and swallowing it would leave the person on a dead page;
 * - an action the server no longer has -- a redeploy while the page was open
 *   (#834) -- goes to the reload notice and shows nothing here;
 * - otherwise a returned refusal or a thrown fault becomes feedback.
 *
 * `result` is kept for a refusal too, so a caller can still read its `data`.
 */
export async function settleAction<T>(run: () => Promise<T>): Promise<{
  readonly result: T | undefined;
  readonly feedback: ActionFeedback | null;
}> {
  try {
    const result = await run();
    return { result, feedback: feedbackFromResult(result) };
  } catch (error) {
    rethrowNextControlFlow(error);
    if (reportDeploymentMismatch(error)) {
      return { result: undefined, feedback: null };
    }
    return { result: undefined, feedback: feedbackFromError(error) };
  }
}

/**
 * An error whose message was written FOR the person -- "Please select an agent
 * first" -- and may be shown as it is.
 *
 * The opt-in that makes showing a message safe (#1087): a caught error is only
 * shown with its own text when its thrower says so, because an unmarked one
 * can be anything, including a database message. Client code only; the server
 * returns an `ActionRefusal` instead.
 */
export class UserFacingError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'UserFacingError';
  }
}

/**
 * Rethrow Next.js's own signals -- a redirect, `notFound()`, `forbidden()`.
 *
 * They are control flow for Next.js to finish, not failures to show, and they
 * carry a `digest` just as a server fault does -- so anything that reads a
 * digest as "the server failed" must call this first, or a sign-in redirect
 * becomes an error toast and the navigation never happens.
 */
export function rethrowNextControlFlow(error: unknown): void {
  if (isRedirectError(error) || isHTTPAccessFallbackError(error)) throw error;
}
