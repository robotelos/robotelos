// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";

// The version the UI was built for (lib/version.ts, issue #660). The image sets NEXT_PUBLIC_ROBOTELOS_VERSION from its
// VERSION build argument before `next build`; playwright.config.ts sets the same variable for the dev server to this value,
// which no default ("dev") and no package.json version ("0.1.0") can produce by accident.
const VERSION = "0.0.0-e2e.660";

test("the root document names the version the UI was built for", async ({ page }) => {
  await page.route("**/api/v1/**", (route) => route.fulfill({ status: 401, body: "{}" }));
  await page.goto("/version-check");

  await expect(page.locator('meta[name="robotelos-version"]')).toHaveAttribute("content", VERSION);
});

test("the footer of the sign-in page shows the same version", async ({ page }) => {
  await page.route("**/api/v1/**", (route) => route.fulfill({ status: 401, body: "{}" }));
  await page.goto("/version-check");

  await expect(page.locator("footer").getByTestId("robotelos-version")).toHaveText(`Version ${VERSION}`);
});
