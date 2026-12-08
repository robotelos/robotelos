// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type Page, expect, test } from "@playwright/test";

import { sql, unique } from "../support/stack";

// The kind of a project (ADR 0041, point 8) against the real stack: chosen in the creation dialog, sent to the Go control plane,
// stored by PostgreSQL, returned by the API, and refused when something tries to change it afterwards.
test.describe.configure({ mode: "serial" }); // the active account is a setting of the one signed-in user

async function openAccountSelector(page: Page) {
  const trigger = page.getByRole("combobox", { name: "Switch project" });
  await expect(async () => {
    await trigger.click();
    await expect(trigger).toHaveAttribute("aria-expanded", "true", { timeout: 1000 });
  }).toPass({ timeout: 15_000 });
}

async function createProject(page: Page, name: string, kind: "members" | "customers") {
  await page.goto("/");
  await expect(page).toHaveURL(/\/workspace\/[^/]+\/deployments/);
  await openAccountSelector(page);
  await page.getByRole("button", { name: "New Project" }).click();
  const dialog = page.getByRole("dialog", { name: "Set up a project" });
  await dialog.getByLabel("Project name").fill(name);
  await dialog.getByTestId(`kind-${kind}`).check();
  const created = page.waitForResponse((response) => new URL(response.url()).pathname === "/api/v1/accounts" && response.request().method() === "POST");
  await dialog.getByRole("button", { name: "Create the project" }).click();
  const response = await created;
  expect(response.status()).toBe(200);
  const id = ((await response.json()) as { id?: string }).id;
  expect(id, "the response names the new project").toBeTruthy();
  await expect(page).toHaveURL(new RegExp(`/workspace/${id}/`));
  return id!;
}

test("a project made for customers is stored and returned as customers, and the default is members", async ({ page, request }) => {
  const customers = await createProject(page, `Customers ${unique()}`, "customers");
  const members = await createProject(page, `Members ${unique()}`, "members");

  expect(sql(`SELECT kind FROM accounts WHERE id = '${customers}'`).trim()).toBe("customers");
  expect(sql(`SELECT kind FROM accounts WHERE id = '${members}'`).trim()).toBe("members");

  const response = await request.get("/api/v1/accounts");
  expect(response.ok(), await response.text()).toBe(true);
  const listed = ((await response.json()) as { accounts?: { id: string; kind?: string }[] }).accounts ?? [];
  expect(listed.find((a) => a.id === customers)?.kind).toBe("customers");
  expect(listed.find((a) => a.id === members)?.kind).toBe("members");
});

test("the kind of a project cannot be changed after creation, not even by a direct write", async ({ page }) => {
  const id = await createProject(page, `Fixed ${unique()}`, "members");
  expect(() => sql(`UPDATE accounts SET kind = 'customers' WHERE id = '${id}'`)).toThrow(/cannot change/);
  expect(sql(`SELECT kind FROM accounts WHERE id = '${id}'`).trim()).toBe("members");
});

test("the API refuses a kind it does not know and creates nothing", async ({ request, baseURL }) => {
  const name = `Refused ${unique()}`;
  const response = await request.post("/api/v1/accounts", { headers: { origin: baseURL!, "content-type": "application/json" }, data: { name, kind: "audience" } });
  expect(response.status()).toBe(400);
  expect(sql(`SELECT count(*) FROM accounts WHERE name = '${name}'`).trim()).toBe("0");
});
