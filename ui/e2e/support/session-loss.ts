/**
 * #1301 — a page that bounced to sign-in is a lost session, not a missing element.
 *
 * Every spec after the auth setup reuses ONE stored session. When that session
 * dies mid-run, each later navigation lands on `/auth/sign-in`, and
 * `gotoAndWaitForPage` used to keep retrying its `ready` locator for 90 s before
 * reporting "element(s) not found" — three attempts per test, so job 401768190
 * spent 23 minutes failing six specs, none of which mentioned the login.
 *
 * Revocation from outside the run is the likely cause, not expiry: GoTrue's
 * tokens live an hour, and the app's sign-out (`supabase.auth.signOut()`) ends
 * EVERY session of that user by default. So anyone who signs in as the E2E user
 * and signs out again logs the pipeline out with them.
 *
 * No Playwright import, so `node --test` can exercise it directly.
 */

const SIGN_IN_PATH = '/auth/sign-in';

type SessionLossParams = {
  /** What the spec asked for — a path, or an absolute URL. */
  requestedUrl: string;
  /** Where the page actually is. */
  landedUrl: string;
  /** The spec's own expectation for the landed URL, if it has one. */
  urlPattern?: RegExp;
};

function pathOf(url: string): string {
  return new URL(url, 'http://e2e.invalid').pathname;
}

/**
 * `test` on a global or sticky pattern advances its `lastIndex`, so the next
 * call — the next `toPass` attempt, or Playwright's own `toHaveURL` with the
 * same object — would start mid-string (StabilityBot on !1084). A copy without
 * those flags answers the same every time and leaves the caller's untouched.
 */
function matchesWithoutState(pattern: RegExp, value: string): boolean {
  return new RegExp(pattern.source, pattern.flags.replace(/[gy]/g, '')).test(
    value,
  );
}

export function isSessionLossRedirect({
  requestedUrl,
  landedUrl,
  urlPattern,
}: SessionLossParams): boolean {
  if (pathOf(landedUrl) !== SIGN_IN_PATH) return false;
  // Asking for an auth page — sign-in, sign-up, password reset — and being
  // shown sign-in is that page working, not a lost session.
  if (pathOf(requestedUrl).startsWith('/auth/')) return false;
  // A spec that expects this redirect said so.
  if (urlPattern && matchesWithoutState(urlPattern, landedUrl)) return false;
  return true;
}

export function describeSessionLoss({
  requestedUrl,
  landedUrl,
}: Pick<SessionLossParams, 'requestedUrl' | 'landedUrl'>): string {
  return (
    `The E2E session is gone: ${requestedUrl} redirected to ${SIGN_IN_PATH} ` +
    `(landed on ${landedUrl}). Every later test sharing this stored session ` +
    'will fail the same way. Tokens live an hour, so this is usually a ' +
    'revocation: someone signed in as this user and signed out, and the ' +
    "app's sign-out ends all of the user's sessions (#1301)."
  );
}
