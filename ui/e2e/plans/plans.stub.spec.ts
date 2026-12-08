// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { hydrated, useStubApi } from "../support/stub";

// The plan catalog at /admin/plans on the stand-in Control API. The stand-in follows the service's lifecycle: a new plan is a
// draft, publishing makes it active and archives the version before it, and a new version is refused while a draft is open.

test("an administrator creates a plan as a draft, publishes it, and starts a new version", async ({ page }, testInfo) => {
  const api = await useStubApi(page, testInfo);
  await page.goto("/admin/plans");
  await expect(page.getByRole("heading", { name: "Plans", level: 1 })).toBeVisible();
  await expect(page.getByTestId("plan-row-starter-1")).toContainText("active");

  const create = page.getByTestId("plan-new");
  await hydrated(create);
  await create.click();
  // Nothing can be saved until the plan is valid, and there is no default currency.
  await expect(page.getByTestId("plan-save")).toBeDisabled();
  await page.getByTestId("plan-key").fill("pro");
  await page.getByTestId("plan-name").fill("Pro");
  await page.getByTestId("plan-currency").fill("eur");
  await expect(page.getByTestId("plan-currency")).toHaveValue("EUR");
  await page.getByTestId("plan-baseFee").fill("49");
  await page.getByTestId("plan-includedCredits").fill("100000");
  await page.getByTestId("plan-creditPrice").fill("0.0002");
  await expect(page.getByTestId("plan-save")).toBeEnabled();
  await page.getByTestId("plan-save").click();

  const draft = page.getByTestId("plan-row-pro-1");
  await expect(draft).toContainText("draft");
  await expect(draft).toContainText("100,000");
  await expect(draft).toContainText("€49.00");
  await expect(draft).toContainText("€0.0002 per credit");

  await page.getByTestId("plan-publish-pro-1").click();
  await expect(draft).toContainText("active");
  await expect(page.getByTestId("plan-publish-pro-1")).toHaveCount(0);

  await page.getByTestId("plan-newversion-pro").click();
  await expect(page.getByTestId("plan-row-pro-2")).toContainText("draft");
  // A draft is open: there is no second new version, and the draft can be published.
  await expect(page.getByTestId("plan-newversion-pro")).toHaveCount(0);
  await page.getByTestId("plan-publish-pro-2").click();
  await expect(page.getByTestId("plan-row-pro-1")).toContainText("archived");
  await expect(page.getByTestId("plan-row-pro-2")).toContainText("active");

  expect(await api.writes()).toEqual([
    "POST /api/v1/admin/plans",
    "POST /api/v1/admin/plans/pro/publish",
    "POST /api/v1/admin/plans/pro/versions",
    "POST /api/v1/admin/plans/pro/publish",
  ]);
});

test("a refusal of the service is shown as it comes and nothing changes", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await page.goto("/admin/plans");
  const create = page.getByTestId("plan-new");
  await hydrated(create);
  await create.click();
  await page.getByTestId("plan-key").fill("starter"); // exists in the stand-in
  await page.getByTestId("plan-name").fill("Again");
  await page.getByTestId("plan-currency").fill("EUR");
  await page.getByTestId("plan-save").click();
  await expect(page.getByText("a plan starter exists")).toBeVisible();
  await expect(page.getByTestId("plan-row-starter-2")).toHaveCount(0);
});

test("a form with a bad price names the field and does not call the service", async ({ page }, testInfo) => {
  const api = await useStubApi(page, testInfo);
  await page.goto("/admin/plans");
  const create = page.getByTestId("plan-new");
  await hydrated(create);
  await create.click();
  await page.getByTestId("plan-key").fill("pro");
  await page.getByTestId("plan-name").fill("Pro");
  await page.getByTestId("plan-currency").fill("EUR");
  await page.getByTestId("plan-baseFee").fill("forty nine");
  await expect(page.getByText("A decimal number of zero or more, such as 49 or 49.90.")).toBeVisible();
  await expect(page.getByTestId("plan-save")).toBeDisabled();
  expect(await api.writes()).toEqual([]);
});
