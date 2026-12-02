// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test, type Page } from "@playwright/test";
import { ACCOUNT, hydrated, useStubApi } from "../support/stub";

// The bar above every workspace page (components/app/page-top-bar.tsx, page-top-path-store.ts): the button that folds the
// sidebar and the path of the page. A page hands its path to the bar; it is drawn once, in the bar, never in the page too.
// Two pages: "new personality" (path Agents > Personalities > Create personality) and the personalities list
// (Agents > Personalities).

const NEW = `/workspace/${ACCOUNT}/personalities/new`;
const LIST = `/workspace/${ACCOUNT}/personalities`;

const path = (page: Page) => page.getByRole("navigation", { name: "Where you are" });

/** The path is in the bar, once, and nowhere else on the page. */
async function expectPathOnlyInBar(page: Page, current: string) {
  await expect(path(page)).toHaveCount(1);
  await expect(page.locator("header").getByRole("navigation", { name: "Where you are" })).toHaveCount(1);
  await expect(page.locator('[data-slot="page-header"], [data-slot="page-body"]').getByRole("navigation", { name: "Where you are" })).toHaveCount(0);
  await expect(path(page).locator('[aria-current="page"]')).toHaveText(current);
  await expect(path(page).getByText(current, { exact: true })).toHaveCount(1);
}

test("the path of the page is in the top bar, once, right after the page has loaded", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await page.goto(NEW);

  await expectPathOnlyInBar(page, "Create personality");
  await expect(path(page).getByRole("link", { name: "Personalities" })).toBeVisible();
});

test("the path changes with a client-side navigation and is still drawn once", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  // The dev server compiles a route on its first request; compile the target before the click has to wait for it.
  await page.request.get(LIST);
  await page.goto(NEW);
  await hydrated(path(page).getByRole("link", { name: "Personalities" }));
  await expectPathOnlyInBar(page, "Create personality");

  // A link of the path: the page is replaced without a reload.
  await page.evaluate(() => ((window as unknown as { kept: string }).kept = "still the same document"));
  await path(page).getByRole("link", { name: "Personalities" }).click();
  await expect(page).toHaveURL(LIST);
  await expectPathOnlyInBar(page, "Personalities");
  await expect(path(page).getByText("Create personality")).toHaveCount(0);
  expect(await page.evaluate(() => (window as unknown as { kept?: string }).kept)).toBe("still the same document");

  // And back: the path of the page before returns.
  await page.goBack();
  await expect(page).toHaveURL(NEW);
  await expectPathOnlyInBar(page, "Create personality");
});

test("the sidebar button of the bar folds and unfolds the sidebar", async ({ page }, testInfo) => {
  await useStubApi(page, testInfo);
  await page.goto(NEW);

  const fold = page.getByRole("button", { name: "Close the sidebar" });
  await hydrated(fold);
  await expect(fold).toHaveAttribute("aria-expanded", "true");
  await fold.click();

  const unfold = page.getByRole("button", { name: "Open the sidebar" });
  await expect(unfold).toHaveAttribute("aria-expanded", "false");
  await unfold.click();
  await expect(page.getByRole("button", { name: "Close the sidebar" })).toHaveAttribute("aria-expanded", "true");
});
