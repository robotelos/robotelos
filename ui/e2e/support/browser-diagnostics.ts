import type { Page } from '@playwright/test';

/**
 * Forward the BROWSER's own errors into the test output (tracker issue of the old repository).
 *
 * WHY THIS EXISTS. #885 was a CORS fault: every read a page made from the
 * browser was blocked, and the app said so out loud —
 * `console.error('Failed to load personas:', error)` — with the real reason
 * attached. Playwright threw that away. The suite reported
 * "waiting for getByRole('option', …)" after 300 seconds, and finding the cause
 * took a CloudWatch trawl and a preflight probe by hand, because:
 *
 *   - the error is client-side, so it never reaches the server's logs;
 *   - a blocked request is never sent, so it is in no access log either;
 *   - no trace was captured (see the note in the staging project config), so
 *     the one artifact that carries console output was absent.
 *
 * Nothing about that is specific to CORS. Any client-side failure — a rejected
 * promise, a hydration error, a 500 from a route handler a hook called — lands
 * in the browser console and nowhere else, so a suite that discards it can only
 * ever report the symptom it eventually trips over.
 *
 * ONLY ERRORS, AND ONLY ONCE. `console.log` from a dev build is noise that
 * would bury the one line that matters, so `warning` and `error` alone are
 * forwarded. `attach` is idempotent per page: it is called from
 * `gotoAndWaitForPage`, which a spec may call a dozen times, and listeners
 * added a dozen times print a dozen copies.
 */
const attached = new WeakSet<Page>();

export function redactBrowserDiagnosticUrl(value: string): string {
  const queryStart = value.indexOf('?');
  const fragmentStart = value.indexOf('#');
  const pathEnd = [queryStart, fragmentStart]
    .filter((index) => index >= 0)
    .sort((left, right) => left - right)[0];
  if (pathEnd === undefined) return value;

  const path = value.slice(0, pathEnd);
  const hasQuery =
    queryStart >= 0 && (fragmentStart < 0 || queryStart < fragmentStart);
  return `${path}${hasQuery ? '?[query redacted]' : ''}${
    fragmentStart >= 0 ? '#[fragment redacted]' : ''
  }`;
}

export function redactBrowserDiagnosticText(value: string): string {
  return value.replace(/https?:\/\/[^\s'"<>]+/g, (candidate) => {
    const punctuation = candidate.match(/[),.;]+$/)?.[0] ?? '';
    const url = punctuation
      ? candidate.slice(0, -punctuation.length)
      : candidate;

    return `${redactBrowserDiagnosticUrl(url)}${punctuation}`;
  });
}

export function attachBrowserDiagnostics(page: Page): void {
  if (attached.has(page)) return;
  attached.add(page);

  page.on('console', (message) => {
    const type = message.type();
    if (type !== 'error' && type !== 'warning') return;
    console.log(
      `[browser:${type}] ${redactBrowserDiagnosticText(message.text())}`,
    );
  });

  /*
   * An uncaught exception or unhandled rejection in the page. Distinct from a
   * console error: React swallows some of these into an error boundary that
   * renders a friendly message and logs nothing, which is exactly the shape
   * that reads as "the feature is missing".
   */
  page.on('pageerror', (error) => {
    console.log(
      `[browser:pageerror] ${redactBrowserDiagnosticText(error.message)}`,
    );
  });

  /*
   * A request the browser could not complete at all — the CORS signature, and
   * the one failure with no status code and no response to inspect. Chromium
   * reports these with a `failure().errorText` such as `net::ERR_FAILED`, which
   * is thin, so the URL is what carries the information: seeing every
   * `/rest/v1/*` call fail while the page renders is the whole diagnosis.
   */
  page.on('requestfailed', (request) => {
    const reason = request.failure()?.errorText;
    if (!isReportableRequestFailure(reason)) return;
    console.log(
      `[browser:requestfailed] ${reason ?? 'unknown'} ${redactBrowserDiagnosticUrl(request.url())}`,
    );
  });

  /*
   * A response the server answered with an error (#1240). The browser logs
   * these as "the server responded with a status of 502 ()" and nothing more --
   * no address, so fifteen of them at the start of a run could not be traced to
   * a service. `requestfailed` does not fire for them: a 5xx is a response.
   */
  page.on('response', (response) => {
    const status = response.status();
    if (!isReportableResponseStatus(status)) return;
    console.log(
      formatServerErrorResponse(
        status,
        response.request().method(),
        response.url(),
      ),
    );
  });
}

/**
 * Whether a response is a server error worth its own line (#1240).
 *
 * From 500 up only. A 4xx is an answer the page is expected to handle -- a
 * permission test asks for one on purpose -- and the console line already says
 * it happened.
 */
export function isReportableResponseStatus(status: number): boolean {
  return status >= 500;
}

/** `[browser:response] 502 GET <url>`, with the query and fragment redacted. */
export function formatServerErrorResponse(
  status: number,
  method: string,
  url: string,
): string {
  return `[browser:response] ${status} ${method} ${redactBrowserDiagnosticUrl(url)}`;
}

/**
 * Whether a failed request is worth a log line (#1174).
 *
 * `net::ERR_ABORTED` is a request the page or the browser cancelled on purpose,
 * not one that failed. Next.js prefetches every `<Link>` in view and the next
 * navigation cancels the lot, and a `goto` cancels the one before it. Printing
 * those buried everything else: 16,487 of the 16,490 `requestfailed` lines in
 * the staging functional job of 2026-10-02 were this code. A blocked request
 * -- the CORS case this listener exists for -- reports `net::ERR_FAILED`, so it
 * still prints, as does every other reason and a failure with none.
 */
export function isReportableRequestFailure(
  errorText: string | undefined,
): boolean {
  return errorText !== 'net::ERR_ABORTED';
}
