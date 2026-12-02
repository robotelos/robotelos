// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";

import { ACCOUNT, stub } from "./support/stub";

test("personal account deletion confirms email against the Control API", async ({ page }) => {
  const calls: { method: string; path: string; body: unknown }[] = [];
  await stub(page, { calls });
  await page.goto(`/workspace/${ACCOUNT}/settings/account`);

  await page.getByTestId("delete-account-button").click();
  await page.getByTestId("confirm-delete-email").fill("alex@example.test");
  const deleteResponse = page.waitForResponse(
    (response) =>
      response.request().method() === "DELETE" &&
      response.url().includes("/api/v1/users/me/personal-account"),
  );
  await page.getByTestId("confirm-delete-account-button").click();
  const response = await deleteResponse;
  expect(response.ok()).toBeTruthy();

  const patch = calls.find((call) => call.method === "DELETE" && call.path === "/api/v1/users/me/personal-account");
  expect(patch?.body).toMatchObject({ confirmEmail: "alex@example.test" });

  await expect(page.getByTestId("delete-account-logout-form")).toHaveAttribute("action", "/auth/logout");
});