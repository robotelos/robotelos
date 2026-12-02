// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { fleetBoard, stub } from "./support/stub";
import { ACCOUNT } from "./support/stub";

// The Deployments board and the rollout screen against a stubbed Platform API. They show state and change nothing.

test("the board shows what runs where, with sync and health apart and a rollout in progress", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);

  await expect(page.getByRole("heading", { name: "Deployments", level: 1 })).toBeVisible();
  const support = page.getByRole("article", { name: "support" });
  await expect(support).toBeVisible();
  await expect(support).toContainText("latest v3");
  const supportDev = support.getByRole("link", { name: "support in dev" });
  await expect(supportDev).toContainText("v2");
  // A candidate that fleets are still taking over is rolling out, not a fault.
  await expect(supportDev).toContainText("Rolling out");
  await expect(supportDev).not.toContainText("Out of sync");
  await expect(supportDev).toContainText("Healthy");
  await expect(supportDev).toContainText("1 of 2 fleets");
  await expect(supportDev).toContainText("v3 at 25% · step 2 of 3");
  await expect(support).toContainText("Rolling out v3 in dev at 25%");
  await expect(support.getByRole("link", { name: "support in prod" })).toContainText("Synced");

  const billing = page.getByRole("article", { name: "billing" });
  await expect(billing).toContainText("Degraded");
  await expect(billing).toContainText("Failing in dev: no replica is ready");
  await expect(page.getByRole("article", { name: "triage" })).toContainText("Not deployed anywhere yet");

  // What needs a person comes first, and the board says it once, in words.
  await expect(page.getByRole("article")).toHaveText([/billing/, /support/, /triage/]);

  const summary = page.getByRole("region", { name: "Summary" });
  await expect(summary.getByRole("button", { name: /Degraded/ })).toContainText("1");
  await expect(summary.getByRole("button", { name: /Rolling out/ })).toContainText("1");
  await expect(summary.getByRole("button", { name: /Need attention/ })).toContainText("agents");
});

test("filters and search narrow the board, and the table view shows the same cells", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  await expect(page.getByRole("article")).toHaveCount(3);

  await page.getByRole("button", { name: "Degraded", exact: true }).first().click();
  await expect(page.getByRole("article")).toHaveCount(1);
  await expect(page.getByRole("article", { name: "billing" })).toBeVisible();

  await page.getByRole("group", { name: "Filter" }).getByRole("button", { name: "All" }).click();
  await page.getByRole("searchbox", { name: "Search agents" }).fill("tri");
  await expect(page.getByRole("article")).toHaveCount(1);
  await expect(page.getByRole("article", { name: "triage" })).toBeVisible();

  await page.getByRole("searchbox", { name: "Search agents" }).fill("nothing like it");
  await expect(page.getByRole("heading", { name: "Nothing matches" })).toBeVisible();
  await page.getByRole("button", { name: "Show all" }).click();

  await page.getByRole("group", { name: "View" }).getByRole("button", { name: "Table" }).click();
  await expect(page.getByRole("table")).toBeVisible();
  await expect(page.getByRole("row", { name: /support/ })).toContainText("Rolling out");
});

test("a cell leads to the rollout of that agent in that environment", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  await page.getByRole("link", { name: "support in dev" }).click();
  await expect(page).toHaveURL(new RegExp(`/workspace/${ACCOUNT}/deployments/a-support/dev$`));
  await expect(page.getByRole("heading", { name: "support in Dev", level: 1 })).toBeVisible();
});

test("the rollout screen shows the plan, the traffic, why it waits and what each fleet confirms", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments/a-support/dev`);

  const steps = page.getByRole("list", { name: "Canary steps" }).getByRole("listitem");
  await expect(steps).toHaveCount(3);
  await expect(steps.nth(0)).toContainText("Done");
  await expect(steps.nth(1)).toHaveAttribute("aria-current", "step");
  await expect(steps.nth(1)).toContainText("25%");
  await expect(steps.nth(2)).toContainText("then you decide");

  await expect(page.getByRole("img", { name: "New conversations: release 2 75%, release 3 25%" })).toBeVisible();
  await expect(page.getByText("A conversation keeps the release it started on.")).toBeVisible();

  const hero = page.getByRole("region", { name: "Rolling out v3 to 25% of new conversations" });
  await expect(hero).toContainText("Step 2 of 3");
  await expect(hero).toContainText("Waiting for fleet eu-dev to confirm 25%.");
  await expect(hero).toContainText(/Next step in [67] min\./);

  const fleets = page.getByRole("table");
  await expect(fleets.getByRole("row", { name: /us-dev/ })).toContainText("v3 for 25%, v2 for the rest");
  await expect(fleets.getByRole("row", { name: /eu-dev/ })).toContainText("v3 for 5%, should be 25%");

  await page.getByText("Use the terminal instead").click();
  await expect(page.getByText("robotelos advance rollout support/dev --generation 3")).toBeVisible();
  await expect(page.getByRole("heading", { name: "What happened" })).toBeVisible();
  await expect(page.getByText("us-dev reported Ready")).toBeVisible();
  await expect(page.getByText("Deployed v3 (applying)")).toBeVisible();
});

test("a rollout with only a stable version says so, and nothing deployed offers the way to release", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments/a-support/prod`);
  await expect(page.getByText("Only v2 runs here. No rollout is in progress.")).toBeVisible();
  await expect(page.getByRole("region", { name: "v2 runs everywhere" })).toBeVisible();

  await page.goto(`/workspace/${ACCOUNT}/deployments/a-triage/dev`);
  await expect(page.getByRole("heading", { name: "Nothing is deployed to dev" })).toBeVisible();
  await expect(page.getByText("robotelos apply -f rollout.yaml")).toBeVisible();
});

test("a degraded rollout says it is held by health", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments/a-billing/dev`);
  await expect(page.getByRole("region", { name: "Needs attention: v2 is failing" })).toContainText("no replica is ready");
});

test("every state has a sentence: no agents, a failing control plane, an unknown agent", async ({ page }) => {
  await stub(page, { agentsList: [] });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  await expect(page.getByRole("heading", { name: "No agents yet" })).toBeVisible();

  await page.unrouteAll();
  await stub(page, { failBoard: true });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  await expect(page.getByText("the control plane is unreachable")).toBeVisible();

  await page.unrouteAll();
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments/a-ghost/dev`);
  await expect(page.getByRole("heading", { name: "Agent not found" })).toBeVisible();
});

test("the project navigation has a Deployments entry that is current on the board", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments`);
  // The workspace menu groups Deployments and Fleets under "Distribution"; the entry of the area is current, and so is
  // Deployments in the menu of the area.
  const area = page.locator("[data-sidebar=menu-button]", { hasText: "Distribution" });
  await expect(area).toHaveAttribute("data-active", "true");
  await expect(page.locator("[data-sidebar=menu-button]", { hasText: "Agents" })).toHaveAttribute("data-active", "false");
  await expect(page.getByRole("link", { name: "Deployments" }).first()).toHaveAttribute("aria-current", "page");
});
