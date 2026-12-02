// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";

import { AccountPageObject } from "./account.po";
import { unique } from "../support/stack";

// Live stack: update personal profile name on /home/settings, against Keycloak and the Control API.

test("the signed-in user can update their profile name on home settings", async ({ page }) => {
  const account = new AccountPageObject(page);
  const name = `John Doe ${unique()}`;

  await page.goto("/home/settings");
  await expect(page.getByTestId("account-display-name")).toBeVisible();

  await account.updateName(name);

  await page.reload();
  await expect(page.getByTestId("account-display-name")).toHaveValue(name);
});