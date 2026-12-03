// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { ACCOUNT, PERSONAL, stub } from "./support/stub";

// The settings of a project and the personal settings reached from the profile menu, on a stubbed Control API.

test("the project settings show the name and what identifies the project, and say that renaming is not there yet", async ({ page }) => {
  await stub(page);
  await page.goto(`/workspace/${ACCOUNT}/settings`);

  await expect(page.getByRole("heading", { name: "Settings", level: 1 })).toBeVisible();
  await expect(page.getByLabel("Project name")).toHaveValue("Northwind");
  await expect(page.getByLabel("Project name")).toHaveAttribute("readonly", "");
  await expect(page.getByRole("button", { name: "Update Project" })).toBeDisabled();
  await expect(page.getByText("Projects cannot be renamed yet. The name is fixed when the project is created.")).toBeVisible();
  await expect(page.locator("[data-test=project-slug]")).toHaveText("northwind");
  await expect(page.locator("[data-test=project-id]")).toHaveText(ACCOUNT);
});

test("the personal settings are reached from the profile menu", async ({ page }) => {
  await stub(page);
  await page.goto(`/workspace/${ACCOUNT}/settings`);
  await expect(page.getByLabel("Project name")).toBeVisible();

  const menu = page.getByRole("button", { name: "Open your profile menu" });
  await expect(async () => {
    await menu.click();
    await expect(page.getByRole("menuitem", { name: "Profile" })).toBeVisible({ timeout: 1000 });
  }).toPass({ timeout: 15_000 });
  await expect(page.getByText("Signed in as")).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Sign out" })).toBeVisible();
  await expect(page.getByTestId("account-dropdown-settings")).toHaveAttribute("href", "/home/settings");

  await page.getByTestId("account-dropdown-settings").click();
  await page.goto(`/workspace/${PERSONAL}/settings/account`);
  await expect(page.getByTestId("account-display-name")).toHaveValue("Alex Example");
  await expect(page.getByText("Pick the language of the interface")).toBeVisible();
});

test("in German", async ({ page, context, baseURL }) => {
  await context.addCookies([{ name: "lang", value: "de", url: baseURL! }]);
  await stub(page);
  await page.goto(`/workspace/${ACCOUNT}/settings`);
  await expect(page.getByLabel("Projektname")).toHaveValue("Northwind");
  await expect(page.getByText("Projekte lassen sich noch nicht umbenennen. Der Name wird beim Anlegen festgelegt.")).toBeVisible();
  await page.goto(`/workspace/${PERSONAL}/settings/account`);
  await expect(page.getByTestId("account-display-name")).toHaveValue("Alex Example");
  await expect(page.getByText("Wählen Sie die Sprache der Oberfläche")).toBeVisible();
});
