// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { ACCOUNT, stub } from "./support/stub";

// The empty row of the data table (components/app/data-table.tsx), on the members table of the accounts stub.

test("a table with no matching row shows the empty row", async ({ page }) => {
  await stub(page);
  await page.goto(`/workspace/${ACCOUNT}/members`);
  await expect(page.getByText("Sam Maintainer")).toBeVisible();

  await page.getByPlaceholder("Search members").fill("nobody-has-this-name");
  await expect(page.getByRole("cell", { name: "No data available" }).first()).toBeVisible();
  await expect(page.getByText("Sam Maintainer")).toHaveCount(0);

  await page.getByPlaceholder("Search members").fill("");
  await expect(page.getByText("Sam Maintainer")).toBeVisible();
});
