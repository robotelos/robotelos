// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { ACCOUNT, useStubApi } from "../support/stub";

// The usage page at /workspace/<account>/usage on the stand-in Control API: a workspace whose role has usage.read sees the
// entry and the figures; one without the permission has no entry in the menu.

const PERSONAL = "11111111-1111-4111-8111-111111111111"; // the stand-in gives this account no permissions

test("a role with usage.read sees the entry, and the page shows used, left and the allowance", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await page.goto(`/workspace/${ACCOUNT}/members`);
  await page.getByRole("link", { name: "Usage" }).first().click();

  await expect(page).toHaveURL(`/workspace/${ACCOUNT}/usage`);
  await expect(page.getByRole("heading", { name: "Usage", level: 1 })).toBeVisible();
  await expect(page.getByText("Allowance: 2,000 credits per month")).toBeVisible();
  await expect(page.getByTestId("usage-used")).toHaveText("500");
  await expect(page.getByTestId("usage-left")).toHaveText("1,500");
  await expect(page.getByTestId("usage-bar")).toHaveAttribute("aria-valuenow", "25");
  await expect(page.getByTestId("usage-renews")).toHaveText("Renews on Jan 4, 2027");
  // The two testing classes are one row, largest first.
  const rows = page.getByTestId("usage-breakdown-row");
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(0)).toContainText("Live");
  await expect(rows.nth(0)).toContainText("300");
  await expect(rows.nth(1)).toContainText("Testing");
  await expect(rows.nth(1)).toContainText("200");
  // Where the credits ran: by environment (with the unreported ones named) and by fleet, largest first.
  const byEnv = page.getByTestId("usage-by-environment-row");
  await expect(byEnv).toHaveCount(3);
  await expect(byEnv.nth(0)).toContainText("prod");
  await expect(byEnv.nth(0)).toContainText("400");
  await expect(byEnv.nth(2)).toContainText("Not reported");
  const byFleet = page.getByTestId("usage-by-fleet-row");
  await expect(byFleet).toHaveCount(2);
  await expect(byFleet.nth(0)).toContainText("prod-eu");
  // Voice calls are minutes of their own, not credits.
  await expect(page.getByTestId("usage-voice")).toContainText("12.5 minutes");
});

test("a role without usage.read has no Usage entry in the menu", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await page.goto(`/workspace/${PERSONAL}/members`);
  await expect(page.getByRole("link", { name: "Members" }).first()).toBeVisible();
  await expect(page.getByRole("link", { name: "Usage" })).toHaveCount(0);
});

test("an owner sets, changes and clears a member budget, and a member over the budget is marked used up", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await page.goto(`/workspace/${ACCOUNT}/usage`);
  const card = page.getByTestId("usage-budgets");
  await expect(card).toBeVisible();
  await expect(page.getByTestId("usage-budgets-empty")).toBeVisible();

  // Ada has used 300 credits, so a budget of 100 is used up at once.
  await page.getByTestId("usage-budget-member").selectOption({ label: "Ada" });
  await page.getByTestId("usage-budget-credits").fill("100");
  await page.getByTestId("usage-budget-save").click();
  const row = page.getByTestId("usage-budget-row");
  await expect(row).toHaveCount(1);
  await expect(row).toContainText("Ada");
  await expect(page.getByTestId("usage-budget-exhausted")).toBeVisible();

  // Changing it names the version that was read.
  await row.getByTestId("usage-budget-edit").click();
  await page.getByTestId("usage-budget-credits").fill("1000");
  await page.getByTestId("usage-budget-save").click();
  await expect(row).toContainText("1,000");
  await expect(page.getByTestId("usage-budget-exhausted")).toHaveCount(0);
  await expect(page.getByTestId("usage-budget-error")).toHaveCount(0);

  await row.getByTestId("usage-budget-clear").click();
  await expect(page.getByTestId("usage-budgets-empty")).toBeVisible();
});

test("a budget below zero cannot be submitted", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await page.goto(`/workspace/${ACCOUNT}/usage`);
  await page.getByTestId("usage-budget-member").selectOption({ label: "Grace" });
  await page.getByTestId("usage-budget-credits").fill("-5");
  await expect(page.getByTestId("usage-budget-save")).toBeDisabled();
  await page.getByTestId("usage-budget-credits").fill("0");
  await expect(page.getByTestId("usage-budget-save")).toBeEnabled();
});
