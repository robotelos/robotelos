// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { ACCOUNT, hydrated, useStubApi } from "../support/stub";

// The plan page at /workspace/<account>/billing on the stand-in Control API. The stand-in follows the service's rules: a change at the
// end of the period is scheduled and blocks another, a plan in another currency cannot be chosen, and a change that names a subscription
// that has moved is refused.

test("an owner subscribes, sees what an upgrade changes, and moves at the end of the period", async ({ page }, testInfo) => {
  const api = await useStubApi(page, testInfo);
  await page.goto(`/workspace/${ACCOUNT}/members`);
  await page.getByRole("link", { name: "Plan" }).first().click();
  await expect(page).toHaveURL(`/workspace/${ACCOUNT}/billing`);
  await expect(page.getByRole("heading", { name: "Plan", level: 1 })).toBeVisible();
  await expect(page.getByTestId("billing-current-name")).toHaveText("This workspace is not on a plan.");

  const free = page.locator('[data-test="billing-option"][data-plan="free"]');
  await hydrated(free.getByTestId("billing-choose"));
  await free.getByTestId("billing-choose").click();
  await expect(page.getByTestId("billing-timing")).toHaveCount(0); // subscribing has no timing
  await page.getByTestId("billing-confirm").click();
  await expect(page.getByTestId("billing-current-name")).toHaveText("Free (version 1)");
  await expect(page.getByTestId("billing-current-fee")).toHaveText("€0.00 per month");

  // The preview names the fee and the credits that change, before anything is sent.
  const team = page.locator('[data-test="billing-option"][data-plan="team"]');
  await expect(team).toHaveAttribute("data-kind", "upgrade");
  await team.getByTestId("billing-choose").click();
  await expect(page.getByTestId("billing-preview-fee")).toHaveText("+€49.90");
  await expect(page.getByTestId("billing-preview-credits")).toHaveText("+99,000");
  await page.getByTestId("billing-when-period_end").check();
  await page.getByTestId("billing-confirm").click();

  await expect(page.getByTestId("billing-pending")).toContainText("A change to Team takes effect on Jan 5, 2027.");
  await expect(page.getByTestId("billing-ends")).toContainText("Jan 5, 2027");
  // While a change is scheduled nothing else can be chosen, and the plan cannot be cancelled.
  await expect(page.getByTestId("billing-choose").first()).toBeDisabled();
  await expect(page.getByTestId("billing-cancel")).toHaveCount(0);
  expect(await api.writes()).toContain(`POST /api/v1/accounts/${ACCOUNT}/billing/subscription/change`);
});

test("a plan in another currency is shown with its reason and cannot be chosen", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await page.goto(`/workspace/${ACCOUNT}/billing`);
  const free = page.locator('[data-test="billing-option"][data-plan="free"]');
  await hydrated(free.getByTestId("billing-choose"));
  await free.getByTestId("billing-choose").click();
  await page.getByTestId("billing-confirm").click();
  await expect(page.getByTestId("billing-current-name")).toHaveText("Free (version 1)");
  const usd = page.locator('[data-test="billing-option"][data-plan="dollar"]');
  await expect(usd.getByTestId("billing-reason")).toContainText("billed in USD");
  await expect(usd.getByTestId("billing-choose")).toBeDisabled();
});

test("cancelling now leaves the workspace without a plan", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await page.goto(`/workspace/${ACCOUNT}/billing`);
  const free = page.locator('[data-test="billing-option"][data-plan="free"]');
  await hydrated(free.getByTestId("billing-choose"));
  await free.getByTestId("billing-choose").click();
  await page.getByTestId("billing-confirm").click();
  await expect(page.getByTestId("billing-cancel")).toBeVisible();
  await page.getByTestId("billing-cancel").click();
  await page.getByTestId("billing-when-now").check();
  await page.getByTestId("billing-confirm").click();
  await expect(page.getByTestId("billing-current-name")).toHaveText("This workspace is not on a plan.");
});

test("a role without billing.read has no Plan entry in the menu", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await page.goto("/workspace/11111111-1111-4111-8111-111111111111/members");
  await expect(page.getByRole("link", { name: "Members" }).first()).toBeVisible();
  await expect(page.getByRole("link", { name: "Plan" })).toHaveCount(0);
});

test("the invoices card shows the bill preview as not final, then the past invoices", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await page.goto(`/workspace/${ACCOUNT}/billing`);
  const rows = page.getByTestId("invoice-row");
  await expect(rows).toHaveCount(2);
  await expect(rows.first()).toHaveAttribute("data-preview", "true");
  await expect(rows.first()).toContainText("Current period");
  await expect(rows.first()).toContainText("€61.50");
  await expect(page.getByTestId("invoice-preview-note")).toContainText("not final");
  await expect(page.getByTestId("invoice-line")).toHaveCount(2);
  await expect(rows.nth(1)).toContainText("INV-0001");
  await expect(rows.nth(1)).toHaveAttribute("data-tone", "ok");
});

test("the cost file of a month is downloaded as FOCUS CSV, and a month without invoices downloads nothing", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await page.goto(`/workspace/${ACCOUNT}/billing`);
  const period = page.getByTestId("focus-period");
  const download = page.getByTestId("focus-download");

  await period.fill("2026-11");
  const [file] = await Promise.all([page.waitForEvent("download"), download.click()]);
  expect(file.suggestedFilename()).toBe("robotelos-focus-2026-11.csv");
  const body = await (await import("node:fs/promises")).readFile((await file.path())!, "utf8");
  expect(body.split("\n")[0]).toBe("BilledCost,BillingAccountId,BillingCurrency,ChargeCategory");
  expect(body).toContain("49.9,");

  // A month without billed invoices says so and downloads nothing.
  await period.fill("2026-10");
  await download.click();
  await expect(page.getByTestId("focus-empty")).toContainText("No billed invoices");

  // A refusal of the service is shown as it comes.
  await period.fill("2026-09");
  await download.click();
  await expect(page.getByTestId("focus-error")).toContainText("no billing app is configured");
});

test("a month that is not complete cannot be requested", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await page.goto(`/workspace/${ACCOUNT}/billing`);
  await page.getByTestId("focus-period").fill("");
  await expect(page.getByTestId("focus-download")).toBeDisabled();
});
