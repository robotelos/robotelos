// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test, type Page } from "@playwright/test";

// Live checks of the platform admin area against the Go control plane. A platform administrator is a configured user
// (ROBOTELOS_PLATFORM_ADMINS); everybody else gets a 404 in place. The home shows the two counts the control plane
// has: users and team accounts.

const ADMIN_ONLY_PATHS = ["/admin", "/admin/voice-catalog"];

async function signInThroughKeycloak(page: Page, user: string, password: string) {
  await page.goto("/");
  await page.getByRole("link", { name: /Continue with your identity provider/ }).click();
  await page.locator("#username").fill(user);
  await page.locator("#password").fill(password);
  await page.locator("#kc-login").click();
  await page.waitForURL(/\/workspace\//);
}

test.describe("admin access", () => {
  // Sam exists in the local realm and signs in like anyone, but is not a platform administrator.
  test.use({ storageState: { cookies: [], origins: [] } });

  test("answers 404 for a user who is not a platform administrator", async ({ page }) => {
    const password = process.env.PLAYWRIGHT_SAM_PASSWORD ?? "RobotelosLocal-Sam1!";
    await signInThroughKeycloak(page, "sam@example.test", password);

    for (const route of ADMIN_ONLY_PATHS) {
      const reply = await page.goto(route);
      expect(reply?.status(), route + " must be hidden from a non-admin").toBe(404);
    }
  });
});

test.describe("admin home", () => {
  test.describe.configure({ mode: "serial" });

  test("shows both stat cards with whole numbers", async ({ page }) => {
    await page.goto("/admin", { waitUntil: "load" });

    // A non-admin would get a 404 here, so check the URL first to fail with a clear message.
    await expect(page).toHaveURL(/\/admin\/?(\?.*)?$/);

    // Server rendering on a slow runner can take a while for the first paint.
    await expect(page.locator('[data-test="admin-dashboard"]')).toBeVisible({ timeout: 60_000 });

    const cards: Array<[string, string]> = [
      ["admin-dashboard-stat-users", "Users"],
      ["admin-dashboard-stat-team-accounts", "Team Accounts"],
    ];
    for (const [id, heading] of cards) {
      const card = page.locator('[data-test="' + id + '"]');
      await expect(card).toBeVisible();
      await expect(card).toContainText(heading);
    }

    const figures = await page.locator(".text-3xl.font-bold").allTextContents();
    expect(figures).toHaveLength(2);
    for (const figure of figures) {
      expect(Number.isInteger(Number(figure))).toBe(true);
    }
  });
});
