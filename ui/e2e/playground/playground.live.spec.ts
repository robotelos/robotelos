// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type Page, expect, test } from "@playwright/test";

import { controlApi, gotoHydrated } from "../support/stack";

// The agent playground against the real stack: the real login, the Go control plane that issues the conversation token,
// and the gateway (the data plane in its gateway role, with its mock agent) that accepts that token. The agent
// list is the configured one (NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS), because the control plane of this branch serves no
// agents or rollouts yet; the page says so. The widgets-off path (a question as text) needs a gateway that handles
// capabilities.ui, which is pull request 43, so it is not tested here yet.
test.use({ testIdAttribute: "data-testid" }); // this page marks its elements data-testid; the shared config says data-test
test.describe.configure({ mode: "serial" }); // the active account is a setting of the one signed-in user

let accountId: string;
let path: string;

test.beforeEach(async ({ request, baseURL }) => {
  accountId = await controlApi(request, baseURL!).freshProject("playground");
  path = `/workspace/${accountId}/chat`;
});

const messages = (page: Page) => page.getByTestId("message");

async function openPlayground(page: Page, url = path) {
  await gotoHydrated(page, url, "[data-testid=playground-new]");
  await expect(page.getByTestId("connection")).toHaveAttribute("data-state", "open");
}

async function startConversation(page: Page) {
  await openPlayground(page);
  await page.getByTestId("playground-new").click();
  await expect(page).toHaveURL(/[?&]c=/);
  await expect(page.getByTestId("playground-input")).toBeEnabled();
}

async function say(page: Page, text: string) {
  await page.getByTestId("playground-input").fill(text);
  await page.getByTestId("playground-send").click();
}

test("a member talks to the mock agent, taps a choice and finds the conversation again after a reload", async ({ page }) => {
  await startConversation(page);
  await expect(page.getByText("NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS")).toBeVisible();

  await say(page, "hello");
  await expect(messages(page).filter({ hasText: "You said: hello" })).toHaveCount(1);

  await say(page, "pick tea,coffee,water");
  const buttons = page.getByTestId("surface-button");
  await expect(buttons).toHaveText(["tea", "coffee", "water"].map((o) => new RegExp(o, "i")));
  await buttons.filter({ hasText: /coffee/i }).click();
  await expect(page.getByTestId("answered")).toContainText(/coffee/i);
  await expect(page.getByTestId("answered")).toContainText("(ui)"); // a tap is recorded as ui
  await expect(page.getByTestId("surface-button")).toHaveCount(0); // the surface was revised: no buttons left

  const url = page.url();
  await openPlayground(page, url);
  await expect(messages(page).filter({ hasText: "You said: hello" })).toHaveCount(1);
  await expect(page.getByTestId("answered")).toContainText(/coffee/i);
  await expect(page.getByTestId("thread")).toHaveCount(1);
});

test("a conversation the person is not part of is refused and says so", async ({ page }) => {
  await openPlayground(page, `${path}?c=conv_does_not_exist`);
  await expect(page.getByTestId("playground-error")).toContainText("could not be opened");
});
