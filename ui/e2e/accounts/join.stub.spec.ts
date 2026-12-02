// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { ACCOUNT, stub, type Call } from "./support/stub";

// The join page (/join?token=...), on a stubbed Control API.

test("the invited person accepts and lands in the project", async ({ page }) => {
  const calls: Call[] = [];
  await stub(page, { calls, joinInvitation: { email: "alex@example.test", accountName: "Northwind", accountRole: "developer" } });
  await page.goto("/join?token=abc");

  await expect(page.getByRole("heading", { name: "Join Northwind" })).toBeVisible();
  await page.getByRole("button", { name: "Continue as alex@example.test" }).click();

  await expect(page).toHaveURL(new RegExp(`/workspace/${ACCOUNT}/deployments`));
  expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual(["POST /api/v1/invitations/abc/accept", "POST /api/v1/users/me/active-account"]);
});

test("someone else's invitation is not accepted, and the person is offered a different account", async ({ page }) => {
  const calls: Call[] = [];
  await stub(page, { calls, joinInvitation: { email: "pat@example.test", accountName: "Northwind", accountRole: "developer" } });
  await page.goto("/join?token=abc");

  await expect(page.getByRole("heading", { name: "Use the account that was invited" })).toBeVisible();
  await expect(page.getByText("This invitation is for pat@example.test, but you are currently signed in as alex@example.test.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Use another account" })).toBeVisible();
  await expect(page.getByRole("button", { name: /Continue as/ })).toHaveCount(0);
  expect(calls).toEqual([]);
});

test("an unknown or expired invitation says so", async ({ page }) => {
  await stub(page, { joinInvitation: null });
  await page.goto("/join?token=gone");
  await expect(page.getByRole("heading", { name: "Invitation missing or no longer valid" })).toBeVisible();
});

test("without a token there is nothing to join", async ({ page }) => {
  await stub(page);
  await page.goto("/join");
  await expect(page.getByRole("heading", { name: "Invitation missing or no longer valid" })).toBeVisible();
});

test("a person who is not signed in is sent to the sign-in and comes back to the invitation", async ({ page }) => {
  await stub(page, { signedOut: true, joinInvitation: { email: "alex@example.test", accountName: "Northwind", accountRole: "developer" } });
  await page.goto("/join?token=abc");

  await expect(page).toHaveURL(/\/auth\/sign-in\?next=%2Fjoin%3Ftoken%3Dabc$/);
  await expect(page.getByRole("link", { name: /Continue with your identity provider/ })).toHaveAttribute("href", "/auth/login?next=%2Fjoin%3Ftoken%3Dabc");
});

test("in German", async ({ page, context, baseURL }) => {
  await context.addCookies([{ name: "lang", value: "de", url: baseURL! }]);
  await stub(page, { joinInvitation: { email: "alex@example.test", accountName: "Northwind", accountRole: "developer" } });
  await page.goto("/join?token=abc");
  await expect(page.getByRole("heading", { name: "Northwind beitreten" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Weiter als alex@example.test" })).toBeVisible();
});
