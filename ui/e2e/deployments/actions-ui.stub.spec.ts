// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test } from "@playwright/test";
import { fleetBoard, OWNER, REPORTER, revokedRollout, stub, type Call } from "./support/stub";
import { ACCOUNT } from "./support/stub";

// Steering a rollout from the screen: what each action says before it is pressed, what it sends, and what the person is
// told afterwards, including a refusal because the screen was stale.

const DEV = `/workspace/${ACCOUNT}/deployments/a-support/dev`;
const ACC = "22222222-2222-4222-8222-222222222222";

function prodCanary() {
  const dev = fleetBoard["a-support/dev"] as { spec: unknown; status: Record<string, unknown> };
  return { ...dev, environment: "prod" };
}

test("an owner sees every action with what it will do, before pressing any", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard, role: OWNER });
  await page.goto(DEV);
  const actions = page.getByRole("region", { name: "Actions" });
  for (const label of ["Advance to 100% now", "Pause", "Make v3 stable now", "Stop and keep v2"]) {
    await expect(actions.getByRole("button", { name: label })).toBeEnabled();
  }
  await expect(actions).toContainText("Skips the rest of the 25% step");
  await expect(actions).toContainText("Conversations that already started keep their release");
});

test("pausing sends the same plan paused, with the generation the person saw, and says it is paused", async ({ page }) => {
  const calls: Call[] = [];
  await stub(page, { rollouts: fleetBoard, calls });
  await page.goto(DEV);
  await page.getByRole("button", { name: "Pause" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Paused." })).toBeVisible();
  expect(calls).toHaveLength(1);
  expect(calls[0].method).toBe("PUT");
  expect(calls[0].path).toBe(`/api/v1/accounts/${ACC}/agents/a-support/environments/dev/rollout`);
  expect(calls[0].body).toMatchObject({ expectedGeneration: "3", spec: { version: 3, paused: true, strategy: { type: "canary" } } });
});

test("a hard action asks first, says what it does, and sends nothing until confirmed", async ({ page }) => {
  const calls: Call[] = [];
  await stub(page, { rollouts: fleetBoard, calls });
  await page.goto(DEV);

  await page.getByRole("button", { name: "Advance to 100% now" }).click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toContainText("v3 serves 100% of new conversations at once");
  await expect(dialog).toContainText("Based on change 3");
  await expect(dialog.getByRole("button", { name: "Cancel" })).toBeFocused(); // the safe answer holds the focus
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  expect(calls).toHaveLength(0);

  await page.getByRole("button", { name: "Advance to 100% now" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Confirm" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Advanced." })).toBeVisible();
  expect(calls).toEqual([{ method: "POST", path: `/api/v1/accounts/${ACC}/agents/a-support/environments/dev/rollout:advance`, body: { expectedGeneration: "3" } }]);
});

test("stopping goes back to the stable version, named in the question", async ({ page }) => {
  const calls: Call[] = [];
  await stub(page, { rollouts: fleetBoard, calls });
  await page.goto(DEV);
  await page.getByRole("button", { name: "Stop and keep v2" }).click();
  await expect(page.getByRole("alertdialog")).toContainText("v3 stops serving new conversations and v2 serves all of them");
  await page.getByRole("alertdialog").getByRole("button", { name: "Confirm" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Stopped." })).toBeVisible();
  expect(calls[0].body).toMatchObject({ spec: { version: 2, paused: false }, expectedGeneration: "3" });
});

test("a role that may not deploy sees the actions disabled with the permission it lacks", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard, role: REPORTER });
  await page.goto(DEV);
  const actions = page.getByRole("region", { name: "Actions" });
  await expect(actions.getByRole("button", { name: "Pause" })).toBeDisabled();
  await expect(actions).toContainText("Needs the permission agents.deploy; your role (reporter) does not hold it.");
});

test("in production a change of what runs says it needs approval and is sent for approval", async ({ page }) => {
  const calls: Call[] = [];
  await stub(page, { rollouts: { ...fleetBoard, "a-support/prod": prodCanary() }, calls, promotion: "pr_7" });
  await page.goto(`/workspace/${ACCOUNT}/deployments/a-support/prod`);
  const actions = page.getByRole("region", { name: "Actions" });
  await expect(actions.getByRole("listitem").filter({ hasText: "Make v3 stable now" })).toContainText("needs approval");
  await expect(actions.getByRole("listitem").filter({ hasText: "Stop and keep v2" })).not.toContainText("needs approval");
  await actions.getByRole("button", { name: "Make v3 stable now" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Send for approval" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Sent for approval as promotion pr_7" })).toBeVisible();
  expect(calls[0].body).toMatchObject({ spec: { version: 3, paused: false } });
});

test("a stale screen is refused, the person is told, and the screen reads the current state again", async ({ page }) => {
  const reads = { rollout: 0 };
  await stub(page, { rollouts: fleetBoard, reads, writeRefusal: { status: 409, message: "dev is at generation 4, not 3: reload and try again" } });
  await page.goto(DEV);
  await expect.poll(() => reads.rollout).toBeGreaterThan(0);
  const before = reads.rollout;
  await page.getByRole("button", { name: "Pause" }).click();
  await expect(page.getByRole("alert").filter({ hasText: "changed while you were looking" })).toBeVisible();
  await expect.poll(() => reads.rollout).toBeGreaterThan(before);
});

test("a refusal by the role is shown with the server's words, and going back offers the earlier version", async ({ page }) => {
  const calls: Call[] = [];
  await stub(page, { rollouts: fleetBoard, calls, writeRefusal: { status: 403, message: "your role (developer) does not hold deployments.manage" } });
  await page.goto(`/workspace/${ACCOUNT}/deployments/a-support/prod`);
  await page.getByRole("button", { name: "Go back to v1" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Confirm" }).click();
  await expect(page.getByRole("alert").filter({ hasText: "Your role may not do this" })).toContainText("deployments.manage");
  expect(calls[0]).toMatchObject({ method: "POST", path: `/api/v1/accounts/${ACC}/agents/a-support/environments/prod:rollback`, body: { expectedGeneration: "3" } });
});

test("the top of the page leads with what is going on and the one action worth taking, and steps aside for the rest", async ({ page }) => {
  const dev = fleetBoard["a-support/dev"] as { status: { observations: unknown[] } };
  const confirmed = (id: string) => ({ fleetId: id, generation: "3", phase: "Ready", digest: "sha256:" + "a".repeat(64), message: "", candidateDigest: "sha256:" + "b".repeat(64), candidatePercent: 25 });
  const waitingForYou = { ...dev, status: { ...dev.status, nextStepAt: null, observations: [confirmed("us-dev"), confirmed("eu-dev")] } };
  await stub(page, { rollouts: { ...fleetBoard, "a-support/dev": waitingForYou } });
  await page.goto(DEV);

  const hero = page.getByRole("region", { name: "Rolling out v3: this step is waiting for you" });
  await expect(hero).toContainText("Step 2 of 3");
  await expect(hero).toContainText("Recommended. Every fleet confirmed 25% and the release is healthy.");
  await expect(hero.getByRole("button", { name: "Advance to 100% now" })).toBeVisible();
  // The two readings are still there, as the second line and not the first.
  await expect(hero).toContainText("Fleets");
  await expect(hero).toContainText("Health");
});

test("a failing release leads with the problem and the safe way out is the highlighted one", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(`/workspace/${ACCOUNT}/deployments/a-billing/dev`);
  const hero = page.getByRole("region", { name: "Needs attention: v2 is failing" });
  await expect(hero).toContainText("no replica is ready");
  await expect(hero.getByRole("button", { name: "Go back to v1" })).toBeVisible();
});

test("the message after an action can be dismissed, and a screen reader is not told the age of the reading every second", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard });
  await page.goto(DEV);
  await page.getByRole("button", { name: "Pause" }).click();
  const done = page.getByRole("status").filter({ hasText: "Paused." });
  await expect(done).toBeVisible();
  await done.getByRole("button", { name: "Dismiss this message" }).click();
  await expect(done).toBeHidden();
  const live = await page.evaluate(() => [...document.querySelectorAll("[aria-live]")].map((e) => e.textContent ?? ""));
  expect(live.some((t) => /Updated/.test(t))).toBe(false);
});

test("Stop serving asks first, says nothing is served until a version is applied, and sends the revoke action with the generation seen", async ({ page }) => {
  const calls: Call[] = [];
  await stub(page, { rollouts: fleetBoard, calls });
  await page.goto(DEV);

  await page.getByRole("button", { name: "Stop serving" }).click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toContainText("Nothing is served until a version is applied again");
  await expect(dialog).toContainText("Based on change 3");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  expect(calls).toHaveLength(0);

  await page.getByRole("button", { name: "Stop serving" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Confirm" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Stopped serving." })).toBeVisible();
  expect(calls).toEqual([{ method: "POST", path: `/api/v1/accounts/${ACC}/agents/a-support/environments/dev/rollout:revoke`, body: { expectedGeneration: "3" } }]);
});

test("a role that may not manage deployments sees Stop serving disabled with the permission it lacks", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard, role: { role: "developer", permissions: ["agents.deploy", "deployments.read", "agents.read"] } });
  await page.goto(DEV);
  const actions = page.getByRole("region", { name: "Actions" });
  await expect(actions.getByRole("button", { name: "Stop serving" })).toBeDisabled();
  await expect(actions).toContainText("deployments.manage");
});

test("a revoked rollout shows that it is stopped and offers no Stop", async ({ page }) => {
  await stub(page, { rollouts: { "a-support/dev": revokedRollout() } });
  await page.goto(DEV);
  await expect(page.getByRole("heading", { name: "Stopped: nothing runs here" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Stop serving" })).toHaveCount(0);
  await expect(page.getByRole("region", { name: "Actions" })).toContainText("This environment no longer serves the agent.");
});

test("a stale Stop is refused, the person is told, and nothing is stopped", async ({ page }) => {
  await stub(page, { rollouts: fleetBoard, writeRefusal: { status: 409, message: "rollout is at generation 5, not 3" } });
  await page.goto(DEV);
  await page.getByRole("button", { name: "Stop serving" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Confirm" }).click();
  await expect(page.getByRole("alert").filter({ hasText: "changed while you were looking" })).toBeVisible();
});
