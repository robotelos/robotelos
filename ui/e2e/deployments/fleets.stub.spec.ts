// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { ACCOUNT, fleet, fleetBoard, seen, stub } from "./support/stub";

// The Fleets page against a stubbed Platform API: what the control plane says about each fleet's connection.

const connected = fleet("us", { connected: true, firstSeenTime: seen(3600), lastSeenTime: seen(12), agentVersion: "v0.9.1", releasesByPhase: { Ready: 2, Degraded: 1 }, pools: 2, poolsReady: 1, readyReplicas: 2 });
const silent = fleet("prod", { connected: false, lastSeenTime: seen(125), agentVersion: "v0.9.0" }, { fleetClass: "prod" });
const never = fleet("eu");

test("the page says for each fleet whether it is connected, in words and not by colour alone", async ({ page }) => {
  await stub(page, { fleets: [connected, silent, never] });
  await page.goto(`/workspace/${ACCOUNT}/fleets`);

  await expect(page.getByRole("heading", { name: "Fleets", level: 1 })).toBeVisible();
  await expect(page.getByText("1 of 3 fleets connected")).toBeVisible();

  const us = page.getByRole("row", { name: /^us:/ });
  await expect(us).toContainText("Connected");
  await expect(us).toContainText(/connected, last heard \d+ s ago/);
  await expect(us).toContainText("nonprod");
  await expect(us).toContainText("v0.9.1");
  await expect(us).toContainText("1 Degraded, 2 Ready");
  await expect(us).toContainText("1 of 2 pools ready");

  const prod = page.getByRole("row", { name: /^prod:/ });
  await expect(prod).toContainText("Not connected");
  await expect(prod).toContainText("no sign of life for 2 min");
  await expect(prod).toContainText("prod");
  await expect(prod).toContainText("no release reported");

  const eu = page.getByRole("row", { name: /^eu:/ });
  await expect(eu).toContainText("Never connected");
  await expect(eu).toContainText("never connected");
  await expect(eu.locator("time")).toHaveCount(0);

  // Each state has an icon of its own next to its word.
  await expect(us.locator("svg")).toHaveCount(1);
  await expect(prod.locator("svg")).toHaveCount(1);
  await expect(eu.locator("svg")).toHaveCount(1);
});

test("a project with no fleet gets an explanation", async ({ page }) => {
  await stub(page, { fleets: [] });
  await page.goto(`/workspace/${ACCOUNT}/fleets`);
  await expect(page.getByRole("heading", { name: "No fleet is granted to this project" })).toBeVisible();
  await expect(page.getByRole("table")).toHaveCount(0);
});

test("a failed read says so, and the page can read again", async ({ page }) => {
  await stub(page, { failFleets: true });
  await page.goto(`/workspace/${ACCOUNT}/fleets`);
  await expect(page.locator("p[role=alert]")).toContainText("Could not read the data");
  await expect(page.locator("p[role=alert]")).toContainText("the control plane is unreachable");
  await expect(page.getByRole("button", { name: "Refresh now" })).toBeEnabled();
});

test("the page reads again by itself every 30 seconds, on Refresh now and when the tab comes back", async ({ page }) => {
  const reads = { rollout: 0, fleets: 0 };
  await page.clock.install();
  await stub(page, { fleets: [connected], reads });
  await page.goto(`/workspace/${ACCOUNT}/fleets`);
  await expect(page.getByRole("row", { name: /^us:/ })).toBeVisible();
  // The development server may read twice while it compiles and mounts the page (effects run again), so count from the
  // reading the page has settled on, not from zero.
  await page.waitForLoadState("networkidle");
  const first = reads.fleets;
  expect(first).toBeGreaterThanOrEqual(1);

  await page.clock.runFor(31_000);
  await expect.poll(() => reads.fleets).toBe(first + 1);

  // A reading that is old when the window gets the focus again is read again.
  await page.clock.runFor(12_000);
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect.poll(() => reads.fleets).toBe(first + 2);

  await page.getByRole("button", { name: "Refresh now" }).click();
  await expect.poll(() => reads.fleets).toBe(first + 3);
});

test.describe("in German", () => {
  test.beforeEach(async ({ context, baseURL }) => {
    await context.addCookies([{ name: "lang", value: "de", url: baseURL! }]);
  });

  test("the page and the entry in the menu speak German", async ({ page }) => {
    await stub(page, { fleets: [connected, silent, never] });
    await page.goto(`/workspace/${ACCOUNT}/fleets`);
    await expect(page.getByText("1 von 3 Fleets verbunden")).toBeVisible();
    await expect(page.getByRole("row", { name: /^prod:/ })).toContainText("kein Lebenszeichen seit 2 min");
    await expect(page.getByRole("row", { name: /^eu:/ })).toContainText("nie verbunden");
    await expect(page.getByRole("link", { name: "Fleets" }).first()).toBeVisible();
  });
});

test("the workspace menu has Fleets next to Deployments", async ({ page }) => {
  await stub(page, { fleets: [connected] });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  const deployments = page.getByRole("link", { name: "Deployments" }).first();
  const fleets = page.getByRole("link", { name: "Fleets" }).first();
  await expect(fleets).toBeVisible();
  await expect(fleets).toHaveAttribute("href", `/workspace/${ACCOUNT}/fleets`);
  expect((await deployments.boundingBox())!.y).toBeLessThan((await fleets.boundingBox())!.y);
});

// The rollouts of fleetBoard are observed by the fleets "us-dev" and "eu-dev"; the second one is behind and not connected.
const named = [
  { id: "us-dev", name: "us", fleetClass: "nonprod", status: "active", observation: { connected: true, lastSeenTime: seen(5) } },
  { id: "eu-dev", name: "eu", fleetClass: "nonprod", status: "active", observation: { connected: false, lastSeenTime: seen(300) } },
];

test("the board names the fleet a deployment waits for and says that it is not connected", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard, fleets: named });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  const supportDev = page.getByRole("article", { name: "support" }).getByRole("link", { name: "support in dev" });
  await expect(supportDev).toContainText("1 of 2 fleets");
  await expect(supportDev).toContainText("waiting for fleet eu, which is not connected");
  // The urgency order is the one it was.
  await expect(page.getByRole("article")).toHaveText([/billing/, /support/, /triage/]);
});

test("the board still reads when the fleets cannot be read, and then names the ids", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard, failFleets: true });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  const supportDev = page.getByRole("article", { name: "support" }).getByRole("link", { name: "support in dev" });
  await expect(supportDev).toContainText("1 of 2 fleets");
  await expect(supportDev).toContainText("waiting for fleet eu-dev");
  await expect(page.locator("p[role=alert]")).toHaveCount(0);
});

test("the rollout page names the fleets, marks the one that is not connected and explains it", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard, fleets: named });
  await page.goto(`/workspace/${ACCOUNT}/deployments/a-support/dev`);
  await expect(page.getByText("Waiting for fleet eu (not connected) to confirm 25%.")).toBeVisible();
  await expect(page.getByText(/Fleet eu is not connected: no sign of life for \d+ min\./)).toBeVisible();
  const table = page.getByRole("table").first();
  await expect(table).toContainText("eu (not connected)");
  await expect(table).toContainText("us");
});
