// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type Page, expect, test } from "@playwright/test";

import { waitForHydration } from "../support/navigation";
import { controlApi, unique } from "../support/stack";
import { fullSpec, personasApi } from "./support/personas-api";
import { PersonaFormObject, PersonasPageObject } from "./support/personas.po";

// The list offers what the CLI and MCP offer: filters, order, and "anyway" after a version conflict.
test.describe.configure({ timeout: 150_000 });

let accountId: string;

test.beforeEach(async ({ page, baseURL }) => {
  accountId = await controlApi(page.request, baseURL!).freshProject("personas");
});

const api = (page: Page, baseURL: string | undefined) => personasApi(page.request, baseURL!);
const names = (page: Page) => page.getByTestId("persona-row-name");

async function openList(page: Page, search = "") {
  await page.goto(`/workspace/${accountId}/tests/personas${search}`);
  const box = page.getByRole("searchbox").first();
  await expect(box).toBeVisible({ timeout: 60_000 });
  await waitForHydration(box);
}

const choose = (page: Page, filter: string, option: string) =>
  new PersonasPageObject(page).selectFromDropdown(page.getByRole("combobox", { name: filter }), option);

test("the table shows the language, and a dash for what is unspecified", async ({ page, baseURL }) => {
  await api(page, baseURL).create(accountId, { name: `bare-${unique()}`, language: "German" });
  await openList(page);
  await expect(page.getByTestId("persona-row-language")).toHaveText("German");
  for (const cell of ["tone", "knowledge", "emotion"]) {
    await expect(page.getByTestId(`persona-row-${cell}`)).toHaveText("-");
  }
});

test("the list is filtered by scope", async ({ page, baseURL }) => {
  const personas = api(page, baseURL);
  await personas.create(accountId, fullSpec("shared"));
  await personas.create(accountId, { ...fullSpec("mine"), scope: "personal" });
  await openList(page);
  await expect(names(page)).toHaveText(["mine", "shared"]);

  await choose(page, "All scopes", "Personal");
  await expect(names(page)).toHaveText(["mine"]);
  await expect(page).toHaveURL(/scope=personal/);
});

test("the list is filtered by an exact, case-sensitive behaviour modifier", async ({ page, baseURL }) => {
  const personas = api(page, baseURL);
  await personas.create(accountId, { ...fullSpec("lower"), behaviorModifiers: ["typos"] });
  await personas.create(accountId, { ...fullSpec("upper"), behaviorModifiers: ["Typos"] });
  await openList(page);
  await page.getByRole("searchbox", { name: "Behavior modifier (exact, case-sensitive)" }).fill("typos");
  await expect(names(page)).toHaveText(["lower"]);
});

test("the list is sorted, and scope and order survive the paging links", async ({ page, baseURL }) => {
  const personas = api(page, baseURL);
  const all = Array.from({ length: 11 }, (_, i) => `p${String(i).padStart(2, "0")}`);
  for (const name of all) await personas.create(accountId, fullSpec(name));
  await openList(page, "?scope=team");
  await expect(names(page)).toHaveText(all.slice(0, 10));

  await choose(page, "Default order", "Name (Z to A)");
  await expect(names(page)).toHaveText([...all].reverse().slice(0, 10));
  const next = page.getByRole("link", { name: "Next page" });
  await expect(next).toHaveAttribute("href", /scope=team/);
  await expect(next).toHaveAttribute("href", /order_by=name(\+|%20)desc/);
  await next.click();
  await expect(names(page)).toHaveText(["p00"]);

  // An order or scope nobody offers is ignored.
  await openList(page, "?order_by=nonsense&scope=nobody");
  await expect(names(page)).toHaveText(all.slice(0, 10));
});

test("an update of a changed persona overwrites only after the click", async ({ page, baseURL }) => {
  const personas = api(page, baseURL);
  const spec = fullSpec(`conflict-${unique()}`);
  const seeded = await personas.create(accountId, spec);
  const form = new PersonaFormObject(page);
  await form.openEdit(accountId, seeded.id);
  await personas.update(accountId, seeded.id, { ...spec, description: "Changed elsewhere" }, seeded.version);

  await form.fill("persona-description-input", "Changed here");
  await page.getByTestId("persona-form-submit").click();
  await expect(page.getByTestId("persona-version-conflict")).toBeVisible({ timeout: 30_000 });
  expect((await personas.get(accountId, seeded.id)).description).toBe("Changed elsewhere");

  await page.getByTestId("persona-overwrite-anyway").click();
  await expect(page.getByText("Persona updated successfully")).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId("persona-version-conflict")).toHaveCount(0);
  expect((await personas.get(accountId, seeded.id)).description).toBe("Changed here");
});

test("a delete of a changed persona deletes only after the second click", async ({ page, baseURL }) => {
  const personas = api(page, baseURL);
  const spec = fullSpec(`gone-${unique()}`);
  const seeded = await personas.create(accountId, spec);
  await openList(page);
  await expect(names(page)).toHaveText([spec.name]);
  await personas.update(accountId, seeded.id, { ...spec, description: "Changed elsewhere" }, seeded.version);

  await page.getByTestId("persona-row-actions-menu").click();
  await page.getByTestId("persona-row-delete").click();
  await page.getByTestId("confirm-delete-submit").click();
  await expect(page.getByTestId("delete-needs-confirmation")).toBeVisible({ timeout: 30_000 });
  expect(await personas.status(accountId, seeded.id)).toBe(200);

  await page.getByTestId("confirm-delete-anyway").click();
  await expect(page.getByRole("dialog")).toBeHidden({ timeout: 30_000 });
  expect(await personas.status(accountId, seeded.id)).toBe(404);
});
