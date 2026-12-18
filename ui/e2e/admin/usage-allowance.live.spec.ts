// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";

import { waitForHydration } from "../support/navigation";
import { controlApi, sql } from "../support/stack";

// An allowance saved while the meter is down (robotelos/robotelos#764, criterion 7), on the real stack: scripts/ui-e2e.ps1 points
// the control plane at a meter address that refuses connections, so the usage service exists and every meter call fails. The save
// stands, the page says it waits for the meter, and the row holds the new amount with no claim left.

test("an allowance saved while the meter is down is kept and shown as waiting for the meter", async ({ page, request, baseURL }) => {
  test.setTimeout(90_000);
  // An account of its own, set up in the meter as far as the database knows: the usage role is not running here.
  const id = await controlApi(request, baseURL!).freshProject("usage-allowance");
  sql(`INSERT INTO usage_customers (account_id, customer_key, state) VALUES ('${id}', 'e2e-${id}', 'ready')`);

  await page.goto(`/admin/accounts/${id}`);
  const card = page.getByTestId("admin-usage-allowance");
  await expect(card).toContainText("Unlimited", { timeout: 60_000 });
  const save = page.getByTestId("admin-usage-save");
  await waitForHydration(save);
  await page.getByTestId("admin-usage-credits").fill("5000");
  await save.click();
  // Windows refuses a connection only after its retries: allow for them.
  await expect(page.getByTestId("admin-usage-meter-state")).toHaveText("Waiting for the meter", { timeout: 15_000 });

  await page.reload();
  await expect(page.getByTestId("admin-usage-credits")).toHaveValue("5000", { timeout: 30_000 });
  await expect(page.getByTestId("admin-usage-meter-state")).toHaveText("Waiting for the meter");

  // Saved, not applied, an attempt recorded with its error, and no claim held.
  expect(
    sql(`SELECT credits || '/' || version || '/' || (applied_seq = apply_seq) || '/' || (claim_token IS NULL) || '/' || (last_error <> '')
         FROM usage_allowances WHERE account_id = '${id}'`),
  ).toBe("5000/1/false/true/true");
});
