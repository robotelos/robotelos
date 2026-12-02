// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test, type Page } from "@playwright/test";
import { fleetBoard, stub } from "./support/stub";
import { ACCOUNT } from "./support/stub";

// Dark is the default, light is a choice that lasts, and the language follows the browser unless a person chose one.

/** How light a colour of an element is, 0 (black) to 1 (white): read through a canvas, so the format the browser reports does not matter. */
async function lightness(page: Page, selector: string): Promise<number> {
  return page.locator(selector).first().evaluate((el) => {
    const c = document.createElement("canvas").getContext("2d")!;
    c.fillStyle = getComputedStyle(el).backgroundColor;
    c.fillRect(0, 0, 1, 1);
    const [r, g, b] = c.getImageData(0, 0, 1, 1).data;
    return (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255;
  });
}

test("the screens are dark by default, from the first paint, and the choice of light lasts", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  await expect(page.locator("html")).toHaveClass(/\bdark\b/);
  expect(await lightness(page, "div.bg-background")).toBeLessThan(0.2);
  await expect(page.getByRole("article", { name: "billing" })).toBeVisible();
  expect(await lightness(page, "[role=article]")).toBeLessThan(0.2);

  // The page has no switch of its own; a person's choice of light is what next-themes keeps under "theme".
  await page.evaluate(() => localStorage.setItem("theme", "light"));
  await page.reload();
  await expect(page.locator("html")).toHaveClass(/\blight\b/);
  expect(await lightness(page, "div.bg-background")).toBeGreaterThan(0.8);
  await expect(page.getByRole("article", { name: "billing" })).toBeVisible();
  expect(await lightness(page, "[role=article]")).toBeGreaterThan(0.8);

  await page.reload();
  await expect(page.locator("html")).toHaveClass(/\blight\b/);
  await page.evaluate(() => localStorage.setItem("theme", "dark"));
  await page.reload();
  await expect(page.locator("html")).toHaveClass(/\bdark\b/);
});

test("a dialog and the form fields are dark too", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments/a-billing/dev`);
  await page.getByRole("button", { name: /^Go back to v1/ }).first().click();
  await expect(page.getByRole("alertdialog")).toBeVisible();
  expect(await lightness(page, "[role=alertdialog]")).toBeLessThan(0.2);
  await page.getByRole("button", { name: "Cancel" }).click();
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  await expect(page.getByRole("searchbox", { name: "Search agents" })).toBeVisible();
  expect(await lightness(page, "input[type=search]")).toBeLessThan(0.2);
});

// The language is the application's own: its `lang` cookie (the person's choice in the application), else the default, English.
test.describe("the application in German", () => {
  test.beforeEach(async ({ context, baseURL }) => {
    await context.addCookies([{ name: "lang", value: "de", url: baseURL! }]);
  });

  test("the board and the frame around it speak German", async ({ page }) => {
    await stub(page, { rollouts: fleetBoard });
    await page.goto(`/workspace/${ACCOUNT}/deployments`);
    await expect(page.getByText(/3 Agents · \d laufende Deployments · das Dringendste zuerst/)).toBeVisible();
    await expect(page.getByRole("article", { name: "billing" })).toContainText("Fehler in dev: no replica is ready");
    await expect(page.getByRole("button", { name: "Warten auf Freigabe" }).first()).toBeVisible();
    await expect(page.locator("html")).toHaveClass(/\bdark\b/);
    await expect(page.locator("[data-sidebar=menu-button]", { hasText: "Agenten" })).toBeVisible(); // the sidebar of the frame
  });

  test("the rollout page is German in its sentences, its plan and its confirmation", async ({ page }) => {
    await stub(page, { rollouts: fleetBoard });
    await page.goto(`/workspace/${ACCOUNT}/deployments/a-support/dev`);
    await expect(page.getByRole("region", { name: /v3 wird für 25% der neuen Konversationen ausgerollt/ })).toContainText("Warten, dass Fleet eu-dev 25% bestätigt.");
    await expect(page.getByRole("list", { name: "Canary-Schritte" })).toContainText("Beginnt gegen");
    await expect(page.getByRole("list", { name: "Canary-Schritte" })).toContainText("wartet dann 10m");
    await page.getByRole("button", { name: "Stoppen und v2 behalten" }).first().click();
    await expect(page.getByRole("alertdialog")).toContainText("Bereits begonnene Konversationen behalten ihr Release.");
    await expect(page.getByRole("button", { name: "Abbrechen" })).toBeFocused();
  });
});
