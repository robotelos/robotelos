// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";

import { AccountPageObject } from "./account.po";
import { ACCOUNT, stub } from "./support/stub";

// Personal profile name update on a stubbed Control API (name slice only).

test("the personal display name can be updated on workspace account settings", async ({ page }) => {
  const calls: { method: string; path: string; body: unknown }[] = [];
  await stub(page, { calls });
  const name = `Alex Renamed ${Date.now()}`;
  const account = new AccountPageObject(page);

  await page.goto(`/workspace/${ACCOUNT}/settings/account`);
  await expect(page.getByTestId("account-display-name")).toHaveValue("Alex Example");

  await account.updateName(name);
  await expect(page.getByTestId("account-display-name")).toHaveValue(name);

  expect(calls.some((call) => call.method === "PATCH" && call.path === "/api/v1/users/me/personal-account")).toBe(true);
});

test("the personal profile picture URL can be updated on workspace account settings", async ({ page }) => {
  const calls: { method: string; path: string; body: unknown }[] = [];
  await stub(page, { calls });
  const pictureUrl = `https://example.test/avatar-${Date.now()}.png`;
  const account = new AccountPageObject(page);

  await page.goto(`/workspace/${ACCOUNT}/settings/account`);
  await account.updatePictureUrl(pictureUrl);

  expect(calls.some((call) => call.method === "PATCH" && call.path === "/api/v1/users/me/personal-account")).toBe(true);
  const patch = calls.find((call) => call.method === "PATCH" && call.path === "/api/v1/users/me/personal-account");
  expect(patch?.body).toMatchObject({ pictureUrl });
});