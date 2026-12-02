// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type Page, expect, test } from "@playwright/test";

import { skillsApi } from "./support/skills-api";
import { controlApi, gotoHydrated, unique } from "../support/stack";

// The skill pages against the real stack: the real login, the Go control plane, PostgreSQL with row level
// security. The CRUD tests (skills-crud.live.spec.ts) cover the create, update, version, compare and
// delete paths; what they do not check is here: which account a page works in, what a stale save does, that
// a save without a change stores no version, what the user is told when the API refuses, and the list paging
// and search.
test.describe.configure({ mode: "serial" }); // the active account is a setting of the one signed-in user


let api: ReturnType<typeof controlApi>;
let skills: ReturnType<typeof skillsApi>;
let accountId: string;
let skillsPath: string;

test.beforeEach(async ({ request, baseURL }) => {
  api = controlApi(request, baseURL!);
  skills = skillsApi(request, baseURL!);
  accountId = await api.freshProject("skills");
  skillsPath = `/workspace/${accountId}/skills`;
});

const nameInput = "[data-test=skill-edit-name-input]";

// The page of a skill streams (it has a loading state), so the status is 200 by the time the skill turns out
// to be missing; what the user sees is the page of a missing page, and no form.
async function expectNotFound(page: Page, path: string) {
  await page.goto(path);
  await expect(page.getByText(/could not be found|not found/i).first()).toBeVisible();
  await expect(page.locator(nameInput)).toHaveCount(0);
}
const submit = "[data-test=skill-edit-form-submit]";

test("the list pages by ten, filters by search text and clamps a page past the end", async ({ page }) => {
  const tag = unique();
  for (let i = 1; i <= 12; i++) await skills.create(accountId, `s${tag}-${String(i).padStart(2, "0")}`);
  await skills.create(accountId, `needle-${tag}`);

  await page.goto(skillsPath);
  await expect(page.getByRole("row")).toHaveCount(11); // the header and ten skills
  await page.goto(`${skillsPath}?page=2`);
  await expect(page.getByRole("row")).toHaveCount(4); // the header and three skills
  await page.goto(`${skillsPath}?page=99`);
  await expect(page.getByRole("row").nth(1)).toBeVisible(); // the last page, not an empty one

  await page.goto(`${skillsPath}?query=needle-${tag}`);
  await expect(page.getByRole("row")).toHaveCount(2);
  await expect(page.getByRole("link", { name: `needle-${tag}` })).toBeVisible();
});

test("a page works in the account of its URL, not in the active account of the user", async ({ page }) => {
  const mine = `mine-${unique()}`;
  await skills.create(accountId, mine);
  const other = await api.freshProject("other"); // becomes the active account
  const theirs = `theirs-${unique()}`;
  await skills.create(other, theirs);
  await api.setActive(other);

  await page.goto(skillsPath);
  await expect(page.getByText(mine)).toBeVisible();
  await expect(page.getByText(theirs)).toHaveCount(0);

  // A skill of the other account is not reachable under this address.
  const foreign = (await skills.list(other))[0]!;
  await expectNotFound(page, `${skillsPath}/${foreign.id}`);
});

test("a skill that does not exist is a 404, not a crash", async ({ page }) => {
  await expectNotFound(page, `${skillsPath}/00000000-0000-4000-8000-000000000000`);
  await expectNotFound(page, `${skillsPath}/not-an-id`);
});

test("a save built on a version the skill has moved past offers to force it, and stores one more version", async ({ page }) => {
  const name = `race-${unique()}`;
  const created = await skills.create(accountId, name);
  await gotoHydrated(page, `${skillsPath}/${created.id}`, nameInput);

  // Someone else saves version 2 while this page still shows version 1.
  await skills.update(accountId, created.id, 1, name, { instructions: "saved by someone else" });

  await page.locator(nameInput).fill(`${name}-mine`);
  await page.locator(submit).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText("v2");
  expect((await skills.get(accountId, created.id)).name).toBe(name); // nothing was stored

  await dialog.getByRole("button", { name: "Force Save" }).click();
  await expect(page.getByText(/Skill updated successfully/i)).toBeVisible();
  expect(await skills.get(accountId, created.id)).toMatchObject({ name: `${name}-mine`, version: 3 });
  expect((await skills.versions(accountId, created.id)).map((v) => v.version).sort()).toEqual([1, 2, 3]);
});

test("cancelling the conflict dialog keeps the form and stores nothing", async ({ page }) => {
  const name = `cancel-${unique()}`;
  const created = await skills.create(accountId, name);
  await gotoHydrated(page, `${skillsPath}/${created.id}`, nameInput);
  await skills.update(accountId, created.id, 1, name, { instructions: "other" });

  await page.locator(nameInput).fill(`${name}-x`);
  await page.locator(submit).click();
  await page.getByRole("dialog").getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.locator(nameInput)).toHaveValue(`${name}-x`);
  expect((await skills.versions(accountId, created.id)).length).toBe(2);
});

test("a save that changes nothing stores no version", async ({ page }) => {
  const name = `same-${unique()}`;
  const created = await skills.create(accountId, name);
  await gotoHydrated(page, `${skillsPath}/${created.id}`, nameInput);

  await page.locator(submit).click();
  await expect(page.getByText(/Skill updated successfully/i)).toBeVisible();
  expect((await skills.versions(accountId, created.id)).length).toBe(1);
  expect((await skills.get(accountId, created.id)).version).toBe(1);
});

test("a rename to a name that is taken is refused with the reason and stores nothing", async ({ page }) => {
  const taken = `taken-${unique()}`;
  await skills.create(accountId, taken);
  const name = `mine-${unique()}`;
  const created = await skills.create(accountId, name);
  await gotoHydrated(page, `${skillsPath}/${created.id}`, nameInput);

  await page.locator(nameInput).fill(taken);
  await page.locator(submit).click();
  await expect(page.getByText(/already exists/i).first()).toBeVisible();
  expect(await skills.get(accountId, created.id)).toMatchObject({ name, version: 1 });
});

test("duplicating copies the skill under the next free name", async ({ page }) => {
  const name = `copy-${unique()}`;
  await skills.create(accountId, name, { instructions: "the instructions to copy" });

  await gotoHydrated(page, `${skillsPath}?query=${name}`, "[data-test=skill-row-actions-menu]");
  await page.locator("[data-test=skill-row-actions-menu]").click();
  await page.getByRole("menuitem", { name: /duplicate/i }).click();
  await page.getByRole("dialog").getByRole("button", { name: /duplicate/i }).click();

  await expect.poll(async () => (await skills.list(accountId, `&query=${name}`)).map((s) => s.name).sort()).toEqual([name, `${name}-2`]);
  const copy = (await skills.list(accountId, `&query=${name}-2`))[0]!;
  expect(copy.instructions).toBe("the instructions to copy");
});

test("the wizard says there are no MCP tools to allow while no server is connected, and stores the skill without them", async ({ page }) => {
  await gotoHydrated(page, `${skillsPath}/new`, "[data-test=skill-wizard-name-input]");
  const name = `wizard-${unique()}`;
  await page.locator("[data-test=skill-wizard-name-input]").fill(name);
  await page.getByRole("textbox", { name: /description/i }).fill("From the wizard");
  await page.getByRole("checkbox").first().click();
  const next = page.getByRole("button", { name: "Next", exact: true });
  await next.click();
  await page.locator(".template-code-editor").first().click();
  await page.keyboard.type("Wizard instructions");
  await next.click();
  const inputs = page.getByPlaceholder(/Enter an example interaction/i);
  for (let i = 0; i < 5; i++) await inputs.nth(i).fill(`example ${i}`);
  await next.click();
  await expect(page.locator("[data-test=skill-tools-selector]")).toContainText(/No MCP servers available/i);
  await page.locator("[data-test=skill-wizard-submit]").click();
  await expect(page.getByText(/Skill created successfully/i).first()).toBeVisible();

  const [created] = await skills.list(accountId, `&query=${name}`);
  expect(created).toMatchObject({ name, version: 1, examples: expect.arrayContaining(["example 0"]) });
  expect(created!.instructions).toContain("Wizard instructions");
  expect(created!.toolIds ?? []).toEqual([]);
});
