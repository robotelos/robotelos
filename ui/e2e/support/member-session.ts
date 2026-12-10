// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type BrowserContext, test as base } from "@playwright/test";

/**
 * The live test with one more fixture: `memberContext`, a browser context signed in as the second published local user
 * (sam@example.test), for tests of what a member without a permission may do. Sam signs in through the real login only when a
 * test asks for the fixture; the global setup signs in the owner alone. Signing in creates Sam's user row, which a test needs
 * before it gives Sam a role in an account. The fixture is test-scoped, so a spec that uses this `test` for all its tests keeps
 * them in one worker (a worker-scoped fixture would move them to another worker and run its beforeAll hooks again).
 */
export const test = base.extend<{ memberContext: BrowserContext }>({
  memberContext: async ({ browser, baseURL }, use) => {
    // An empty state: a context of the test runner otherwise inherits the project's storageState, the owner's session.
    const context = await browser.newContext({ baseURL, storageState: { cookies: [], origins: [] } });
    try {
      const page = await context.newPage();
      await page.goto("/");
      await page.getByRole("link", { name: /Continue with your identity provider/ }).click();
      await page.locator("#username").fill("sam@example.test");
      await page.locator("#password").fill(process.env.PLAYWRIGHT_SAM_PASSWORD ?? "RobotelosLocal-Sam1!");
      await page.locator("#kc-login").click();
      await page.waitForURL(/\/workspace\/[^/]+\//);
      await page.close();
      await use(context);
    } finally {
      await context.close();
    }
  },
});
