// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test, type Page } from "@playwright/test";
import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

// These tests use the installation made by scripts/k8s-install.sh: the real UI, the development Keycloak and
// the control plane in the cluster, nothing stubbed. Run them with `make test-k8s-install`. They go the way a
// person goes: from the start page, by clicking, not by typing the address of a page.

const realmFile = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../../deploy/dev/keycloak/robotelos-realm.json");

/** A development user of the realm that the chart imports, with the password the realm file gives it. */
function developmentUser(username: string): { username: string; password: string } {
  const realm = JSON.parse(readFileSync(realmFile, "utf8")) as { users: { username: string; credentials: { value: string }[] }[] };
  const user = realm.users.find((u) => u.username === username);
  if (!user) throw new Error(`the development realm has no user ${username}`);
  return { username, password: user.credentials[0].value };
}

/** Opens the start page, signs in at the identity provider and returns once the workspace is shown. */
async function signInFromTheStartPage(page: Page, username = "admin@robotelos.ai") {
  const user = developmentUser(username);
  await page.goto("/");
  // Signed out, the start page is the sign-in page.
  await expect(page).toHaveURL(/\/auth\/sign-in/);
  await page.getByRole("link", { name: /identity provider/i }).or(page.getByRole("button", { name: /identity provider/i })).first().click();

  // Keycloak, on the name the control plane also uses: the browser and the cluster agree on the issuer.
  await expect(page).toHaveURL(/keycloak\.robotelos\.localhost:8081\/realms\/robotelos\//);
  await page.locator('input[name="username"]').fill(user.username);
  await page.locator('input[name="password"]').fill(user.password);
  await page.getByRole("button", { name: "Sign In" }).click();
  // Signed in, the start page leads into the workspace frame, to the Deployments board.
  await expect(page).toHaveURL(/\/workspace\/[^/]+\/deployments/);
}

test("a person signs in at the start page and lands on the Deployments board of their workspace", async ({ page }) => {
  await signInFromTheStartPage(page);
  const sidebar = page.getByRole("group", { name: "Workspace" });
  for (const entry of ["Deployments", "Members", "Settings"]) {
    await expect(sidebar.getByRole("link", { name: entry, exact: true })).toBeVisible();
  }
  // The board is served by the control plane in the cluster: it is the empty state or the agents of the account.
  await expect(page.getByRole("heading", { name: /Deployments/ }).first()).toBeVisible();
  await expect(page.getByText(/could not|konnte nicht|Application error/i)).toHaveCount(0);
});

test("the Members page of the workspace lists the person as its owner", async ({ page }) => {
  await signInFromTheStartPage(page);
  await page.getByRole("group", { name: "Workspace" }).getByRole("link", { name: "Members", exact: true }).click();
  await expect(page).toHaveURL(/\/workspace\/[^/]+\/members/);
  await expect(page.getByRole("heading", { name: "Members" }).first()).toBeVisible();
  await expect(page.getByText("admin@robotelos.ai").first()).toBeVisible();
  await expect(page.getByText(/owner/i).first()).toBeVisible();
});

test("a person creates a Project from the project selector and works in it", async ({ page }) => {
  await signInFromTheStartPage(page);
  const name = `install-${Date.now()}`;
  const before = new URL(page.url()).pathname.split("/")[2];

  await page.getByRole("combobox", { name: "Switch project" }).click();
  await expect(page.getByText(/Your Projects/i)).toBeVisible();
  await page.getByText(/^New Project$/i).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  await dialog.getByRole("textbox").first().fill(name);
  await dialog.getByRole("button", { name: /Create the project/i }).click();

  // The new Project is the active one, and its own Members page names the creator as owner.
  await expect(page).toHaveURL(new RegExp(`/workspace/(?!${before})[^/]+/`));
  await expect(page.getByText(name).first()).toBeVisible();
  await page.getByRole("group", { name: "Workspace" }).getByRole("link", { name: "Members", exact: true }).click();
  await expect(page.getByText("admin@robotelos.ai").first()).toBeVisible();
});
