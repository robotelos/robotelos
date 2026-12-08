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

  // The new project is created with its name and the kind the dialog starts on (members), becomes the active one, and is opened.
  await expect(page).toHaveURL(new RegExp(`/workspace/${CREATED}/agents`));
  expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual(["POST /api/v1/accounts", "POST /api/v1/users/me/active-account"]);
  expect(calls[0]!.body).toEqual({ name: "Contoso", kind: "members" });
  expect(calls[1]!.body).toEqual({ accountId: CREATED });
});

test("the kind of a project is chosen at creation and sent with it", async ({ page }) => {
  const calls: Call[] = [];
  await stub(page, { calls });
  await page.goto(`/workspace/${ACCOUNT}/members`);

  await openAccountSelector(page);
  await page.getByRole("button", { name: "New Project" }).click();
  const dialog = page.getByRole("dialog", { name: "Set up a project" });
  // Members is the default; customers is the other kind, and the choice cannot be changed afterwards.
  await expect(dialog.getByTestId("kind-members")).toBeChecked();
  await expect(dialog.getByTestId("kind-customers")).not.toBeChecked();
  await dialog.getByLabel("Project name").fill("Fabrikam");
  await dialog.getByTestId("kind-customers").check();
  await dialog.getByRole("button", { name: "Create the project" }).click();

  await expect(page).toHaveURL(new RegExp(`/workspace/${CREATED}/agents`));
  expect(calls[0]!.body).toEqual({ name: "Fabrikam", kind: "customers" });
});

test("a refused kind is shown in the dialog and the project is not opened", async ({ page }) => {
  await stub(page, { refuse: { status: 400, message: "the kind is members or customers" } });
  await page.goto(`/workspace/${ACCOUNT}/members`);
  await openAccountSelector(page);
  await page.getByRole("button", { name: "New Project" }).click();
  const dialog = page.getByRole("dialog", { name: "Set up a project" });
  await dialog.getByLabel("Project name").fill("Fabrikam");
  await dialog.getByRole("button", { name: "Create the project" }).click();
  await expect(dialog.getByText("the kind is members or customers")).toBeVisible();
  await expect(page).not.toHaveURL(new RegExp(`/workspace/${CREATED}/`));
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

  await expect(dialog.getByText("The project could not be created.")).toBeVisible();
  await expect(dialog.getByText("account could not be created")).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/workspace/${ACCOUNT}/members`));
});

test("in German the dialog speaks German", async ({ page, context, baseURL }) => {
  await context.addCookies([{ name: "lang", value: "de", url: baseURL! }]);
  await stub(page);
  await page.goto(`/workspace/${ACCOUNT}/members`);

  await openAccountSelector(page, "Projekt wechseln");
  await page.getByRole("button", { name: "Neues Projekt" }).click();
  const dialog = page.getByRole("dialog", { name: "Projekt einrichten" });
  await expect(dialog.getByLabel("Projektname")).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Abbrechen" })).toBeVisible();
});
