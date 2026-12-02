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

test("the sidebar shows the robotelos wordmark and it leads to the workspace home", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  const wordmark = page.locator('[data-sidebar="header"] a').first();
  await expect(wordmark).toBeVisible();
  await expect(wordmark.getByRole("img", { name: "robotelos" })).toBeVisible();
  await expect(wordmark).toHaveAttribute("href", `/workspace/${ACCOUNT}/agents`);
});
