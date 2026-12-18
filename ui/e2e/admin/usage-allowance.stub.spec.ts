// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { ACCOUNT, hydrated, useStubApi } from "../support/stub";

// The usage allowance card on /admin/accounts/<id> on the stand-in Control API, which follows the service: version 0 creates,
// a later change names the version it read, and a suspension needs a reason.

test("an administrator sets, lowers and suspends the allowance of an account", async ({ page }, testInfo) => {
  const api = await useStubApi(page, testInfo);
  await page.goto(`/admin/accounts/${ACCOUNT}`);
  const card = page.getByTestId("admin-usage-allowance");
  await expect(card).toContainText("Unlimited");

  const save = page.getByTestId("admin-usage-save");
  await hydrated(save);
  await expect(save).toBeDisabled();
  await page.getByTestId("admin-usage-credits").fill("2.5");
  await expect(save).toBeDisabled(); // whole credits only
  await page.getByTestId("admin-usage-credits").fill("5000");
  await save.click();
  await expect(card).not.toContainText("Unlimited");
  await expect(page.getByTestId("admin-usage-credits")).toHaveValue("5000");
  await expect(page.getByTestId("admin-usage-meter-state")).toHaveCount(0); // the meter holds it: nothing to say

  // A lower amount names the version that was read, which is 1 now.
  await page.getByTestId("admin-usage-credits").fill("0");
  await expect(save).toBeEnabled(); // zero is an allowance of zero, not an error
  await save.click();
  await expect(page.getByText("The allowance was saved.").first()).toBeVisible();

  await expect(page.getByTestId("admin-usage-suspend")).toBeDisabled(); // a reason is required
  await page.getByTestId("admin-usage-reason").fill("unpaid");
  await page.getByTestId("admin-usage-suspend").click();
  await expect(card).toContainText("Suspended");
  await expect(card).toContainText("Reason: unpaid");
  await page.getByTestId("admin-usage-resume").click();
  await expect(card).not.toContainText("Suspended");

  expect(await api.writes()).toEqual([
    `PUT /api/v1/admin/accounts/${ACCOUNT}/usage-allowance`,
    `PUT /api/v1/admin/accounts/${ACCOUNT}/usage-allowance`,
    `PUT /api/v1/admin/accounts/${ACCOUNT}/usage-allowance/suspension`,
    `PUT /api/v1/admin/accounts/${ACCOUNT}/usage-allowance/suspension`,
  ]);
});

test("an allowance saved while the meter does not answer is saved and shown as waiting for the meter", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await page.goto(`/admin/accounts/${ACCOUNT}`);
  const save = page.getByTestId("admin-usage-save");
  await hydrated(save);
  // The stand-in meter does not answer for more than a million credits.
  await page.getByTestId("admin-usage-credits").fill("2000000");
  await save.click();
  await expect(page.getByText("The allowance was saved.").first()).toBeVisible();
  await expect(page.getByTestId("admin-usage-meter-state")).toHaveText("Waiting for the meter");
  await expect(page.getByTestId("admin-usage-credits")).toHaveValue("2000000");
});
