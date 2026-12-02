// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { ACCOUNT, stub } from "./support/stub";

// The start page leads a signed-in person into the workspace frame; the older page is only for people who are not in yet.

test("a signed-in person who opens the start page lands on the Deployments board of their account", async ({ page }) => {
  await stub(page);
  await page.goto("/");
  await expect(page).toHaveURL(new RegExp(`/workspace/${ACCOUNT}/deployments$`));
  await expect(page.getByRole("heading", { name: "Deployments", level: 1 })).toBeVisible();
  await expect(page.getByRole("link", { name: "Deployments" }).first()).toBeVisible();
});

test("a person who is not signed in is sent to the sign-in page", async ({ page }) => {
  await stub(page, { signedOut: true });
  await page.goto("/");
  await expect(page).toHaveURL(/\/auth\/sign-in$/);
  await expect(page.getByRole("link", { name: /Continue with your identity provider/ })).toHaveAttribute("href", "/auth/login");
  await expect(page.getByRole("link", { name: "Deployments" })).toHaveCount(0);
});
