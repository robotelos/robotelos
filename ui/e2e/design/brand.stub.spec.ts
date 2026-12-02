// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";

import { ACCOUNT, fleetBoard, stub } from "../deployments/support/stub";

test("management shell exposes Robotelos violet CSS tokens (not cyan)", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  await expect(page.getByRole("article", { name: "billing" })).toBeVisible();

  const primary = await page.evaluate(() =>
    getComputedStyle(document.documentElement).getPropertyValue("--primary").trim().toLowerCase(),
  );
  expect(primary.length).toBeGreaterThan(0);
  expect(primary).not.toContain("cyan");
  expect(primary).toMatch(/6558|a5b4/);

  const sidebarBg = await page.evaluate(() =>
    getComputedStyle(document.documentElement).getPropertyValue("--sidebar-background").trim().toLowerCase(),
  );
  expect(sidebarBg).toMatch(/0b1020|11 16 32/);
});

test("sidebar wordmark is the Robotelos logo image", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  const wordmark = page.locator('[data-sidebar="header"] a').first();
  await expect(wordmark).toBeVisible();
  // The wordmark is a pair of SVG images (light and dark theme), named by their alt text.
  await expect(wordmark.getByRole("img", { name: "robotelos" })).toBeVisible();
  const sources = await wordmark.locator("img").evaluateAll((images) => images.map((image) => image.getAttribute("src")));
  expect(sources).toContain("/brand/logo-wordmark-dark.svg");
});
