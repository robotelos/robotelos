// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test, type Page } from "@playwright/test";
import { ACCOUNT, hydrated, useStubApi } from "../support/stub";

// The multi-step form (components/app/multi-step-form.tsx) through the wizard of a new personality: two steps, "Basics"
// and "Content", and a save on the second. Saving is a server action that writes to the Control API; the stand-in API
// of this project keeps what it was asked to write.

const NEW = `/workspace/${ACCOUNT}/personalities/new`;
const CREATE = `POST /api/v1/accounts/${ACCOUNT}/prompts`;

// The code editor of the Content step. Not getByRole("textbox"): while the form is still on the first step, that role matches the
// Name and Description fields too, and a locator that matches two elements fails the assertion instead of waiting.
const editor = (page: Page) => page.locator(".cm-content");

async function openWizard(page: Page) {
  // The first request of a route makes the dev server compile it, and the page reloads once; compile it before the page is used.
  await page.request.get(NEW);
  await page.goto(NEW);
  await expect(page.getByLabel("Name", { exact: true })).toBeVisible();
  // The page is rendered on the server; a field filled before React has taken it over would be lost.
  await hydrated(page.getByRole("button", { name: "Next", exact: true }));
  await expect(async () => {
    await page.getByLabel("Name", { exact: true }).fill("calm-tone");
    await expect(page.getByLabel("Name", { exact: true })).toHaveValue("calm-tone");
  }).toPass();
}

test("a double-click on Next does not save the wizard, and a deliberate click on Save saves it once", async ({ page }, testInfo) => {
  const api = await useStubApi(page, testInfo);
  await openWizard(page);

  // A person's double-click: the first click moves the form to the last step, and the second click, with a click count of
  // two, lands on the same button, which is now the Save button. It must not submit: a submit here would fail on the empty
  // content and show "Personality content is required". (The Save button sits lower than Next, so the second click is
  // sent to it as an event; a real mouse click at the old position would miss it.)
  await page.getByRole("button", { name: "Next", exact: true }).click();
  await page.getByRole("button", { name: "Save" }).dispatchEvent("click", { detail: 2 });
  const content = editor(page);
  await expect(content).toBeVisible();
  const save = page.getByRole("button", { name: "Save" });
  await expect(save).toBeVisible();
  // Give a wrongly sent save the time to reach the API before looking for it.
  await expect.poll(async () => (await api.writes()).length, { timeout: 1500, intervals: [250] }).toBe(0);
  await expect(page.getByText("Personality content is required")).toHaveCount(0);

  await content.click();
  await page.keyboard.type("Speak calmly and briefly.");
  await save.click();
  await expect.poll(() => api.writes()).toEqual([CREATE]);
  await expect(page.getByText("Personality created").first()).toBeVisible();
  expect(await api.writes()).toEqual([CREATE]);
});

test("the cursor moves into the new step, and back to the first field when the step is left again", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await openWizard(page);

  await page.getByRole("button", { name: "Next", exact: true }).click();
  const save = page.getByRole("button", { name: "Save" });
  await expect(save).toBeVisible();
  // The button that was pressed became the Save button and would keep the cursor; the cursor is in the step instead.
  await expect(save).not.toBeFocused();
  await expect.poll(() => page.evaluate(() => Boolean(document.activeElement?.closest('[data-slot="wizard-section"]')))).toBe(true);

  await page.getByRole("button", { name: "Back", exact: true }).click();
  await expect(page.getByLabel("Name", { exact: true })).toBeFocused();
});

// The first field gets the cursor, not a button of the editor toolbar that comes before it in the page.
test("the field of the Content step has the cursor, not a button of the editor toolbar", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await openWizard(page);
  await page.getByRole("button", { name: "Next", exact: true }).click();
  await expect(editor(page)).toBeFocused();
});

test("Next is blocked while the step is invalid, and the field with the error has the cursor", async ({ page }, testInfo) => {
  const api = await useStubApi(page, testInfo);
  await page.goto(NEW);
  await hydrated(page.getByRole("button", { name: "Next", exact: true }));

  await page.getByRole("button", { name: "Next", exact: true }).click();
  await expect(page.getByText("Name is required")).toBeVisible();
  await expect(page.getByLabel("Name", { exact: true })).toBeFocused();
  await expect(page.getByRole("button", { name: "Save" })).toHaveCount(0);

  await page.getByLabel("Name", { exact: true }).fill("Not Valid");
  await page.getByRole("button", { name: "Next", exact: true }).click();
  await expect(page.getByText("Lowercase letters, numbers, hyphens only.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Save" })).toHaveCount(0);
  expect(await api.writes()).toEqual([]);
});

test("a submit with an error in an earlier step goes back to that step", async ({ page }, testInfo) => {
  const api = await useStubApi(page, testInfo);
  await openWizard(page);
  await page.getByRole("button", { name: "Next", exact: true }).click();
  const content = editor(page);
  await expect(content).toBeVisible();
  await content.click();
  await page.keyboard.type("Speak calmly.");

  // The screens cannot reach a bad value of an earlier step (Next checks each step), so the value is set in the form itself.
  await page.locator("form").evaluate((form) => {
    const key = Object.keys(form).find((k) => k.startsWith("__reactFiber$"))!;
    type Fiber = { return: Fiber | null; memoizedProps?: { value?: { form?: { setValue(name: string, value: string): void } } } };
    for (let fiber = (form as unknown as Record<string, Fiber>)[key]; fiber; fiber = fiber.return!) {
      const target = fiber.memoizedProps?.value?.form;
      if (target?.setValue) return target.setValue("basics.name", "Bad Name");
    }
    throw new Error("the form of the wizard was not found");
  });
  await page.getByRole("button", { name: "Save" }).click();

  await expect(page.getByText("Lowercase letters, numbers, hyphens only.")).toBeVisible();
  await expect(page.getByLabel("Name", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Next", exact: true })).toBeVisible();
  expect(await api.writes()).toEqual([]);
});
