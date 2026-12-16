// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type Page, expect, test } from "@playwright/test";

import { ACCOUNT, fleetBoard, stub } from "../deployments/support/stub";
import { gatewayAvailable, gatewayMissing, mint } from "./support/protocol-server";

// The agent playground in a browser: the page, the /robocop proxy of the Next.js server and the real gateway with its mock agent
// are real; only the Control API the page reads (the agents, their rollouts, the conversation token) is a stand-in. The gateway
// is the one scripts/ui-e2e.ps1 starts (it needs PostgreSQL), so without that stack these tests skip and say why. The same page
// against the real control plane is e2e/playground/playground.live.spec.ts.
test.use({ testIdAttribute: "data-testid" }); // this page marks its elements data-testid; the shared config says data-test
test.describe.configure({ mode: "serial" }); // one gateway

test.skip(!gatewayAvailable, gatewayMissing);

const PATH = `/workspace/${ACCOUNT}/chat`;
// Two agents exist; only the mock agent is deployed. "Draft agent" has no rollout anywhere.
const agentsList = [{ id: "mock", name: "Mock agent" }, { id: "draft", name: "Draft agent" }];
const rollouts = { "mock/dev": fleetBoard["a-support/dev"] };

async function open(page: Page, url = PATH) {
  await stub(page, { agentsList, rollouts });
  // Registered after the stand-in, so it answers first; everything else falls through to it.
  await page.route("**/api/v1/accounts/*/conversation-token", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    return route.fulfill({ json: mint("par_member", ACCOUNT) });
  });
  await page.goto(url);
  await expect(page.getByTestId("connection")).toHaveAttribute("data-state", "open");
}

const say = async (page: Page, text: string) => {
  await page.getByTestId("playground-input").fill(text);
  await page.getByTestId("playground-send").click();
};
const messages = (page: Page) => page.getByTestId("message");

test("only an agent that is deployed is offered, and a conversation with it works", async ({ page }) => {
  await open(page);
  await expect(page.getByTestId("playground-agent").locator("option")).toHaveText(["Mock agent"]);
  await page.getByTestId("playground-new").click();
  await expect(page).toHaveURL(/[?&]c=/);
  await expect(page.getByTestId("playground-input")).toBeEnabled();

  await say(page, "hello");
  await expect(messages(page).filter({ hasText: "hello" }).first()).toHaveAttribute("data-mine", "true");
  await expect(messages(page).filter({ hasText: "You said: hello" })).toHaveCount(1);
});

test("a choice is a widget, a tap answers it as ui, and a reload shows the same conversation", async ({ page }) => {
  await open(page);
  await page.getByTestId("playground-new").click();
  await expect(page.getByTestId("playground-input")).toBeEnabled();

  await say(page, "pick tea,coffee,water");
  const buttons = page.getByTestId("surface-button");
  await expect(buttons).toHaveText([/tea/i, /coffee/i, /water/i]);
  await buttons.filter({ hasText: /coffee/i }).click();
  await expect(page.getByTestId("answered")).toContainText(/coffee/i);
  await expect(page.getByTestId("answered")).toContainText("(ui)");
  await expect(page.getByTestId("surface-button")).toHaveCount(0); // the surface was revised

  await open(page, page.url()); // a reload: a new connection, the conversation named in the address
  await expect(messages(page).filter({ hasText: "pick tea,coffee,water" })).toHaveCount(1);
  await expect(page.getByTestId("answered")).toContainText(/coffee/i);
  await expect(page.getByTestId("thread")).toHaveCount(1); // this browser remembers it
});

test("a conversation that is not the person's is refused and the page says so", async ({ page }) => {
  await open(page, `${PATH}?c=conv_does_not_exist`);
  await expect(page.getByTestId("playground-error")).toContainText("could not be opened");
});

test("with no agent deployed there is nobody to talk to, and the page says so", async ({ page }) => {
  // The stack of scripts/ui-e2e.ps1 configures the mock agent for the live playground, and then there is always somebody to talk to.
  test.skip(Boolean(process.env.NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS), "an agent is configured (NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS): run scripts/ui-e2e.ps1 --project=playground with ROBOTELOS_E2E_NO_CONFIGURED_AGENTS=1");
  await stub(page, { agentsList, rollouts: {} });
  await page.route("**/api/v1/accounts/*/conversation-token", (route) => route.fulfill({ json: mint("par_member", ACCOUNT) }));
  await page.goto(PATH);
  await expect(page.getByTestId("no-agents")).toBeVisible();
  await expect(page.getByTestId("playground-new")).toBeDisabled();
});
