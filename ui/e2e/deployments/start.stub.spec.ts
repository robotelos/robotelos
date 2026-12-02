// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { ACCOUNT, stub } from "./support/stub";
import { useStubApi } from "../support/stub";

// The start page leads a signed-in person to /home, the list of their projects; the older page is only for people who are not in yet.

test("a signed-in person who opens the start page lands on their projects", async ({ page }, testInfo) => {
  // The start page sends a signed-in person to /home, the list of their projects, which the server fills from the stand-in API.
  await useStubApi(page, testInfo);
  await stub(page);
  await page.goto("/");
  await expect(page).toHaveURL(/[/]home$/);
  await expect(page.getByRole("main").getByText("Northwind").first()).toBeVisible();
});

test("a person who is not signed in is sent to the sign-in page", async ({ page }) => {
  await stub(page, { signedOut: true });
  await page.goto("/");
  await expect(page).toHaveURL(/\/auth\/sign-in$/);
  await expect(page.getByRole("link", { name: /Go on with your identity provider/ })).toHaveAttribute("href", "/auth/login");
  await expect(page.getByRole("link", { name: "Distribution" })).toHaveCount(0);
});
