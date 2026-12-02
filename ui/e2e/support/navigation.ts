import { type Locator, type Page, expect } from '@playwright/test';

import { attachBrowserDiagnostics } from './browser-diagnostics';
import { describeSessionLoss, isSessionLossRedirect } from './session-loss';

export const E2E_NAVIGATION_TIMEOUT = 30_000;
const E2E_RETRY_TIMEOUT = 90_000;

export async function gotoAndWaitForPage(params: {
  page: Page;
  url: string;
  urlPattern?: RegExp;
  ready?: Locator;
  waitUntil?: 'load' | 'domcontentloaded' | 'networkidle' | 'commit';
}) {
  const {
    page,
    url,
    urlPattern,
    ready,
    waitUntil = 'domcontentloaded',
  } = params;

  /*
   * Attached HERE rather than in each spec, because this is the one call every
   * page-driving spec already makes, and it runs before the first navigation —
   * so a console error emitted during the very first render is captured. It is
   * idempotent per page. See browser-diagnostics.ts for what #885 cost without
   * it.
   */
  attachBrowserDiagnostics(page);

  // Set inside the retry, thrown after it: `toPass` retries every error, so a
  // throw in there would still wait the full 90 s (#1301).
  let sessionLoss: string | undefined;

  await expect(async () => {
    await page.goto(url, {
      waitUntil,
      timeout: E2E_NAVIGATION_TIMEOUT,
    });

    const landedUrl = page.url();
    if (isSessionLossRedirect({ requestedUrl: url, landedUrl, urlPattern })) {
      sessionLoss = describeSessionLoss({ requestedUrl: url, landedUrl });
      return;
    }

    if (urlPattern) {
      await expect(page).toHaveURL(urlPattern, {
        timeout: E2E_NAVIGATION_TIMEOUT,
      });
    }

    if (ready) {
      /*
       * `.first()`, because this runs DURING a navigation.
       *
       * A `ready` locator matching two elements aborts the whole assertion with
       * a strict-mode violation, and the App Router briefly renders two trees
       * during a soft navigation — so a readiness check can fail on a page that
       * is perfectly fine a tick later. Seen on `agent-deploy-control`, where
       * the settled DOM contains exactly one and the retry's screenshot proved
       * it; the test reported "resolved to 2 elements" and read as a duplicate
       * component.
       *
       * `ready` answers "has this page arrived", which the first match settles.
       * A spec that cares whether something is unique must assert that itself,
       * after the navigation, where a second copy is a real finding rather than
       * a frame of transition.
       */
      await expect(ready.first()).toBeVisible({
        timeout: E2E_NAVIGATION_TIMEOUT,
      });
    }
  }).toPass({
    timeout: E2E_RETRY_TIMEOUT,
    intervals: [500, 1_000, 2_000, 5_000],
  });

  if (sessionLoss) throw new Error(sessionLoss);

  await page
    .waitForLoadState('networkidle', {
      timeout: 5_000,
    })
    .catch(() => undefined);
}

export async function eventually(assertion: () => Promise<void>) {
  await expect(assertion).toPass({
    timeout: 60_000,
    intervals: [1_000, 2_000, 5_000],
  });
}

/**
 * Resolves once React has attached to the element: it marks every DOM node it hydrated with a
 * `__reactProps$…` key. A controlled field filled before that point is reset by hydration, and a
 * click before it opens nothing, so a spec that drives a client form waits here first.
 */
export async function waitForHydration(locator: Locator) {
  await expect
    .poll(
      () =>
        locator
          .first()
          .evaluate((el) =>
            Object.keys(el).some((key) => key.startsWith('__reactProps$')),
          ),
      { timeout: E2E_NAVIGATION_TIMEOUT, intervals: [200, 500, 1_000] },
    )
    .toBe(true);
}
