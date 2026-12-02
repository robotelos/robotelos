// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { expect, test, type Page } from "@playwright/test";
import { ACCOUNT, hydrated, useStubApi } from "../support/stub";

// The list filters and the pager (components/app/table-filters.tsx, table-url-state.ts, data-table.tsx) on the agents list.
// The list is loaded on the server from the stand-in Control API: 25 agents, 10 to a page; odd numbers are team agents,
// even ones personal, every third one is in the category "testing". The URL holds the state of the list.

const LIST = `/workspace/${ACCOUNT}/agents`;
const PAUSE_MS = 300;

// The first search field of the page is the name filter (its label is the placeholder).
const search = (page: Page) => page.getByRole("searchbox").first();
const category = (page: Page) => page.getByRole("searchbox", { name: "e.g. testing, support" });
const scope = (page: Page) => page.getByRole("combobox", { name: "Scope" });
const params = (page: Page) => Object.fromEntries(new URL(page.url()).searchParams);

async function open(page: Page, testInfo: import("@playwright/test").TestInfo, query = "") {
  await useStubApi(page, testInfo);
  // The first request of a route makes the dev server compile it; do that before the page is used.
  await page.request.get(LIST + query);
  await page.goto(LIST + query);
  await expect(page.getByRole("heading", { name: "Agents", level: 1 })).toBeVisible();
  await hydrated(search(page));
}

/** The page with a clock that stands still, so that the pause of the typing is crossed only by the spec. */
async function openWithClock(page: Page, testInfo: import("@playwright/test").TestInfo, query = "") {
  await page.clock.install();
  await open(page, testInfo, query);
  await page.clock.pauseAt(new Date(Date.now() + 60_000));
}

test("typing writes the filter into the URL after the pause, not before", async ({ page }, testInfo) => {
  await openWithClock(page, testInfo);

  await search(page).pressSequentially("agent-1");
  await page.clock.runFor(PAUSE_MS - 50);
  expect(params(page)).toEqual({});
  await page.clock.runFor(100);
  await expect.poll(() => params(page)).toEqual({ query: "agent-1" });
  // The server read the parameter: agent-10 to agent-19 are the ten matches.
  await expect(page.getByRole("link", { name: "agent-10" })).toBeVisible();
  await expect(page.getByRole("link", { name: "agent-05" })).toHaveCount(0);
});

test("Enter writes the filter at once", async ({ page }, testInfo) => {
  await openWithClock(page, testInfo);

  await search(page).fill("agent-07");
  await search(page).press("Enter");
  await expect.poll(() => params(page)).toEqual({ query: "agent-07" });
  await expect(page.getByRole("link", { name: "agent-07" })).toBeVisible();
});

test("a select changed during the typing pause and the text typed both stay in the URL", async ({ page }, testInfo) => {
  await openWithClock(page, testInfo);

  await search(page).pressSequentially("agent");
  await scope(page).click();
  await page.getByRole("option", { name: "Team" }).click();
  await expect.poll(() => params(page)).toEqual({ scope: "team" });
  // The pause ends after the select has written its value: the text is added to it, it does not replace it.
  await page.clock.runFor(PAUSE_MS + 50);
  await expect.poll(() => params(page)).toEqual({ scope: "team", query: "agent" });
  await expect(search(page)).toHaveValue("agent");
  await expect(scope(page)).toContainText("Team");
});

test("Escape clears the text filter and its parameter", async ({ page }, testInfo) => {
  await open(page, testInfo, "?query=agent-07&scope=team");
  await expect(search(page)).toHaveValue("agent-07");

  await search(page).press("Escape");
  await expect(search(page)).toHaveValue("");
  await expect.poll(() => params(page)).toEqual({ scope: "team" });
});

test("Clear filters removes every filter and the page", async ({ page }, testInfo) => {
  await open(page, testInfo, "?query=agent&scope=team&category=s&page=2");
  const clear = page.getByRole("button", { name: "Clear filters" });
  await expect(clear).toBeVisible();
  await expect(page.getByText("Page 2 of")).toBeVisible();

  await clear.click();
  await expect.poll(() => params(page)).toEqual({});
  await expect(search(page)).toHaveValue("");
  await expect(category(page)).toHaveValue("");
  await expect(clear).toHaveCount(0);
});

test("a filter change starts again at the first page", async ({ page }, testInfo) => {
  await open(page, testInfo, "?page=2&scope=team");
  await expect(page.getByText("Page 2 of 2")).toBeVisible();

  await search(page).fill("agent-1");
  await search(page).press("Enter");
  await expect.poll(() => params(page)).toEqual({ scope: "team", query: "agent-1" });

  // The select drops the page as well.
  await page.goto(`${LIST}?page=2`);
  await hydrated(scope(page));
  await scope(page).click();
  await page.getByRole("option", { name: "Personal" }).click();
  await expect.poll(() => params(page)).toEqual({ scope: "personal" });
});

test("the pager links keep the filters", async ({ page }, testInfo) => {
  await open(page, testInfo, "?scope=team&query=agent");
  await expect(page.getByText("Page 1 of 2")).toBeVisible();
  const pager = page.getByRole("navigation", { name: "Pagination" });

  await expect(pager.getByRole("link", { name: "Next page" })).toHaveAttribute("href", /^[^?]*\?(?=.*scope=team)(?=.*query=agent)(?=.*page=2)/);
  await expect(pager.getByRole("button", { name: "Previous page" })).toBeDisabled();
  await pager.getByRole("link", { name: "Next page" }).click();
  await expect.poll(() => params(page)).toEqual({ scope: "team", query: "agent", page: "2" });
  await expect(page.getByText("Page 2 of 2")).toBeVisible();
  await expect(pager.getByRole("button", { name: "Next page" })).toBeDisabled();
  await pager.getByRole("link", { name: "First page" }).click();
  await expect.poll(() => params(page)).toEqual({ scope: "team", query: "agent" });
});

test("a page opened with filters in the address shows them in the fields", async ({ page }, testInfo) => {
  await open(page, testInfo, "?query=agent-1&scope=personal&category=support");

  await expect(search(page)).toHaveValue("agent-1");
  await expect(category(page)).toHaveValue("support");
  await expect(scope(page)).toContainText("Personal");
});

// The agent namespace must have its own "searchPlaceholder", or the label falls back to the text of another namespace.
test("the name filter of the agents list is labelled for agents", async ({ page }, testInfo) => {
  await open(page, testInfo);
  await expect(page.getByRole("searchbox", { name: "Search agents..." })).toBeVisible();
});
