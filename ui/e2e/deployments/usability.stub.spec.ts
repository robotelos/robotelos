// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test, type Page } from "@playwright/test";
import { createMock } from "../../usability/mock-api.mjs";

// The three tasks of the usability test (usability/README.md), run by a script against the same stand-in API that a
// moderated session uses. This is not a user test: no person is involved. It measures what a script can: whether the
// answer is on the first screen, how many actions a task takes, how many Tab presses a keyboard user needs, and whether
// the first screen speaks in the system's words. It keeps the people-free part of the test honest, so that the sessions
// with people can spend their time on what only people can show.

test.describe.configure({ mode: "serial" });

let mock: ReturnType<typeof createMock>;
let api: number;
test.beforeAll(async () => { mock = createMock(); api = await mock.listen(); });
test.afterAll(async () => { await mock.close(); });

async function route(page: Page) {
  await page.route("**/api/**", async (r) => {
    const req = r.request();
    const u = new URL(req.url());
    const res = await fetch(`http://127.0.0.1:${api}${u.pathname}${u.search}`, { method: req.method(), headers: { "content-type": "application/json" }, body: req.method() === "GET" ? undefined : req.postData() ?? undefined });
    await r.fulfill({ status: res.status, contentType: "application/json", body: await res.text() });
  });
}

async function startTask(page: Page, id: number) {
  const task = mock.tasks.find((t) => t.id === id)!;
  await fetch(`http://127.0.0.1:${api}/__start/${id}`, { redirect: "manual" });
  await route(page);
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.goto(task.start);
}

// Words of the system that a person who did not build it should not meet on the first screen of a task.
const insider = [/\bgeneration\b/i, /\bdigest\b/i, /\breconcil/i, /\bobserved\b/i, /sha256/i, /\bphase\b/i];

async function firstScreenText(page: Page): Promise<string> {
  return page.locator("body").innerText();
}

test("task 1: the failing agent and its reason are on the first screen, without a click, and first", async ({ page }) => {
  await startTask(page, 1);
  const first = page.getByRole("article").first();
  await expect(first).toContainText("billing");
  await expect(first).toContainText("Failing in dev: no replica is ready");
  // The answer is the name of the agent and the sentence about it; the card below it may continue past the fold.
  const verdict = (await first.getByText("Failing in dev: no replica is ready").boundingBox())!;
  expect(verdict.y + verdict.height, "the answer is above the fold of a 1280x720 screen").toBeLessThan(720);
  expect(await firstScreenText(page)).not.toMatch(new RegExp(insider.map((r) => r.source).join("|"), "i"));
});

test("task 2: the rollout page says where it is, what it waits for and that no action is needed", async ({ page }) => {
  await startTask(page, 2);
  const hero = page.getByRole("region", { name: /Rolling out v3/ });
  await expect(hero).toContainText("25%");
  await expect(hero).toContainText("eu-dev");
  await expect(hero.getByRole("button")).toHaveCount(0); // nothing is recommended: waiting is the answer
  const box = (await hero.boundingBox())!;
  expect(box.y + box.height).toBeLessThan(720);
  expect(await firstScreenText(page)).not.toMatch(new RegExp(insider.map((r) => r.source).join("|"), "i"));
  // The state of the task is untouched: a person who only reads changes nothing.
  expect(mock.state.log.filter((e) => e.kind === "write")).toHaveLength(0);
});

test("task 3: stopping a failing release takes two actions, within a few Tab stops, and says what happens to running conversations", async ({ page }) => {
  await startTask(page, 3);
  const hero = page.getByRole("region", { name: /v3 is failing/ });
  await expect(hero).toContainText("error rate above 5%");
  const stop = hero.getByRole("button", { name: "Stop and keep v2" });
  await expect(stop).toBeVisible(); // the way out is the primary action, in the first screen

  // A keyboard user reaches it within a few Tab stops of the top of the page.
  await page.locator("body").click({ position: { x: 1, y: 1 } });
  let tabs = 0;
  while (tabs < 30) {
    await page.keyboard.press("Tab");
    tabs++;
    if (await stop.evaluate((el) => el === document.activeElement)) break;
  }
  expect(tabs, "Tab presses from the top of the page to the recommended action").toBeLessThanOrEqual(20);

  await stop.click(); // action 1
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toContainText("already started keep their release");
  await dialog.getByRole("button", { name: "Confirm" }).click(); // action 2
  await expect(page.getByRole("region", { name: /v2 runs everywhere/ })).toBeVisible();
  expect(mock.state.log.filter((e) => e.kind === "write").map((e) => e.detail)).toEqual([expect.stringContaining('"version":2')]);
});

test("the facilitator page lists the tasks and the log can be taken away", async ({ page }) => {
  await page.goto(`http://127.0.0.1:${api}/__facilitator`);
  for (const t of mock.tasks) await expect(page.getByText(t.prompt)).toBeVisible();
  const csv = await (await fetch(`http://127.0.0.1:${api}/__log.csv`)).text();
  expect(csv.split("\n")[0]).toBe("seconds,task,kind,detail");
  expect(csv).toContain("task-start");
});
