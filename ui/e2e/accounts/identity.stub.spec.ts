// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";

import { ACCOUNT, stub } from "./support/stub";

test("account settings point to the Keycloak account console", async ({ page }) => {
  await stub(page);
  await page.goto("/workspace/" + ACCOUNT + "/settings/account");

  const manage = page.getByTestId("identity-idp-manage-link").first();
  await expect(manage).toBeVisible();
  await expect(manage).toHaveAttribute("href", /\/realms\/robotelos\/account/);

  const email = page.getByTestId("account-email-readonly");
  await expect(email).toHaveValue("alex@example.test");
});
