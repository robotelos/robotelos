// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";

// The sign-in page, with the one method the control plane has: the login of the identity provider.

test("the sign-in page offers the identity provider and nothing else, dark by default", async ({ page }) => {
  await page.goto("/auth/sign-in");

  await expect(page.getByRole("heading", { name: "Log in to your account" })).toBeVisible();
  await expect(page.getByText("Log in through your organization's identity provider.")).toBeVisible();
  await expect(page.getByRole("link", { name: /Continue with your identity provider/ })).toHaveAttribute("href", "/auth/login");
  // No password form, no sign-up.
  await expect(page.locator("input")).toHaveCount(0);
  await expect(page.getByRole("link", { name: /sign up|account yet/i })).toHaveCount(0);
  await expect(page.locator("html")).toHaveClass(/dark/);
});

test("the page the person came from is kept, and only a path of this application", async ({ page }) => {
  await page.goto("/auth/sign-in?next=/workspace/abc/members");
  await expect(page.getByRole("link", { name: /Continue with your identity provider/ })).toHaveAttribute("href", "/auth/login?next=%2Fworkspace%2Fabc%2Fmembers");

  await page.goto("/auth/sign-in?next=//evil.example/x");
  await expect(page.getByRole("link", { name: /Continue with your identity provider/ })).toHaveAttribute("href", "/auth/login");
});

test("in German", async ({ page, context, baseURL }) => {
  await context.addCookies([{ name: "lang", value: "de", url: baseURL! }]);
  await page.goto("/auth/sign-in");
  await expect(page.getByRole("heading", { name: "Anmelden" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Mit Ihrem Identitätsanbieter fortfahren" })).toBeVisible();
});
