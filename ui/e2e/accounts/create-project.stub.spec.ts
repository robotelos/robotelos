// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { ACCOUNT, CREATED, openAccountSelector, stub, type Call } from "./support/stub";

// The create-team dialog, opened from the account selector of the workspace frame, on a stubbed Control API.

test("a project is created from the account selector and then opened", async ({ page }) => {
  const calls: Call[] = [];
  await stub(page, { calls });
  await page.goto(`/workspace/${ACCOUNT}/members`);

  await openAccountSelector(page);
  // The selector lists the personal account and the teams.
  await expect(page.getByText("Personal Account")).toBeVisible();
  await expect(page.getByRole("option", { name: /Northwind/ })).toBeVisible();
  await page.getByRole("button", { name: "New Project" }).click();

  const dialog = page.getByRole("dialog", { name: "Set up a project" });
  await expect(dialog).toBeVisible();
  await dialog.getByLabel("Project name").fill("Contoso");
  await dialog.getByRole("button", { name: "Create the project" }).click();

  // The new project is created by name only, becomes the active one, and is opened.
  await expect(page).toHaveURL(new RegExp(`/workspace/${CREATED}/deployments`));
  expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual(["POST /api/v1/accounts", "POST /api/v1/users/me/active-account"]);
  expect(calls[0]!.body).toEqual({ name: "Contoso" });
  expect(calls[1]!.body).toEqual({ accountId: CREATED });
});

test("a name the form refuses is never sent", async ({ page }) => {
  const calls: Call[] = [];
  await stub(page, { calls });
  await page.goto(`/workspace/${ACCOUNT}/members`);

  await openAccountSelector(page);
  await page.getByRole("button", { name: "New Project" }).click();
  const dialog = page.getByRole("dialog", { name: "Set up a project" });
  await dialog.getByLabel("Project name").fill("Settings");
  await dialog.getByRole("button", { name: "Create the project" }).click();

  await expect(dialog.getByText("That name is reserved. Choose another one.")).toBeVisible();
  expect(calls).toEqual([]);
});

test("a refusal of the Control API is shown in the dialog, which stays open", async ({ page }) => {
  await stub(page, { refuse: { status: 500, message: "account could not be created" } });
  await page.goto(`/workspace/${ACCOUNT}/members`);

  await openAccountSelector(page);
  await page.getByRole("button", { name: "New Project" }).click();
  const dialog = page.getByRole("dialog", { name: "Set up a project" });
  await dialog.getByLabel("Project name").fill("Contoso");
  await dialog.getByRole("button", { name: "Create the project" }).click();

  await expect(dialog.getByText("Sorry, we couldn't create your Project.")).toBeVisible();
  await expect(dialog.getByText("account could not be created")).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/workspace/${ACCOUNT}/members`));
});

test("in German the dialog speaks German", async ({ page, context, baseURL }) => {
  await context.addCookies([{ name: "lang", value: "de", url: baseURL! }]);
  await stub(page);
  await page.goto(`/workspace/${ACCOUNT}/members`);

  await openAccountSelector(page, "Projekt wechseln");
  await page.getByRole("button", { name: "Neues Projekt" }).click();
  const dialog = page.getByRole("dialog", { name: "Projekt erstellen" });
  await expect(dialog.getByLabel("Projektname")).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Abbrechen" })).toBeVisible();
});
