// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { type APIRequestContext, chromium } from "@playwright/test";
import { mkdirSync } from "node:fs";
import path from "node:path";

// The browser tests that need a signed-in user (the `*.live.spec.ts` specs) run against the real stack that
// scripts/ui-e2e.ps1 starts: PostgreSQL, the local Keycloak realm and the Go control plane. Nothing is
// mocked. This signs in once through the real OIDC login, keeps the session for those tests, and tells
// them which account is the user's personal one (PLAYWRIGHT_WORKSPACE_SLUG, read by support/workspace-test-constants.ts:
// the tests address the workspace by a slug, which for the Go backend is the account id).
export const authStatePath = path.join(process.cwd(), ".auth/workspace-owner.json");
/** The session of a second published local user (sam@example.test), for tests of what a member without a permission may do. */
export const memberAuthStatePath = path.join(process.cwd(), ".auth/member.json");

export default async function globalSetup() {
  const baseURL = process.env.PLAYWRIGHT_LIVE_BASE_URL;
  if (!baseURL) return;

  const password = process.env.PLAYWRIGHT_ALEX_PASSWORD ?? "RobotelosLocal-Alex1!"; // the published local development user
  mkdirSync(path.dirname(authStatePath), { recursive: true });
  const browser = await chromium.launch();
  try {
    const context = await browser.newContext({ baseURL });
    const page = await context.newPage();
    await page.goto("/");
    await page.getByRole("link", { name: /Continue with your identity provider/ }).click();
    await page.locator("#username").fill("alex@example.test");
    await page.locator("#password").fill(password);
    await page.locator("#kc-login").click();
    // The login returns to the start page, which sends a signed-in person into the workspace frame.
    await page.waitForURL(/\/workspace\/[^/]+\/deployments/);

    const me = await context.request.get("/api/v1/users/me");
    const { activeAccountId } = (await me.json()) as { activeAccountId?: string };
    if (!activeAccountId) throw new Error("the signed-in user has no active account");
    process.env.PLAYWRIGHT_WORKSPACE_SLUG = activeAccountId;
    await seedAgentPrerequisites(context.request, baseURL, activeAccountId);
    await context.storageState({ path: authStatePath });
    await context.close();

    // A second user, signed in once so that their user row exists; a test gives them a role in an account.
    const member = await browser.newContext({ baseURL });
    const memberPage = await member.newPage();
    await memberPage.goto("/");
    await memberPage.getByRole("link", { name: /Continue with your identity provider/ }).click();
    await memberPage.locator("#username").fill("sam@example.test");
    await memberPage.locator("#password").fill(process.env.PLAYWRIGHT_SAM_PASSWORD ?? "RobotelosLocal-Sam1!");
    await memberPage.locator("#kc-login").click();
    await memberPage.waitForURL(/\/workspace\/[^/]+\//);
    await member.storageState({ path: memberAuthStatePath });
  } finally {
    await browser.close();
  }
}

// An agent pins a model, a prompt and, optionally, a personality and skills, each by the id of its current version, and
// the CRUD tests create agents in the personal account of the user without creating any of that.
// This creates one of each there, through the Control API, as the pages would.
// An existing one (the stack was already seeded) is left as it is.
async function seedAgentPrerequisites(request: APIRequestContext, baseURL: string, accountId: string) {
  const headers = { origin: baseURL, "content-type": "application/json" };
  // A create carries the resource under `spec` (one body shape for every resource of the Control API).
  const create = async (path: string, spec: Record<string, unknown>) => {
    const response = await request.post(`/api/v1/accounts/${accountId}/${path}`, { headers, data: { spec } });
    if (!response.ok() && response.status() !== 409) {
      throw new Error(`seeding ${path} failed: ${response.status()} ${await response.text()}`);
    }
    return response.ok() ? ((await response.json()) as { secretRef?: string }) : undefined;
  };
  // A model holds a reference to its credential; the value goes in through the credential intake, never through the spec.
  const model = await create("models", { name: "e2e-agent-model", provider: "openai", providerModelId: "gpt-4.1", authStrategy: "api_key" });
  if (model?.secretRef) {
    const reference = model.secretRef.replace(/^secret:\/\//, "");
    const stored = await request.put(`/api/v1/accounts/${accountId}/credentials/${reference}`, { headers: { origin: baseURL, "content-type": "text/plain" }, data: "sk-seed" });
    if (!stored.ok()) throw new Error(`seeding the credential of the model failed: ${stored.status()} ${await stored.text()}`);
  }
  const prompt = { description: "Seeded for the agent tests", scope: "team", args: [], features: {}, outputMode: "text", outputEnumValues: [], outputExamples: [], outputStrict: true };
  await create("prompts", { ...prompt, name: "e2e-agent-prompt", promptType: "completion", content: "You are a helpful assistant." });
  await create("prompts", { ...prompt, name: "e2e-agent-personality", promptType: "personality", content: "Be brief and friendly." });
  await create("skills", {
    name: "e2e-agent-skill",
    description: "Seeded for the agent tests, a skill of enough characters",
    scope: "team",
    instructions: "Answer with care.",
    modality: "text",
    channels: ["web"],
    examples: ["one", "two", "three", "four", "five"],
    features: {},
    toolIds: [],
  });
}
