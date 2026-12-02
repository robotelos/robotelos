// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";

import { promptsApi } from "./support/prompts-api";
import { controlApi, gotoHydrated, unique } from "../support/stack";

// The prompt pages against the real stack: the real login, the Go control plane, PostgreSQL with row level
// security. The CRUD tests (prompts-crud.live.spec.ts) cover the create, update, version, compare and
// delete paths; what they do not check is here: which account a page works in, what a stale save does, that
// a save without a change stores no version, what the user is told when the API refuses, the list paging
// and search, and that an older version loads with its whole output contract.
test.describe.configure({ mode: "serial" }); // the active account is a setting of the one signed-in user


let api: ReturnType<typeof controlApi>;
let prompts: ReturnType<typeof promptsApi>;
let accountId: string;
let promptsPath: string;

test.beforeEach(async ({ request, baseURL }) => {
  api = controlApi(request, baseURL!);
  prompts = promptsApi(request, baseURL!);
  accountId = await api.freshProject("prompts");
  promptsPath = `/workspace/${accountId}/prompts`;
});

const nameInput = "[data-test=prompt-edit-name-input]";

test("the list pages by ten, filters by search text and clamps a page past the end", async ({ page }) => {
  const tag = unique();
  for (let i = 1; i <= 12; i++) await prompts.create(accountId, `p${tag}-${String(i).padStart(2, "0")}`);
  await prompts.create(accountId, `needle-${tag}`);

  await page.goto(promptsPath);
  await expect(page.getByRole("row")).toHaveCount(11); // the header and ten prompts
  await page.goto(`${promptsPath}?page=2`);
  await expect(page.getByRole("row")).toHaveCount(4); // the header and three prompts
  await page.goto(`${promptsPath}?page=99`);
  await expect(page.getByRole("row").nth(1)).toBeVisible(); // the last page, not an empty one

  await page.goto(`${promptsPath}?query=needle-${tag}`);
  await expect(page.getByRole("row")).toHaveCount(2);
  await expect(page.getByText(`needle-${tag}`)).toBeVisible();
});

test("a page works in the account of its URL, not in the active account of the user", async ({ page }) => {
  const mine = `mine-${unique()}`;
  await prompts.create(accountId, mine);
  const other = await api.freshProject("other"); // becomes the active account
  const theirs = `theirs-${unique()}`;
  await prompts.create(other, theirs);
  await api.setActive(other);

  await page.goto(promptsPath);
  await expect(page.getByText(mine)).toBeVisible();
  await expect(page.getByText(theirs)).toHaveCount(0);

  // A prompt of the other account is not reachable under this address.
  const foreign = (await prompts.list(other))[0]!;
  const response = await page.goto(`${promptsPath}/${foreign.id}`);
  expect(response?.status()).toBe(404);
});

test("a prompt that does not exist is a 404, not a crash", async ({ page }) => {
  const response = await page.goto(`${promptsPath}/00000000-0000-4000-8000-000000000000`);
  expect(response?.status()).toBe(404);
  expect((await page.goto(`${promptsPath}/not-an-id`))?.status()).toBe(404);
});

test("a save built on a version the prompt has moved past offers to force it, and stores one more version", async ({ page }) => {
  const name = `race-${unique()}`;
  const created = await prompts.create(accountId, name);
  await gotoHydrated(page, `${promptsPath}/${created.id}`, nameInput);

  // Someone else saves version 2 while this page still shows version 1.
  await prompts.update(accountId, created.id, 1, name, { content: "saved by someone else" });

  await page.locator(nameInput).fill(`${name}-mine`);
  await page.locator("[data-test=prompt-edit-form-submit]").click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText("v2");
  expect((await prompts.get(accountId, created.id)).name).toBe(name); // nothing was stored

  await dialog.getByRole("button", { name: "Force Save" }).click();
  await expect(page.getByText(/Prompt updated successfully/i)).toBeVisible();
  const stored = await prompts.get(accountId, created.id);
  expect(stored).toMatchObject({ name: `${name}-mine`, version: 3 });
  expect((await prompts.versions(accountId, created.id)).map((v) => v.version).sort()).toEqual([1, 2, 3]);
});

test("cancelling the conflict dialog keeps the form and stores nothing", async ({ page }) => {
  const name = `cancel-${unique()}`;
  const created = await prompts.create(accountId, name);
  await gotoHydrated(page, `${promptsPath}/${created.id}`, nameInput);
  await prompts.update(accountId, created.id, 1, name, { content: "other" });

  await page.locator(nameInput).fill(`${name}-x`);
  await page.locator("[data-test=prompt-edit-form-submit]").click();
  await page.getByRole("dialog").getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.locator(nameInput)).toHaveValue(`${name}-x`);
  expect((await prompts.versions(accountId, created.id)).length).toBe(2);
});

test("a save that changes nothing stores no version", async ({ page }) => {
  const name = `same-${unique()}`;
  const created = await prompts.create(accountId, name);
  await gotoHydrated(page, `${promptsPath}/${created.id}`, nameInput);

  await page.locator("[data-test=prompt-edit-form-submit]").click();
  await expect(page.getByText(/Prompt updated successfully/i)).toBeVisible();
  expect((await prompts.versions(accountId, created.id)).length).toBe(1);
  expect((await prompts.get(accountId, created.id)).version).toBe(1);
});

test("the wizard tells the user that the name is taken and stores no second prompt", async ({ page }) => {
  const name = `taken-${unique()}`;
  await prompts.create(accountId, name);

  await gotoHydrated(page, `${promptsPath}/new`, "[data-test=prompt-wizard-name-input]");
  await page.locator("[data-test=prompt-wizard-name-input]").fill(name);
  await page.getByRole("button", { name: "Next", exact: true }).click();
  await page.locator(".template-code-editor .cm-content").first().click();
  await page.keyboard.type("Some content");
  await page.getByRole("button", { name: "Next", exact: true }).click();
  await page.locator("[data-test=prompt-wizard-submit]").click();

  await expect(page.getByText(/already exists/i).first()).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`${promptsPath}/new`));
  expect((await prompts.list(accountId, `&query=${name}`)).length).toBe(1);
});

test("duplicating copies the prompt under the next free name", async ({ page }) => {
  const name = `copy-${unique()}`;
  await prompts.create(accountId, name, { content: "the content to copy" });

  await gotoHydrated(page, `${promptsPath}?query=${name}`, "[data-test=prompt-row-actions-menu]");
  await page.locator("[data-test=prompt-row-actions-menu]").click();
  await page.getByRole("menuitem", { name: /duplicate/i }).click();
  await page.getByRole("dialog").getByRole("button", { name: /duplicate/i }).click();

  await expect.poll(async () => (await prompts.list(accountId, `&query=${name}`)).map((p) => p.name).sort()).toEqual([name, `${name}-2`]);
  const copy = (await prompts.list(accountId, `&query=${name}-2`))[0]!;
  expect(copy.content).toBe("the content to copy");
});

test("an older version loads into the form with its whole output contract", async ({ page }) => {
  const name = `contract-${unique()}`;
  const schema = { type: "object", properties: { score: { type: "number" } }, required: ["score"] };
  const created = await prompts.create(accountId, name, { outputMode: "object", outputSchema: schema, outputStrict: true });
  await prompts.update(accountId, created.id, 1, name, { content: "now plain text", outputMode: "text" });

  // The current version is text; the first one is an object contract, chosen in the version select.
  await gotoHydrated(page, `${promptsPath}/${created.id}`, nameInput);
  await expect(page.locator("[data-test=prompt-output-mode-select]")).toContainText("Text");
  await page.locator("[data-test=prompt-edit-version-select]").click();
  await page.locator("[data-test=prompt-edit-version-option-v1]").click();
  await expect(page.locator("[data-test=prompt-output-mode-select]")).toContainText("Object");
  await expect(page.locator("[data-test=prompt-output-schema-input]")).toHaveValue(/"required"[\s\S]*"score"/);
});
