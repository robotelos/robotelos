// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { ACCOUNT, fleetBoard, stub } from "./support/stub";

// A screen reads again by itself only while something on it is still changing; at rest it reads when it opens, when the
// person returns to it and when asked. The clock of the page is faked, so no test waits for real seconds.

const resting = { "a-support/prod": fleetBoard["a-support/prod"] };

test("a board at rest makes no further request, however long it stays open", async ({ page }) => {
  const reads = { rollout: 0 };
  await page.clock.install();
  await stub(page, { rollouts: resting, reads });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  await expect(page.getByRole("article", { name: "support" })).toBeVisible();
  const afterOpen = reads.rollout;
  expect(afterOpen).toBeGreaterThan(0);
  await page.clock.runFor(60_000);
  expect(reads.rollout).toBe(afterOpen);
  await expect(page.getByRole("switch", { name: /refresh/i })).toHaveCount(0);
  await expect(page.getByRole("checkbox", { name: /refresh/i })).toHaveCount(0);
});

test("a board with something moving reads again every 15 seconds", async ({ page }) => {
  const reads = { rollout: 0 };
  await page.clock.install();
  await stub(page, { rollouts: fleetBoard, reads });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  await expect(page.getByRole("article", { name: "support" })).toBeVisible();
  const afterOpen = reads.rollout;
  await page.clock.runFor(16_000);
  await expect.poll(() => reads.rollout).toBeGreaterThan(afterOpen);
});

test("Refresh now reads once at rest", async ({ page }) => {
  const reads = { rollout: 0 };
  await stub(page, { rollouts: resting, reads });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  await expect(page.getByRole("article", { name: "support" })).toBeVisible();
  const afterOpen = reads.rollout;
  await page.getByRole("button", { name: "Refresh now" }).click();
  await expect.poll(() => reads.rollout).toBeGreaterThan(afterOpen);
});

test("coming back to the window reads again only when the reading is old", async ({ page }) => {
  const reads = { rollout: 0 };
  await page.clock.install();
  await stub(page, { rollouts: resting, reads });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  await expect(page.getByRole("article", { name: "support" })).toBeVisible();
  const afterOpen = reads.rollout;
  await page.clock.runFor(3_000);
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await page.clock.runFor(100);
  expect(reads.rollout).toBe(afterOpen); // a reading of three seconds is fresh

  await page.clock.runFor(12_000);
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect.poll(() => reads.rollout).toBeGreaterThan(afterOpen);
});

test("the rollout page reads again every 5 seconds while a rollout is in progress and stops when it has settled", async ({ page }) => {
  const reads = { rollout: 0 };
  await page.clock.install();
  await stub(page, { rollouts: fleetBoard, reads });
  await page.goto(`/workspace/${ACCOUNT}/deployments/a-support/dev`);
  await expect(page.getByText(/^Updated /)).toBeVisible();
  const afterOpen = reads.rollout;
  await page.clock.runFor(6_000);
  await expect.poll(() => reads.rollout).toBeGreaterThan(afterOpen);

  await page.goto(`/workspace/${ACCOUNT}/deployments/a-support/prod`);
  await expect(page.getByText(/^Updated /)).toBeVisible();
  const settled = reads.rollout;
  await page.clock.runFor(30_000);
  expect(reads.rollout).toBe(settled);
});
