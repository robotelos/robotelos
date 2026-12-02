// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { ACCOUNT, fleetBoard, stub } from "./support/stub";

// The board keeps its filter in the address, and the plan dates the steps that follow the clock.


test("the board keeps its filter in the address, and a link opens with it", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments?filter=degraded&view=table`);
  await expect(page.getByRole("button", { name: "Degraded", exact: true }).first()).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("button", { name: "Table", exact: true })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("row", { name: /billing/ })).toBeVisible();
  await expect(page.getByRole("row", { name: /triage/ })).toHaveCount(0);

  await page.getByRole("button", { name: "Show all" }).or(page.getByRole("button", { name: "All", exact: true })).first().click();
  await page.getByRole("searchbox", { name: "Search agents" }).fill("sup");
  await expect(page).toHaveURL(/\?q=sup&view=table$/);
  await page.reload();
  await expect(page.getByRole("searchbox", { name: "Search agents" })).toHaveValue("sup");
});

test("the plan dates the steps that follow the clock and gives exact times behind relative ones", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments/a-support/dev`);
  const steps = page.getByRole("list", { name: "Canary steps" });
  await expect(steps).toBeVisible();
  // Step 2 of 3 runs, so only the third has a start, and the clock gives it ("then you decide" ends the plan).
  await expect(steps.getByRole("listitem").nth(2)).toContainText(/Starts about \d/);
  await expect(steps.getByRole("listitem").nth(0)).not.toContainText("Starts about");
  await expect(page.locator("time[datetime]").last()).toHaveAttribute("title", /\d/);
});
